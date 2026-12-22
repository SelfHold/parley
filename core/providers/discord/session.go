package discord

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

type session struct {
	p      *Provider
	acct   provider.Account
	env    provider.Env
	api    *api
	selfID string

	mu      sync.Mutex
	st      *state
	reads   bool          // the state has read states (a user account's READY)
	loaded  bool          // the state is complete
	loadCh  chan struct{} // closed when loaded becomes true
	running bool          // Run is connected or connecting
	users   map[string]model.User
	files   map[string]wAttachment // attachment id → its last known addresses
	emoji   map[string]string      // ":name:" → name:id of a custom emoji
	authors map[string][]string    // channel → recent authors, latest first
	sink    provider.Sink
	gw      gatewayState
	react   map[string]*time.Timer // pending reaction reloads by channel/message
}

func (p *Provider) Open(acct provider.Account, env provider.Env) (provider.Session, error) {
	hc := env.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	if acct.Params[keyToken] == "" {
		return nil, fmt.Errorf("discord: %w (no token)", provider.ErrAuth)
	}
	return &session{
		p: p, acct: acct, env: env, api: p.api(acct.Params, hc), selfID: acct.Params[keyUserID],
		st: newState(), loadCh: make(chan struct{}),
		users: map[string]model.User{}, files: map[string]wAttachment{}, emoji: map[string]string{},
		authors: map[string][]string{}, react: map[string]*time.Timer{},
	}, nil
}

var (
	_ provider.Messenger     = (*session)(nil)
	_ provider.Media         = (*session)(nil)
	_ provider.Reactor       = (*session)(nil)
	_ provider.Editor        = (*session)(nil)
	_ provider.Deleter       = (*session)(nil)
	_ provider.FileSender    = (*session)(nil)
	_ provider.Mentioner     = (*session)(nil)
	_ provider.ChatFolders   = (*session)(nil)
	_ provider.Directs       = (*session)(nil)
	_ provider.MessageGetter = (*session)(nil)
	_ provider.Formatter     = (*session)(nil)
)

// SendsFormatting: Discord renders Markdown as the composer writes it.
func (s *session) SendsFormatting() {}

// setLoaded marks the state complete (s.mu held).
func (s *session) setLoaded() {
	if !s.loaded {
		s.loaded = true
		close(s.loadCh)
	}
}

// loadWait is how long Chats waits for the gateway to fill the state
// before it reads it over REST.
var loadWait = 15 * time.Second

// ensureLoaded makes sure the state is complete: it waits for the gateway
// while Run is connecting, else (or after loadWait) reads it over REST.
func (s *session) ensureLoaded(ctx context.Context) error {
	s.mu.Lock()
	loaded, running, ch := s.loaded, s.running, s.loadCh
	s.mu.Unlock()
	if loaded {
		return nil
	}
	if running {
		select {
		case <-ch:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(loadWait):
		}
	}
	return s.loadREST(ctx)
}

// loadREST reads the DMs, the guilds and their channels over REST. Read
// states are not there: unread counts stay unknown until the gateway.
func (s *session) loadREST(ctx context.Context) error {
	me, err := s.api.me(ctx)
	if err != nil {
		return err
	}
	dms, err := s.api.dmChannels(ctx)
	if err != nil {
		return err
	}
	gs, err := s.api.guilds(ctx)
	if err != nil {
		return err
	}
	st := newState()
	for _, c := range dms {
		st.putChannel(c)
	}
	for _, g := range gs {
		if err := s.fillGuild(ctx, st, g.ID, me.ID); err != nil {
			if errors.Is(err, provider.ErrAuth) || ctx.Err() != nil {
				return err
			}
			s.env.Logf("warn", "discord: server %s: %v", g.ID, err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded { // the gateway was quicker
		return nil
	}
	s.selfID = me.ID
	old := s.st
	for id, g := range st.guilds {
		if og, ok := old.guilds[id]; ok {
			g.muted, g.mutedChannels = og.muted, og.mutedChannels
		}
	}
	st.reads, st.mutedDM = old.reads, old.mutedDM
	s.st = st
	s.setLoaded()
	return nil
}

// fillGuild reads one guild with its channels and the account's roles
// into st (s.mu not held; st not yet shared).
func (s *session) fillGuild(ctx context.Context, st *state, id, selfID string) error {
	g, err := s.api.guild(ctx, id)
	if err != nil {
		return err
	}
	if g.Channels, err = s.api.guildChannels(ctx, id); err != nil {
		return err
	}
	ng := st.setGuild(g, selfID)
	if m, err := s.api.selfMember(ctx, id, selfID); err == nil {
		ng.selfRoles, ng.rolesKnown = m.Roles, true
	} else if errors.Is(err, provider.ErrAuth) {
		return err
	}
	return nil
}

// --- Messenger ---------------------------------------------------------------

func (s *session) Chats(ctx context.Context, limit int) ([]model.Chat, error) {
	if err := s.ensureLoaded(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	reads := s.reads
	s.mu.Unlock()
	// chat() and user() lock s.mu themselves, so the state is copied
	// under the lock and converted outside it.
	out := s.chatList(reads)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// chatList converts the state's chats. Each conversion locks s.mu for the
// users it names, so the state is read under the lock channel by channel.
func (s *session) chatList(reads bool) []model.Chat {
	s.mu.Lock()
	var chans []*wChannel
	for _, c := range s.st.dms {
		cc := *c
		chans = append(chans, &cc)
	}
	for _, g := range s.st.guilds {
		for _, c := range g.channels {
			if isChat(c.Type) && g.visible(c, s.selfID) {
				cc := *c
				chans = append(chans, &cc)
			}
		}
	}
	s.mu.Unlock()
	out := make([]model.Chat, 0, len(chans))
	for _, c := range chans {
		out = append(out, s.chatOf(c, reads))
	}
	sortChats(out)
	return out
}

func (s *session) History(ctx context.Context, chatID, beforeID string, limit int) ([]model.Message, bool, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	ms, err := s.api.messages(ctx, chatID, beforeID, limit)
	if err != nil {
		return nil, false, err
	}
	out := make([]model.Message, 0, len(ms))
	for _, m := range ms {
		m.ChannelID = chatID
		s.noteAuthor(chatID, m.Author.ID)
		out = append(out, s.message(m))
	}
	return out, len(ms) == limit, nil
}

func (s *session) Send(ctx context.Context, chatID string, o model.Outgoing) (model.Message, error) {
	m, err := s.api.send(ctx, chatID, newSend(o))
	if err != nil {
		return model.Message{}, err
	}
	m.ChannelID = chatID
	s.sentIn(chatID, m.ID)
	return s.message(m), nil
}

// sentIn notes a message the account sent: the channel is read up to it.
func (s *session) sentIn(chatID, msgID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.st.findChannel(chatID); c != nil && newer(msgID, c.LastMessageID) {
		c.LastMessageID = msgID
	}
	if s.reads {
		s.st.reads[chatID] = readState{lastRead: msgID}
	}
}

// MarkRead acknowledges the channel up to msgID. A bot has nothing to
// mark: Discord keeps no read state for bots.
func (s *session) MarkRead(ctx context.Context, chatID, msgID string) error {
	if s.api.bot {
		return nil
	}
	if msgID == "" {
		s.mu.Lock()
		if c := s.st.findChannel(chatID); c != nil {
			msgID = c.LastMessageID
		}
		s.mu.Unlock()
	}
	if msgID == "" {
		return nil
	}
	if err := s.api.ack(ctx, chatID, msgID); err != nil {
		return err
	}
	s.mu.Lock()
	if r := s.st.reads[chatID]; !newer(r.lastRead, msgID) {
		s.st.reads[chatID] = readState{lastRead: msgID}
	}
	s.mu.Unlock()
	return nil
}

// noteAuthor remembers who wrote in a channel lately (for mentions, where
// Discord does not list a server's members to a user account).
func (s *session) noteAuthor(chatID, userID string) {
	if userID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.authors[chatID]
	for i, id := range list {
		if id == userID {
			list = append(list[:i], list[i+1:]...)
			break
		}
	}
	list = append([]string{userID}, list...)
	if len(list) > 100 {
		list = list[:100]
	}
	s.authors[chatID] = list
}
