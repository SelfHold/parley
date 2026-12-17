package fake

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// LinkHost is the host of demo links: https://<LinkHost>/<chat id> opens a
// chat (/<chat id>/<message id>: at that message), /+<code> invites to a new group (/+request: joining sends a
// request), like Telegram's t.me links.
const LinkHost = "demo.parley.invalid"

// parseLink returns the chat id or the invite code of a demo link.
func parseLink(raw string) (chat, invite string, ok bool) {
	chat, _, invite, ok = parseMsgLink(raw)
	return chat, invite, ok
}

// parseMsgLink also returns the message id a chat link names.
func parseMsgLink(raw string) (chat, msg, invite string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != LinkHost {
		return "", "", "", false
	}
	p := strings.Trim(u.Path, "/")
	if c, m, two := strings.Cut(p, "/"); two {
		if c == "" || m == "" || strings.Contains(m, "/") || strings.HasPrefix(c, "+") {
			return "", "", "", false
		}
		return c, m, "", true
	}
	if p == "" {
		return "", "", "", false
	}
	if code, ok := strings.CutPrefix(p, "+"); ok {
		return "", "", code, code != ""
	}
	return p, "", "", true
}

func (c *session) OwnsLink(raw string) bool {
	_, _, ok := parseLink(raw)
	return ok
}

func (c *session) Link(_ context.Context, raw string) (model.LinkTarget, error) {
	chat, msg, invite, ok := parseMsgLink(raw)
	if !ok {
		return model.LinkTarget{}, fmt.Errorf("fake: %w", provider.ErrBadLink)
	}
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	u := c.s.user(c.login)
	if invite != "" {
		chat = "j-" + invite
	}
	if ch := u.chats[chat]; ch != nil {
		x := ch.Chat
		return model.LinkTarget{Chat: &x, MessageID: msg}, nil
	}
	if invite == "" {
		return model.LinkTarget{}, fmt.Errorf("fake: %w (no chat %q)", provider.ErrBadLink, chat)
	}
	return model.LinkTarget{
		Title: "Group " + invite, About: "A demo group to join through its link.", Kind: model.ChatGroup,
		Members: 12, Request: invite == "request",
	}, nil
}

func (c *session) JoinLink(ctx context.Context, raw string) (model.LinkTarget, error) {
	t, err := c.Link(ctx, raw)
	if err != nil || t.Chat != nil {
		return t, err
	}
	if t.Request {
		return model.LinkTarget{Request: true}, nil
	}
	_, invite, _ := parseLink(raw)
	id := "j-" + invite
	c.s.mu.Lock()
	c.s.seq++
	m := model.Message{
		ChatID: id, ID: strconv.FormatInt(c.s.seq, 10), Seq: c.s.seq, Time: time.Now(),
		Sender: model.User{ID: "p" + id, Name: "Group admin"}, Text: "Welcome to " + t.Title + "!",
	}
	ch := &chat{
		Chat:    model.Chat{ID: id, Kind: model.ChatGroup, Title: t.Title, Access: model.AccessWrite, Updated: m.Time},
		msgs:    []model.Message{m},
		threads: map[string][]model.Message{},
	}
	c.s.user(c.login).chats[id] = ch
	x := ch.Chat
	x.Last = &m
	c.s.mu.Unlock()
	return model.LinkTarget{Chat: &x}, nil
}
