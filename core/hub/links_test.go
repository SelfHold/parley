package hub

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
	"github.com/SelfHold/parley/core/providers/fake"
)

func TestLinks(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.login(t, "alice")
	waitFor(t, "online", func() bool { return e.status(a.ID) == StatusOnline })
	info, _ := e.h.Account(a.ID)
	if !slices.Contains(info.Caps, provider.CapLinks) {
		t.Fatalf("caps %v", info.Caps)
	}
	link := func(path string) string { return "https://" + fake.LinkHost + "/" + path }

	if got := e.h.LinkAccounts("https://example.com/x"); len(got) != 0 {
		t.Fatalf("a web link is owned by %v", got)
	}
	if got := e.h.LinkAccounts(link("c1")); !slices.Equal(got, []string{a.ID}) {
		t.Fatalf("owners %v", got)
	}

	// A chat of the account opens.
	tg, err := e.h.OpenLink(ctx, a.ID, link("c1"))
	if err != nil || tg.Chat == nil || tg.Chat.ID != "c1" || tg.Chat.AccountID != a.ID {
		t.Fatalf("open: %+v %v", tg, err)
	}
	// A message link opens its chat there.
	if tg, err = e.h.OpenLink(ctx, a.ID, link("c1/42")); err != nil || tg.Chat == nil || tg.Chat.ID != "c1" || tg.MessageID != "42" {
		t.Fatalf("message link: %+v %v", tg, err)
	}
	if _, err := e.h.OpenLink(ctx, a.ID, link("nope")); !errors.Is(err, provider.ErrBadLink) {
		t.Fatalf("unknown chat: %v", err)
	}

	// An invite shows the chat, joining puts it into the list and tells.
	tg, err = e.h.OpenLink(ctx, a.ID, link("+x"))
	if err != nil || tg.Chat != nil || tg.Title != "Group x" || tg.Members == 0 || tg.Request {
		t.Fatalf("invite: %+v %v", tg, err)
	}
	tg, err = e.h.JoinLink(ctx, a.ID, link("+x"))
	if err != nil || tg.Chat == nil || tg.Chat.ID != "j-x" {
		t.Fatalf("join: %+v %v", tg, err)
	}
	if c, ok, _ := e.st.Chat(a.ID, "j-x"); !ok || c.Title != "Group x" || c.Last == nil {
		t.Fatalf("stored: %+v %v", c, ok)
	}
	e.mu.Lock()
	told := slices.ContainsFunc(e.events, func(ev Event) bool { return ev.Kind == EvChat && ev.Chat.ID == "j-x" })
	e.mu.Unlock()
	if !told {
		t.Fatal("the joined chat was not told")
	}
	// Opening the invite again opens the chat.
	if tg, err = e.h.OpenLink(ctx, a.ID, link("+x")); err != nil || tg.Chat == nil || tg.Chat.ID != "j-x" {
		t.Fatalf("invite after join: %+v %v", tg, err)
	}

	// A chat that wants a request: nothing joined.
	if tg, err = e.h.JoinLink(ctx, a.ID, link("+request")); err != nil || !tg.Request || tg.Chat != nil {
		t.Fatalf("request: %+v %v", tg, err)
	}

	// A disabled account owns no links.
	if _, err := e.h.SetEnabled(a.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := e.h.LinkAccounts(link("c1")); len(got) != 0 {
		t.Fatalf("disabled account owns %v", got)
	}
}

func TestGetMessage(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.login(t, "gina")
	waitFor(t, "online", func() bool { return e.status(a.ID) == StatusOnline })
	info, _ := e.h.Account(a.ID)
	if !slices.Contains(info.Caps, provider.CapGetMessage) || !slices.Contains(info.Caps, provider.CapFormat) {
		t.Fatalf("caps %v", info.Caps)
	}
	m := e.srv.Inject("gina", "c2", "the original")
	// Not cached yet: from the messenger.
	got, err := e.h.Message(ctx, a.ID, "c2", m.ID)
	if err != nil || got.Text != "the original" || got.AccountID != a.ID || got.ChatID != "c2" {
		t.Fatalf("message: %+v %v", got, err)
	}
	if _, err := e.h.Message(ctx, a.ID, "c2", "nope"); err == nil {
		t.Fatal("a missing message was found")
	}

	// A forward links to its original.
	fw, err := e.h.Forward(ctx, a.ID, "c2", []string{m.ID}, "c1")
	if err != nil || len(fw) != 1 || fw[0].ForwardedLink != "https://"+fake.LinkHost+"/c2/"+m.ID {
		t.Fatalf("forward: %+v %v", fw, err)
	}
}

func TestDirectChat(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.login(t, "dora")
	waitFor(t, "online", func() bool { return e.status(a.ID) == StatusOnline })
	info, _ := e.h.Account(a.ID)
	if !slices.Contains(info.Caps, provider.CapDirect) {
		t.Fatalf("caps %v", info.Caps)
	}
	waitFor(t, "chat list", func() bool { cs, _ := e.h.Chats(nil, 0); return len(cs) == 10 })

	// The contact of a direct chat: that chat.
	c, err := e.h.DirectChat(ctx, a.ID, "pc1")
	if err != nil || c.ID != "c1" || c.AccountID != a.ID || c.Kind != model.ChatDirect {
		t.Fatalf("contact: %+v %v", c, err)
	}

	// A person of a group never written to: a new chat in the list, told.
	c, err = e.h.DirectChat(ctx, a.ID, "q1")
	if err != nil || c.ID != "q1" || c.Title != "Colleague 2" || c.Kind != model.ChatDirect {
		t.Fatalf("colleague: %+v %v", c, err)
	}
	if cs, _ := e.h.Chats(nil, 0); !slices.ContainsFunc(cs, func(x model.Chat) bool { return x.ID == "q1" }) {
		t.Fatal("the new chat is not in the list")
	}
	e.mu.Lock()
	told := slices.ContainsFunc(e.events, func(ev Event) bool { return ev.Kind == EvChat && ev.Chat.ID == "q1" })
	e.mu.Unlock()
	if !told {
		t.Fatal("no chat event")
	}
	if p, err := e.h.Profile(ctx, a.ID, "q1"); err != nil || p.Title != "Colleague 2" {
		t.Fatalf("profile: %+v %v", p, err)
	}

	// A group is not a person.
	if _, err := e.h.DirectChat(ctx, a.ID, "pc3"); !errors.Is(err, provider.ErrUnsupported) {
		t.Fatalf("group: %v", err)
	}
}
