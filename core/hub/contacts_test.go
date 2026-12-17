package hub

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
	"github.com/SelfHold/parley/core/providers/fake"
)

func TestPhoneKey(t *testing.T) {
	for _, tc := range []struct{ a, b string }{
		{"+7 916 123-45-67", "89161234567"},
		{"+7 (916) 1234567", "79161234567"},
		{"+49 30 1234567", "0049301234567"},
	} {
		if model.PhoneKey(tc.a) != model.PhoneKey(tc.b) || model.PhoneKey(tc.a) == "" {
			t.Errorf("%q and %q differ: %q %q", tc.a, tc.b, model.PhoneKey(tc.a), model.PhoneKey(tc.b))
		}
	}
	if model.PhoneKey("900") != "" || model.PhoneKey("") != "" {
		t.Error("a short code is a key")
	}
	if model.EmailKey(" Anna@Example.COM ") != "anna@example.com" || model.EmailKey("anna") != "" {
		t.Error("email key")
	}
}

func phone(v string) []model.ContactValue { return []model.ContactValue{{Value: v}} }
func email(v string) []model.ContactValue { return []model.ContactValue{{Value: v}} }

func TestJoin(t *testing.T) {
	cs := []model.Contact{
		{AccountID: "tg", ID: "u1", FirstName: "Anna", Phones: phone("+79161234567"), UserID: "u1", Avatar: "a:u1:1"},
		{AccountID: "g", ID: "people/c1", FirstName: "Anna", LastName: "Petrova", Phones: phone("8 916 123-45-67"), Emails: email("anna@example.com")},
		{AccountID: model.PhoneBook, ID: "7", FirstName: "Anya", Emails: email("ANNA@example.com")},
		// Joined to Anna only through the phone book's address: no.
		{AccountID: "g", ID: "people/c2", FirstName: "Boris", Phones: phone("+7 903 555-01-02")},
		{AccountID: "tg", ID: "u2", FirstName: "Boris", LastName: "I.", Phones: phone("+79035550102")},
		{AccountID: "tg", ID: "u3", Username: "clara"}, // no phone: alone
		{AccountID: "g", ID: "people/c3", Phones: phone("112")},
		{AccountID: "g", ID: "people/c4", Phones: phone("112")}, // short codes join nobody
	}
	rank := func(a string) int { return map[string]int{model.PhoneBook: 0, "g": 1, "tg": 2}[a] }
	ps := Join(cs, rank)
	names := []string{}
	for _, p := range ps {
		names = append(names, p.Name)
	}
	if !slices.Equal(names, []string{"112", "112", "Anya", "Boris", "clara"}) {
		t.Fatalf("people %q", names)
	}
	anna := ps[2]
	if len(anna.Contacts) != 3 || anna.Contacts[0].AccountID != model.PhoneBook || anna.Contacts[1].AccountID != "g" {
		t.Fatalf("anna %+v", anna.Contacts)
	}
	if len(anna.Phones) != 1 || len(anna.Emails) != 1 || anna.Avatar != "a:u1:1" || anna.AvatarAccount != "tg" {
		t.Fatalf("anna %+v", anna)
	}
	if anna.ID != "g/people/c1" {
		t.Fatalf("anna id %q", anna.ID)
	}
	// The same contacts in another order: the same people.
	rev := slices.Clone(cs)
	slices.Reverse(rev)
	if again := Join(rev, rank); again[2].ID != anna.ID || len(again) != len(ps) {
		t.Fatal("order changes the result")
	}
	// Boris takes the name of the first source that has one: Google's.
	if b := ps[3]; b.Name != "Boris" || len(b.Contacts) != 2 {
		t.Fatalf("boris %+v", b)
	}
}

func TestMirrorEntries(t *testing.T) {
	ps := Join([]model.Contact{
		{AccountID: "g", ID: "c1", FirstName: "Anna", Phones: phone("+79161234567")},
		{AccountID: model.PhoneBook, ID: "1", FirstName: "Anna", Phones: phone("89161234567")},
		{AccountID: "g", ID: "c2", FirstName: "Boris", LastName: "Ivanov", Emails: email("b@example.org")},
		{AccountID: "tg", ID: "u3", FirstName: "Clara"}, // nothing to reach her by on the phone
		{AccountID: "g", ID: "c4", Org: "Travel Agency", Phones: phone("+1 555 0100")},
		{AccountID: "g", ID: "c5", Emails: email("x@example.org")},
	}, nil)
	es := MirrorEntries(ps)
	if len(es) != 3 || es[0].ID != "g/c2" || es[0].FirstName != "Boris" || es[0].LastName != "Ivanov" || es[0].AccountID != model.PhoneBook {
		t.Fatalf("mirror %+v", es)
	}
	// Named only by the organization or the address: no name repeats it.
	if es[1].FirstName != "" || es[1].Org != "Travel Agency" || es[2].FirstName != "" {
		t.Fatalf("unnamed %+v", es[1:])
	}
}

func TestPeopleAndPhoneBook(t *testing.T) {
	mirrorDelay = 20 * time.Millisecond
	e := newEnv(t)
	a := e.login(t, "Alice")
	b := e.login(t, "Bob")
	waitFor(t, "online", func() bool { return e.status(a.ID) == StatusOnline && e.status(b.ID) == StatusOnline })
	ctx := context.Background()

	info, _ := e.h.Account(a.ID)
	if !slices.Contains(info.Caps, provider.CapContacts) || !slices.Contains(info.Caps, provider.CapEditContacts) {
		t.Fatalf("caps %v", info.Caps)
	}
	ps, errs := e.h.People(ctx, nil)
	if len(errs) > 0 || len(ps) == 0 {
		t.Fatalf("people %v %v", ps, errs)
	}
	// "Anna Petrova" (address) and "Anna P." (phone, the same address in
	// other case) join; so do the two Borises (8 903… and +7903…).
	for _, p := range ps {
		for _, c := range p.Contacts {
			for _, q := range ps {
				if q.ID != p.ID && slices.ContainsFunc(q.Contacts, func(x model.Contact) bool {
					return x.AccountID == c.AccountID && x.ID == c.ID
				}) {
					t.Fatalf("a contact in two people: %+v", c)
				}
			}
		}
	}

	// A new contact to two places at once; an unknown place fails alone.
	got, errs, err := e.h.CreateContact(ctx, model.Contact{FirstName: " Zoe ", Phones: phone("+1 555 0199")}, []string{a.ID, "nope"})
	if err != nil || len(got) != 1 || got[0].FirstName != "Zoe" || got[0].AccountID != a.ID || len(errs) != 1 || errs[0].Account != "nope" {
		t.Fatalf("create %+v %v %v", got, errs, err)
	}
	if _, _, err := e.h.CreateContact(ctx, model.Contact{}, []string{a.ID}); err == nil {
		t.Fatal("an empty contact was saved")
	}
	if _, _, err := e.h.CreateContact(ctx, model.Contact{FirstName: "X"}, nil); err == nil {
		t.Fatal("saved nowhere")
	}
	if _, err := e.h.SaveContact(ctx, model.Contact{AccountID: a.ID, FirstName: "X", Emails: email("no address")}); err == nil {
		t.Fatal("a bad address was saved")
	}
	ps, _ = e.h.People(ctx, nil)
	if !slices.ContainsFunc(ps, func(p model.Person) bool { return p.Name == "Zoe" }) {
		t.Fatal("the new contact is not read back")
	}

	// The phone book: its people join the accounts', and it gets those
	// only the accounts know.
	pb := &fake.PhoneBook{}
	pb.Add(model.Contact{FirstName: "Zoe", LastName: "Phone", Phones: phone("+15550199")})
	e.h.SetPhoneBook(pb)
	if !e.h.HasPhoneBook() {
		t.Fatal("no phone book")
	}
	waitFor(t, "mirror", func() bool { _, n := pb.Mirrored(); return n >= 1 })
	ms, n := pb.Mirrored()
	if slices.ContainsFunc(ms, func(c model.Contact) bool { return c.FirstName == "Zoe" }) {
		t.Fatal("a person of the phone book was mirrored to it")
	}
	if !slices.ContainsFunc(ms, func(c model.Contact) bool { return c.FirstName == "Clara" }) {
		t.Fatalf("mirror %+v", ms)
	}
	ps, _ = e.h.People(ctx, nil)
	zoe := ps[slices.IndexFunc(ps, func(p model.Person) bool { return p.Name == "Zoe Phone" })]
	if len(zoe.Contacts) != 2 || zoe.Contacts[0].AccountID != model.PhoneBook {
		t.Fatalf("zoe %+v", zoe)
	}
	srcs := e.h.ContactSources()
	if len(srcs) != 3 || srcs[2].Account != model.PhoneBook || !srcs[2].Editable {
		t.Fatalf("sources %+v", srcs)
	}

	// Nothing changed: no second write.
	time.Sleep(100 * time.Millisecond)
	if _, n2 := pb.Mirrored(); n2 != n {
		t.Fatalf("mirrored again without a change: %d → %d", n, n2)
	}
	// Deleting Clara from both accounts takes her off the phone.
	for _, p := range ps {
		if p.Name == "Clara Schmidt" {
			for _, c := range p.Contacts {
				if err := e.h.DeleteContact(ctx, c.AccountID, c.ID); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	waitFor(t, "mirror without Clara", func() bool {
		ms, _ := pb.Mirrored()
		return !slices.ContainsFunc(ms, func(c model.Contact) bool { return c.FirstName == "Clara" })
	})
	e.h.SetPhoneBook(nil)
	if _, errs := e.h.People(ctx, []string{model.PhoneBook}); len(errs) != 0 {
		// A detached phone book is no source at all.
		t.Fatalf("errs %v", errs)
	}
}
