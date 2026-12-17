package telegram

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// --- Links: tg:// and t.me ---------------------------------------------------

// tgLink is what a Telegram link names: one of an invite hash, a public
// name (person, bot, group or channel), a channel by id (links to posts of
// private channels: only for channels the account is in) or a person by id.
type tgLink struct {
	invite  string
	name    string
	channel int64
	user    int64 // tg://user?id=: a person the account has seen (a mention)
	post    int   // a message of the chat (name or channel) to show
}

// postOf reads a message id; 0 when there is none.
func postOf(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// lastPost is the message id a t.me path ends with (/name/12,
// /c/1234/56, /c/1234/<topic>/56); 0 when it names none.
func lastPost(parts []string) int {
	if len(parts) < 3 {
		return 0
	}
	return postOf(parts[len(parts)-1])
}

// linkHosts are the web hosts of Telegram's links.
var linkHosts = map[string]bool{"t.me": true, "telegram.me": true, "telegram.dog": true}

// usernameRe: a public name (5-32 characters; some old ones and
// collectibles have 4).
var usernameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{3,31}$`)

// inviteRe: an invite hash (base64url).
var inviteRe = regexp.MustCompile(`^[A-Za-z0-9_-]{6,}$`)

// reservedPaths are t.me paths that are not public names (sticker sets,
// proxies, sharing and so on).
var reservedPaths = map[string]bool{
	"addstickers": true, "addemoji": true, "addtheme": true, "addlist": true, "share": true, "proxy": true,
	"socks": true, "setlanguage": true, "login": true, "iv": true, "bg": true, "invoice": true,
	"confirmphone": true, "boost": true, "contact": true, "giftcode": true, "m": true, "nft": true,
}

// parseLink reads a Telegram link: tg://join?invite=, tg://resolve?domain=,
// tg://privatepost?channel=, tg://user?id=, and https://t.me/+hash, /joinchat/hash,
// /name[/post], /s/name, /c/id[/post].
func parseLink(raw string) (tgLink, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return tgLink{}, false
	}
	q := u.Query()
	switch strings.ToLower(u.Scheme) {
	case "tg":
		host := strings.ToLower(u.Host)
		if host == "" { // tg:join?invite=
			host = strings.ToLower(strings.TrimPrefix(u.Opaque, "//"))
			if i := strings.IndexByte(host, '?'); i >= 0 {
				host = host[:i]
			}
		}
		switch host {
		case "join":
			if h := q.Get("invite"); inviteRe.MatchString(h) {
				return tgLink{invite: h}, true
			}
		case "resolve":
			if n := q.Get("domain"); usernameRe.MatchString(n) {
				return tgLink{name: n, post: postOf(q.Get("post"))}, true
			}
		case "user":
			if id, err := strconv.ParseInt(q.Get("id"), 10, 64); err == nil && id > 0 {
				return tgLink{user: id}, true
			}
		case "privatepost":
			if id, err := strconv.ParseInt(q.Get("channel"), 10, 64); err == nil && id > 0 {
				return tgLink{channel: id, post: postOf(q.Get("post"))}, true
			}
		}
		return tgLink{}, false
	case "http", "https":
	default:
		return tgLink{}, false
	}
	if !linkHosts[strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")] {
		return tgLink{}, false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	first := parts[0]
	switch {
	case strings.HasPrefix(first, "+"):
		// t.me/+<digits> is a phone number, not an invite.
		h := first[1:]
		if _, err := strconv.ParseUint(h, 10, 64); err != nil && inviteRe.MatchString(h) {
			return tgLink{invite: h}, true
		}
	case first == "joinchat" && len(parts) > 1:
		if inviteRe.MatchString(parts[1]) {
			return tgLink{invite: parts[1]}, true
		}
	case first == "c" && len(parts) > 1:
		if id, err := strconv.ParseInt(parts[1], 10, 64); err == nil && id > 0 {
			return tgLink{channel: id, post: lastPost(parts)}, true
		}
	case first == "s" && len(parts) > 1:
		if usernameRe.MatchString(parts[1]) {
			return tgLink{name: parts[1]}, true
		}
	case !reservedPaths[strings.ToLower(first)] && usernameRe.MatchString(first):
		return tgLink{name: first, post: lastPost(append([]string{""}, parts...))}, true
	}
	return tgLink{}, false
}

func (s *session) OwnsLink(raw string) bool {
	_, ok := parseLink(raw)
	return ok
}

// badLink turns Telegram's "no such invite or name" into ErrBadLink.
func badLink(err error) error {
	if tgerr.Is(err, "INVITE_HASH_EXPIRED", "INVITE_HASH_INVALID", "INVITE_HASH_EMPTY", "USERNAME_NOT_OCCUPIED",
		"USERNAME_INVALID", "CHANNEL_PRIVATE", "CHANNEL_INVALID") {
		return fmt.Errorf("telegram: %w (%v)", provider.ErrBadLink, err)
	}
	return authErr(err)
}

// Link resolves a link; one to a message of a chat the account can open
// names it in MessageID.
func (s *session) Link(ctx context.Context, raw string) (model.LinkTarget, error) {
	l, ok := parseLink(raw)
	if !ok {
		return model.LinkTarget{}, fmt.Errorf("telegram: %w", provider.ErrBadLink)
	}
	t, err := s.link(ctx, l)
	if err == nil && t.Chat != nil && l.post > 0 {
		t.MessageID = strconv.Itoa(l.post)
	}
	return t, err
}

func (s *session) link(ctx context.Context, l tgLink) (model.LinkTarget, error) {
	api, _, err := s.live()
	if err != nil {
		return model.LinkTarget{}, err
	}
	switch {
	case l.invite != "":
		res, err := api.MessagesCheckChatInvite(ctx, l.invite)
		if err != nil {
			return model.LinkTarget{}, badLink(err)
		}
		switch inv := res.(type) {
		case *tg.ChatInviteAlready:
			s.learn(nil, []tg.ChatClass{inv.Chat})
			return s.openTarget(ctx, api, chatClassKey(inv.Chat))
		case *tg.ChatInvitePeek:
			s.learn(nil, []tg.ChatClass{inv.Chat})
			return s.joinTarget(ctx, api, chatClassKey(inv.Chat))
		case *tg.ChatInvite:
			t := model.LinkTarget{Title: inv.Title, About: inv.About, Members: inv.ParticipantsCount, Kind: model.ChatGroup, Request: inv.RequestNeeded}
			if inv.Broadcast {
				t.Kind = model.ChatChannel
			}
			return t, nil
		}
		return model.LinkTarget{}, fmt.Errorf("telegram: %w (unexpected answer %T)", provider.ErrBadLink, res)
	case l.name != "":
		key, err := s.resolve(ctx, api, l.name)
		if err != nil {
			return model.LinkTarget{}, err
		}
		if s.member(key) {
			return s.openTarget(ctx, api, key)
		}
		return s.joinTarget(ctx, api, key)
	case l.user != 0:
		key := "u" + strconv.FormatInt(l.user, 10)
		if _, known := s.peers.get(key); !known {
			return model.LinkTarget{}, fmt.Errorf("telegram: %w (a person the account has not seen)", provider.ErrBadLink)
		}
		return s.openTarget(ctx, api, key)
	default:
		key := "c" + strconv.FormatInt(l.channel, 10)
		if _, known := s.peers.get(key); !known || !s.member(key) {
			return model.LinkTarget{}, fmt.Errorf("telegram: %w (a private channel the account is not in)", provider.ErrBadLink)
		}
		return s.openTarget(ctx, api, key)
	}
}

func (s *session) JoinLink(ctx context.Context, raw string) (model.LinkTarget, error) {
	l, ok := parseLink(raw)
	if !ok {
		return model.LinkTarget{}, fmt.Errorf("telegram: %w", provider.ErrBadLink)
	}
	api, gaps, err := s.live()
	if err != nil {
		return model.LinkTarget{}, err
	}
	var res tg.MessagesChatInviteJoinResultClass
	switch {
	case l.invite != "":
		res, err = api.MessagesImportChatInvite(ctx, l.invite)
	case l.name != "":
		key, rerr := s.resolve(ctx, api, l.name)
		if rerr != nil {
			return model.LinkTarget{}, rerr
		}
		if s.member(key) {
			return s.openTarget(ctx, api, key)
		}
		peer, perr := s.inputPeer(key)
		if perr != nil {
			return model.LinkTarget{}, perr
		}
		ch, ok := peer.(*tg.InputPeerChannel)
		if !ok {
			return s.openTarget(ctx, api, key)
		}
		res, err = api.ChannelsJoinChannel(ctx, &tg.InputChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash})
	default:
		return s.Link(ctx, raw)
	}
	switch {
	case tgerr.Is(err, "INVITE_REQUEST_SENT"):
		return model.LinkTarget{Request: true}, nil
	case tgerr.Is(err, "USER_ALREADY_PARTICIPANT"):
		return s.Link(ctx, raw)
	case err != nil:
		return model.LinkTarget{}, badLink(err)
	}
	joined, ok := res.(*tg.MessagesChatInviteJoinResultOk)
	if !ok {
		return model.LinkTarget{}, fmt.Errorf("%w: this chat is joined through a bot (%T)", provider.ErrUnsupported, res)
	}
	var chats []tg.ChatClass
	switch u := joined.Updates.(type) {
	case *tg.Updates:
		s.learn(u.Users, u.Chats)
		chats = u.Chats
	case *tg.UpdatesCombined:
		s.learn(u.Users, u.Chats)
		chats = u.Chats
	}
	// Let the updates manager see the pts change.
	if err := gaps.Handle(ctx, joined.Updates); err != nil {
		s.env.Logf("warn", "updates after a join: %v", err)
	}
	for _, c := range chats {
		if key := chatClassKey(c); key != "" && s.member(key) {
			return s.openTarget(ctx, api, key)
		}
	}
	// The chat comes with the updates; the link resolves to it now.
	return s.Link(ctx, raw)
}

// resolve finds the chat key of a public name.
func (s *session) resolve(ctx context.Context, api *tg.Client, name string) (string, error) {
	res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: name})
	if err != nil {
		return "", badLink(err)
	}
	s.learn(res.Users, res.Chats)
	return peerKey(res.Peer), nil
}

// member tells whether the account can open the chat key names as its own:
// a person, or a group or channel it has not left.
func (s *session) member(key string) bool {
	if key == "" {
		return false
	}
	if key[0] == 'u' {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, out := s.outside[key]
	return !out && s.titles[key] != ""
}

// openTarget is a chat to open: the account's dialog with it, or (a
// person never written to) what the session knows of it.
func (s *session) openTarget(ctx context.Context, api *tg.Client, key string) (model.LinkTarget, error) {
	peer, err := s.inputPeer(key)
	if err != nil {
		return model.LinkTarget{}, err
	}
	res, err := api.MessagesGetPeerDialogs(ctx, []tg.InputDialogPeerClass{&tg.InputDialogPeer{Peer: peer}})
	if err == nil {
		s.learn(res.Users, res.Chats)
		top := s.topMessages(res.Messages)
		for _, dc := range res.Dialogs {
			if dlg, ok := dc.(*tg.Dialog); ok && peerKey(dlg.Peer) == key {
				c := s.dialogChat(dlg, top)
				return model.LinkTarget{Chat: &c}, nil
			}
		}
	} else if key[0] != 'u' {
		return model.LinkTarget{}, badLink(err)
	}
	c := s.chatInfo(key)
	if c == nil {
		return model.LinkTarget{}, fmt.Errorf("telegram: %w (unknown chat)", provider.ErrBadLink)
	}
	c.Unread = 0
	return model.LinkTarget{Chat: c}, nil
}

// joinTarget describes a group or channel the account is not in (a public
// one, or one an invite lets peek into).
func (s *session) joinTarget(ctx context.Context, api *tg.Client, key string) (model.LinkTarget, error) {
	c := s.chatInfo(key)
	if c == nil {
		return model.LinkTarget{}, fmt.Errorf("telegram: %w (unknown chat)", provider.ErrBadLink)
	}
	t := model.LinkTarget{Title: c.Title, Avatar: c.Avatar, Kind: c.Kind}
	peer, err := s.inputPeer(key)
	if err != nil {
		return t, nil
	}
	ch, ok := peer.(*tg.InputPeerChannel)
	if !ok {
		return t, nil
	}
	full, err := api.ChannelsGetFullChannel(ctx, &tg.InputChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash})
	if err != nil {
		return t, nil // the title is enough to decide
	}
	s.learn(full.Users, full.Chats)
	if f, ok := full.FullChat.(*tg.ChannelFull); ok {
		t.About = f.About
		t.Members, _ = f.GetParticipantsCount()
	}
	for _, cc := range full.Chats {
		if c, ok := cc.(*tg.Channel); ok && c.ID == ch.ChannelID {
			t.Request = c.JoinRequest
		}
	}
	return t, nil
}

// chatClassKey is the chat key of a group or channel ("" for others).
func chatClassKey(c tg.ChatClass) string {
	switch c := c.(type) {
	case *tg.Chat:
		return "g" + strconv.FormatInt(c.ID, 10)
	case *tg.ChatForbidden:
		return "g" + strconv.FormatInt(c.ID, 10)
	case *tg.Channel:
		return "c" + strconv.FormatInt(c.ID, 10)
	case *tg.ChannelForbidden:
		return "c" + strconv.FormatInt(c.ID, 10)
	}
	return ""
}

var _ provider.Directs = (*session)(nil)

// DirectChat opens the chat with a person the account has seen (a sender,
// a member): the dialog when there is one, else what is known of them.
func (s *session) DirectChat(ctx context.Context, userID string) (model.Chat, error) {
	if !strings.HasPrefix(userID, "u") {
		return model.Chat{}, fmt.Errorf("telegram: %w (%s is not a person)", provider.ErrUnsupported, userID)
	}
	api, _, err := s.live()
	if err != nil {
		return model.Chat{}, err
	}
	t, err := s.openTarget(ctx, api, userID)
	if err != nil {
		return model.Chat{}, err
	}
	return *t.Chat, nil
}
