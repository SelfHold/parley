package discord

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// The gateway (docs: Topics → Gateway): JSON over a websocket, no
// compression. A session that drops is resumed (op 6) while Discord still
// has it, so no events are missed; otherwise it identifies again and the
// hub reloads the chats after Connected.

const gatewayVersion = "10"

// Bot intents: GUILDS, GUILD_MESSAGES, GUILD_MESSAGE_REACTIONS,
// GUILD_MESSAGE_TYPING, DIRECT_MESSAGES, DIRECT_MESSAGE_REACTIONS,
// DIRECT_MESSAGE_TYPING and MESSAGE_CONTENT (privileged: turned on in the
// developer portal). A user account sends none.
const botIntents = 1<<0 | 1<<9 | 1<<10 | 1<<11 | 1<<12 | 1<<13 | 1<<14 | 1<<15

// Close codes that end a session for good (docs: Gateway Close Event Codes).
const (
	closeAuthFailed       = 4004
	closeInvalidSeq       = 4007
	closeSessionTimedOut  = 4009
	closeInvalidIntents   = 4013
	closeDisallowedIntent = 4014
)

// gatewayState is what resuming needs; it outlives one Run.
type gatewayState struct {
	sessionID string
	resumeURL string
	seq       int64
}

type frame struct {
	Op int             `json:"op"`
	D  json.RawMessage `json:"d"`
	S  *int64          `json:"s,omitempty"`
	T  string          `json:"t,omitempty"`
}

// readyGuildWait is how long a bot waits for the GUILD_CREATE of each
// guild READY named before its chat list counts as complete.
var readyGuildWait = 5 * time.Second

func (s *session) Run(ctx context.Context, sink provider.Sink) error {
	s.mu.Lock()
	s.sink, s.running = sink, true
	gw := s.gw
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	addr := gw.resumeURL
	if gw.sessionID == "" || addr == "" {
		var err error
		if addr, err = s.api.gatewayURL(ctx); err != nil {
			return err
		}
	}
	u, err := url.Parse(addr)
	if err != nil || !s.gatewayHost(u) {
		s.mu.Lock()
		s.gw = gatewayState{}
		s.mu.Unlock()
		return fmt.Errorf("discord: bad gateway address")
	}
	q := u.Query()
	q.Set("v", gatewayVersion)
	q.Set("encoding", "json")
	u.RawQuery = q.Encode()
	c, _, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{HTTPClient: s.api.http})
	if err != nil {
		return fmt.Errorf("discord: gateway: %w", err)
	}
	defer c.CloseNow()
	c.SetReadLimit(256 << 20) // a user's READY can be many megabytes

	var hello struct {
		Interval float64 `json:"heartbeat_interval"`
	}
	f, err := readFrame(ctx, c)
	if err != nil {
		return s.closed(err)
	}
	if f.Op != 10 || json.Unmarshal(f.D, &hello) != nil || hello.Interval <= 0 {
		return fmt.Errorf("discord: gateway: no hello")
	}

	var wmu sync.Mutex
	send := func(op int, d any) error {
		data, err := json.Marshal(map[string]any{"op": op, "d": d})
		if err != nil {
			return err
		}
		wmu.Lock()
		defer wmu.Unlock()
		wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return c.Write(wctx, websocket.MessageText, data)
	}
	if gw.sessionID != "" {
		err = send(6, map[string]any{"token": s.api.token, "session_id": gw.sessionID, "seq": gw.seq})
	} else {
		err = send(2, s.identify())
	}
	if err != nil {
		return fmt.Errorf("discord: gateway: %w", err)
	}

	// Heartbeats: the first after a random part of the interval, then every
	// interval; one not acknowledged by the next means a dead connection.
	var acked sync.Mutex
	pending := false
	beat := func() error {
		s.mu.Lock()
		seq := s.gw.seq
		s.mu.Unlock()
		var d any
		if seq > 0 {
			d = seq
		}
		return send(1, d)
	}
	hbCtx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		interval := time.Duration(hello.Interval) * time.Millisecond
		wait := time.Duration(rand.Float64() * float64(interval))
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-time.After(wait):
			}
			wait = interval
			acked.Lock()
			zombie := pending
			pending = true
			acked.Unlock()
			if zombie || beat() != nil {
				c.Close(websocket.StatusCode(4000), "heartbeat")
				return
			}
		}
	}()

	for {
		f, err := readFrame(ctx, c)
		if err != nil {
			return s.closed(err)
		}
		switch f.Op {
		case 0:
			if f.S != nil {
				s.mu.Lock()
				s.gw.seq = *f.S
				s.mu.Unlock()
			}
			s.dispatch(ctx, sink, f.T, f.D)
		case 1:
			if err := beat(); err != nil {
				return fmt.Errorf("discord: gateway: %w", err)
			}
		case 7: // reconnect and resume
			return errors.New("discord: the gateway asked to reconnect")
		case 9: // invalid session; d tells whether it can be resumed
			var resumable bool
			_ = json.Unmarshal(f.D, &resumable)
			if !resumable {
				s.mu.Lock()
				s.gw = gatewayState{}
				s.mu.Unlock()
			}
			select { // Discord asks for a random 1–5 s wait before identifying again
			case <-time.After(time.Second + time.Duration(rand.IntN(4000))*time.Millisecond):
			case <-ctx.Done():
			}
			return errors.New("discord: the gateway ended the session")
		case 11:
			acked.Lock()
			pending = false
			acked.Unlock()
		}
	}
}

// gatewayHost tells whether the token may go to u: Discord's gateway
// (wss://*.discord.gg), or the API's own host (tests).
func (s *session) gatewayHost(u *url.URL) bool {
	if u.Scheme == "wss" && (u.Hostname() == "discord.gg" || strings.HasSuffix(u.Hostname(), ".discord.gg")) {
		return true
	}
	api, err := url.Parse(s.p.APIURL)
	return err == nil && u.Host == api.Host && (u.Scheme == "ws" || u.Scheme == "wss")
}

func readFrame(ctx context.Context, c *websocket.Conn) (frame, error) {
	_, data, err := c.Read(ctx)
	if err != nil {
		return frame{}, err
	}
	var f frame
	if err := json.Unmarshal(data, &f); err != nil {
		return frame{}, fmt.Errorf("discord: gateway: %w", err)
	}
	return f, nil
}

// closed turns the end of the connection into Run's error.
func (s *session) closed(err error) error {
	switch websocket.CloseStatus(err) {
	case closeAuthFailed:
		return fmt.Errorf("discord: %w", provider.ErrAuth)
	case closeInvalidIntents, closeDisallowedIntent:
		return errors.New("discord: the bot is not allowed to read messages: turn on Message Content Intent in the developer portal (Bot → Privileged Gateway Intents)")
	case closeInvalidSeq, closeSessionTimedOut:
		s.mu.Lock()
		s.gw = gatewayState{}
		s.mu.Unlock()
	}
	return fmt.Errorf("discord: gateway: %w", err)
}

// identify is the IDENTIFY payload. UNVERIFIED for a user account: the
// properties the web client sends (no intents, a browser's properties).
func (s *session) identify() map[string]any {
	if s.api.bot {
		return map[string]any{
			"token": s.api.token, "intents": botIntents,
			"properties": map[string]string{"os": "linux", "browser": "Parley", "device": "Parley"},
		}
	}
	return map[string]any{
		"token": s.api.token,
		"properties": map[string]any{
			"os": "Linux", "browser": "Chrome", "device": "", "browser_user_agent": webUserAgent,
			"browser_version": "142.0.0.0", "system_locale": "en-US", "release_channel": "stable",
		},
		"presence": map[string]any{"status": "unknown", "since": 0, "activities": []any{}, "afk": false},
		"compress": false,
	}
}

// --- Events ------------------------------------------------------------------

func (s *session) dispatch(ctx context.Context, sink provider.Sink, t string, d json.RawMessage) {
	switch t {
	case "READY":
		s.onReady(ctx, sink, d)
	case "RESUMED":
		s.mu.Lock()
		self := s.users[s.selfID]
		s.mu.Unlock()
		sink.Connected(self)
	case "GUILD_CREATE":
		var g wGuild
		if json.Unmarshal(d, &g) == nil && !g.Unavailable {
			s.onGuild(ctx, sink, g)
		}
	case "GUILD_UPDATE":
		var g wGuild
		if json.Unmarshal(d, &g) == nil {
			s.mu.Lock()
			if old, ok := s.st.guilds[g.ID]; ok {
				ng := newGuild(g)
				old.name, old.icon, old.owner, old.roles, old.roleNames = ng.name, ng.icon, ng.owner, ng.roles, ng.roleNames
			}
			s.mu.Unlock()
			sink.Emit(model.Event{Kind: model.EvChatFolders})
		}
	case "GUILD_DELETE":
		var g wGuild
		if json.Unmarshal(d, &g) == nil && !g.Unavailable {
			s.mu.Lock()
			var gone []string
			if old, ok := s.st.guilds[g.ID]; ok {
				for id := range old.channels {
					gone = append(gone, id)
				}
				delete(s.st.guilds, g.ID)
			}
			s.mu.Unlock()
			for _, id := range gone {
				sink.Emit(model.Event{Kind: model.EvChatRemoved, Chat: &model.Chat{ID: id}})
			}
			sink.Emit(model.Event{Kind: model.EvChatFolders})
		}
	case "GUILD_MEMBER_UPDATE":
		var m struct {
			GuildID string `json:"guild_id"`
			wMember
		}
		if json.Unmarshal(d, &m) == nil && m.User != nil && m.User.ID == s.selfID {
			s.mu.Lock()
			if g, ok := s.st.guilds[m.GuildID]; ok {
				g.selfRoles, g.rolesKnown = m.Roles, true
			}
			s.mu.Unlock()
		}
	case "CHANNEL_CREATE", "CHANNEL_UPDATE":
		var c wChannel
		if json.Unmarshal(d, &c) == nil {
			s.mu.Lock()
			isChat := s.st.putChannel(c)
			s.mu.Unlock()
			if isChat {
				s.emitChat(sink, c.ID, true)
			}
		}
	case "CHANNEL_DELETE":
		var c wChannel
		if json.Unmarshal(d, &c) == nil {
			s.mu.Lock()
			s.st.dropChannel(c.ID)
			s.mu.Unlock()
			sink.Emit(model.Event{Kind: model.EvChatRemoved, Chat: &model.Chat{ID: c.ID}})
		}
	case "MESSAGE_CREATE":
		var m wMessage
		if json.Unmarshal(d, &m) == nil {
			s.onMessage(ctx, sink, m)
		}
	case "MESSAGE_UPDATE":
		var m wMessage
		// An update without an author only adds embeds (link previews).
		if json.Unmarshal(d, &m) == nil && m.Author.ID != "" && s.isChat(m.ChannelID) {
			msg := s.message(m)
			sink.Emit(model.Event{Kind: model.EvMessageEdit, Message: &msg})
		}
	case "MESSAGE_DELETE":
		var m struct {
			ID        string `json:"id"`
			ChannelID string `json:"channel_id"`
		}
		if json.Unmarshal(d, &m) == nil {
			sink.Emit(model.Event{Kind: model.EvMessageDelete, Message: &model.Message{ChatID: m.ChannelID, ID: m.ID}})
		}
	case "MESSAGE_DELETE_BULK":
		var m struct {
			IDs       []string `json:"ids"`
			ChannelID string   `json:"channel_id"`
		}
		if json.Unmarshal(d, &m) == nil {
			for _, id := range m.IDs {
				sink.Emit(model.Event{Kind: model.EvMessageDelete, Message: &model.Message{ChatID: m.ChannelID, ID: id}})
			}
		}
	case "MESSAGE_REACTION_ADD", "MESSAGE_REACTION_REMOVE", "MESSAGE_REACTION_REMOVE_ALL", "MESSAGE_REACTION_REMOVE_EMOJI":
		var r struct {
			ChannelID string `json:"channel_id"`
			MessageID string `json:"message_id"`
		}
		if json.Unmarshal(d, &r) == nil && s.isChat(r.ChannelID) {
			s.reloadReactions(ctx, sink, r.ChannelID, r.MessageID)
		}
	case "MESSAGE_ACK": // UNVERIFIED: a user account read a channel (on any device)
		var a struct {
			ChannelID string `json:"channel_id"`
			MessageID string `json:"message_id"`
		}
		if json.Unmarshal(d, &a) == nil && a.ChannelID != "" {
			s.mu.Lock()
			s.st.reads[a.ChannelID] = readState{lastRead: a.MessageID}
			s.mu.Unlock()
			sink.Emit(model.Event{Kind: model.EvRead, Chat: &model.Chat{ID: a.ChannelID, Unread: 0}, Message: &model.Message{ChatID: a.ChannelID, ID: a.MessageID}})
		}
	case "TYPING_START":
		var ty struct {
			ChannelID string   `json:"channel_id"`
			UserID    string   `json:"user_id"`
			Member    *wMember `json:"member"`
		}
		if json.Unmarshal(d, &ty) != nil || ty.UserID == s.selfID || !s.isChat(ty.ChannelID) {
			return
		}
		u, ok := s.knownUser(ty.UserID)
		if ty.Member != nil && ty.Member.User != nil {
			u, ok = s.userOf(*ty.Member.User, ty.Member.Nick), true
		}
		if ok {
			sink.Emit(model.Event{Kind: model.EvTyping, Message: &model.Message{ChatID: ty.ChannelID, Sender: u}})
		}
	case "PRESENCE_UPDATE":
		var p struct {
			User   wUser  `json:"user"`
			Status string `json:"status"`
		}
		if json.Unmarshal(d, &p) == nil && p.User.ID != "" {
			s.presence(sink, p.User.ID, p.Status)
		}
	}
}

// isChat tells whether a channel is one of the account's chats.
func (s *session) isChat(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.findChannel(id) != nil
}

func (s *session) onReady(ctx context.Context, sink provider.Sink, d json.RawMessage) {
	var r wReady
	if err := json.Unmarshal(d, &r); err != nil {
		s.env.Logf("warn", "discord: READY: %v", err)
		return
	}
	self := s.user(r.User)
	st := newState()
	reads := st.applyReady(r, r.User.ID)
	var missing []string // guilds READY did not carry in full
	for _, g := range r.Guilds {
		if _, ok := st.guilds[g.ID]; !ok {
			missing = append(missing, g.ID)
		}
	}
	var noRoles []string
	for id, g := range st.guilds {
		if !g.rolesKnown {
			noRoles = append(noRoles, id)
		}
	}
	s.mu.Lock()
	s.selfID = r.User.ID
	s.gw = gatewayState{sessionID: r.SessionID, resumeURL: r.ResumeURL}
	s.st, s.reads = st, reads
	if s.loaded { // a new session: Chats waits for this one's state
		s.loaded, s.loadCh = false, make(chan struct{})
	}
	if len(missing) == 0 && len(noRoles) == 0 {
		s.setLoaded()
	}
	s.mu.Unlock()
	sink.Connected(self)
	if len(missing) == 0 && len(noRoles) == 0 {
		return
	}
	go s.complete(ctx, missing, noRoles)
}

// complete finishes the state after READY: a bot's guilds come as
// GUILD_CREATE (waited for), a user's that READY left out are read over
// REST, and so are the account's roles where READY did not tell them.
func (s *session) complete(ctx context.Context, missing, noRoles []string) {
	if s.api.bot {
		deadline := time.After(readyGuildWait)
	wait:
		for {
			s.mu.Lock()
			left := 0
			for _, id := range missing {
				if _, ok := s.st.guilds[id]; !ok {
					left++
				}
			}
			s.mu.Unlock()
			if left == 0 {
				break
			}
			select {
			case <-deadline:
				break wait
			case <-ctx.Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
		missing = nil
		noRoles = noRoles[:0]
		s.mu.Lock()
		for id, g := range s.st.guilds {
			if !g.rolesKnown {
				noRoles = append(noRoles, id)
			}
		}
		s.mu.Unlock()
	}
	for _, id := range missing {
		st := newState()
		if err := s.fillGuild(ctx, st, id, s.selfID); err != nil {
			s.env.Logf("warn", "discord: server %s: %v", id, err)
			continue
		}
		s.mu.Lock()
		for gid, g := range st.guilds {
			if old, ok := s.st.guilds[gid]; ok {
				g.muted, g.mutedChannels = old.muted, old.mutedChannels
			}
			s.st.guilds[gid] = g
		}
		s.mu.Unlock()
	}
	for _, id := range noRoles {
		m, err := s.api.selfMember(ctx, id, s.selfID)
		if err != nil {
			continue
		}
		s.mu.Lock()
		if g, ok := s.st.guilds[id]; ok {
			g.selfRoles, g.rolesKnown = m.Roles, true
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.setLoaded()
	s.mu.Unlock()
}

// onGuild takes a GUILD_CREATE: a bot's guild after READY, or a server the
// account joined.
func (s *session) onGuild(ctx context.Context, sink provider.Sink, g wGuild) {
	s.mu.Lock()
	ng := s.st.setGuild(g, s.selfID)
	loaded, known := s.loaded, ng.rolesKnown
	var ids []string
	for id, c := range ng.channels {
		if isChat(c.Type) && ng.visible(c, s.selfID) {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	if !loaded { // part of the start: Chats lists it
		return
	}
	if !known {
		if m, err := s.api.selfMember(ctx, g.ID, s.selfID); err == nil {
			s.mu.Lock()
			ng.selfRoles, ng.rolesKnown = m.Roles, true
			s.mu.Unlock()
		}
	}
	sink.Emit(model.Event{Kind: model.EvChatFolders})
	for _, id := range ids {
		s.emitChat(sink, id, false)
	}
}

// emitChat reports a chat as it is now; one the account no longer sees is
// removed (when removeHidden).
func (s *session) emitChat(sink provider.Sink, id string, removeHidden bool) {
	s.mu.Lock()
	reads := s.reads
	c := s.st.findChannel(id)
	var cc wChannel
	visible := false
	if c != nil {
		cc = *c
		g := s.st.guilds[c.GuildID]
		visible = c.GuildID == "" || (g != nil && g.visible(c, s.selfID))
	}
	s.mu.Unlock()
	if !visible {
		if removeHidden {
			sink.Emit(model.Event{Kind: model.EvChatRemoved, Chat: &model.Chat{ID: id}})
		}
		return
	}
	chat := s.chatOf(&cc, reads)
	chat.Unread = -1 // the hub counts new messages itself
	sink.Emit(model.Event{Kind: model.EvChat, Chat: &chat})
}

func (s *session) onMessage(ctx context.Context, sink provider.Sink, m wMessage) {
	s.mu.Lock()
	skip := s.st.skip[m.ChannelID]
	c := s.st.findChannel(m.ChannelID)
	s.mu.Unlock()
	if skip {
		return
	}
	var chat *model.Chat
	if c == nil {
		// A channel not known yet: a bot's first DM with someone, a
		// thread (not a chat). Asked once; a thread is skipped from then on.
		ch, err := s.api.channel(ctx, m.ChannelID)
		if err != nil {
			s.env.Logf("warn", "discord: channel %s: %v", m.ChannelID, err)
			return
		}
		s.mu.Lock()
		ok := s.st.putChannel(ch)
		s.mu.Unlock()
		if !ok {
			return
		}
		s.mu.Lock()
		reads := s.reads
		s.mu.Unlock()
		cc := s.chatOf(&ch, reads)
		cc.Unread = -1
		chat = &cc
	}
	s.mu.Lock()
	if c := s.st.findChannel(m.ChannelID); c != nil && newer(m.ID, c.LastMessageID) {
		c.LastMessageID = m.ID
	}
	if m.Author.ID == s.selfID && s.reads {
		s.st.reads[m.ChannelID] = readState{lastRead: m.ID}
	}
	s.mu.Unlock()
	s.noteAuthor(m.ChannelID, m.Author.ID)
	msg := s.message(m)
	sink.Emit(model.Event{Kind: model.EvMessageNew, Message: &msg, Chat: chat})
}

// reactionDelay gathers a burst of reaction events on one message into
// one reload of the message.
var reactionDelay = 300 * time.Millisecond

// reloadReactions reports a message's reactions after a reaction event:
// the events tell one emoji, EvReactions wants them all.
func (s *session) reloadReactions(ctx context.Context, sink provider.Sink, chatID, msgID string) {
	key := chatID + "/" + msgID
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.react[key]; ok {
		t.Reset(reactionDelay)
		return
	}
	s.react[key] = time.AfterFunc(reactionDelay, func() {
		s.mu.Lock()
		delete(s.react, key)
		s.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		m, err := s.api.message(ctx, chatID, msgID)
		if err != nil {
			return
		}
		sink.Emit(model.Event{Kind: model.EvReactions, Message: &model.Message{
			ChatID: chatID, ID: msgID, Reactions: s.reactions(m.Reactions),
		}})
	})
}

// presence reports a person of a direct chat coming online or going away.
func (s *session) presence(sink provider.Sink, userID, status string) {
	s.mu.Lock()
	var chats []string
	for id, c := range s.st.dms {
		if c.Type == chanDM && len(c.Recipients) > 0 && c.Recipients[0].ID == userID {
			chats = append(chats, id)
		}
	}
	s.mu.Unlock()
	online := status != "" && status != "offline" && status != "invisible"
	for _, id := range chats {
		ev := model.Event{Kind: model.EvPresence, Chat: &model.Chat{ID: id}, Online: online}
		if !online {
			ev.LastSeen.At = time.Now()
		}
		sink.Emit(ev)
	}
}
