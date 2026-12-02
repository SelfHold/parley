package hub

import (
	"context"
	"errors"
	"slices"
	"testing"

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
