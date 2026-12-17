package hub

import (
	"context"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// links returns the Links of an account's session.
func (h *Hub) links(acct string) (provider.Links, error) {
	m, _, err := h.messenger(acct)
	if err != nil {
		return nil, err
	}
	l, ok := m.(provider.Links)
	if !ok {
		return nil, provider.ErrUnsupported
	}
	return l, nil
}

// LinkAccounts lists the enabled accounts, in their order, whose messenger
// owns url (a tg:// or t.me link: the Telegram accounts).
func (h *Hub) LinkAccounts(url string) []string {
	var out []string
	for _, a := range h.v.Config().Accounts {
		if a.Disabled {
			continue
		}
		if l, err := h.links(a.ID); err == nil && l.OwnsLink(url) {
			out = append(out, a.ID)
		}
	}
	return out
}

// OpenLink resolves a messenger link for an account: a chat to open (put
// into the chat list when it was not there) or one to join.
func (h *Hub) OpenLink(ctx context.Context, acct, url string) (model.LinkTarget, error) {
	l, err := h.links(acct)
	if err != nil {
		return model.LinkTarget{}, err
	}
	t, err := l.Link(ctx, url)
	if err != nil {
		return model.LinkTarget{}, err
	}
	return h.keepLinkChat(acct, t)
}

// JoinLink joins the chat a link names and returns it, or Request without
// a chat when a join request was sent.
func (h *Hub) JoinLink(ctx context.Context, acct, url string) (model.LinkTarget, error) {
	l, err := h.links(acct)
	if err != nil {
		return model.LinkTarget{}, err
	}
	t, err := l.JoinLink(ctx, url)
	if err != nil {
		return model.LinkTarget{}, err
	}
	return h.keepLinkChat(acct, t)
}

// DirectChat finds the direct chat with a person of an account (a sender,
// a member) and puts it into the chat list when it was not there.
func (h *Hub) DirectChat(ctx context.Context, acct, user string) (model.Chat, error) {
	m, _, err := h.messenger(acct)
	if err != nil {
		return model.Chat{}, err
	}
	d, ok := m.(provider.Directs)
	if !ok {
		return model.Chat{}, provider.ErrUnsupported
	}
	c, err := d.DirectChat(ctx, user)
	if err != nil {
		return model.Chat{}, err
	}
	t, err := h.keepLinkChat(acct, model.LinkTarget{Chat: &c})
	if err != nil {
		return model.Chat{}, err
	}
	return *t.Chat, nil
}

// keepLinkChat stores the chat of a link target and tells subscribers.
func (h *Hub) keepLinkChat(acct string, t model.LinkTarget) (model.LinkTarget, error) {
	if t.Chat == nil {
		return t, nil
	}
	in := *t.Chat
	in.AccountID = acct
	// A chat-list entry carries its flags; a chat known only from a
	// link (a person never written to) does not change the stored ones.
	c, err := h.mergeChat(in, false)
	if err != nil {
		return model.LinkTarget{}, err
	}
	p := h.presence(acct, c.ID)
	c.Online, c.LastSeen = p.online, p.seen
	h.emit(Event{Kind: EvChat, AccountID: acct, Chat: &c})
	return model.LinkTarget{Chat: &c, MessageID: t.MessageID}, nil
}
