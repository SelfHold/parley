package mailru

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-vcard"
	"github.com/emersion/go-webdav/carddav"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// cardBackend is a CardDAV server with one address book in memory.
type cardBackend struct {
	mu    sync.Mutex
	cards map[string]vcard.Card
}

const bookPath = "/username/contacts/main/"

func (b *cardBackend) CurrentUserPrincipal(context.Context) (string, error) { return "/username/", nil }
func (b *cardBackend) AddressBookHomeSetPath(context.Context) (string, error) {
	return "/username/contacts/", nil
}
func (b *cardBackend) ListAddressBooks(context.Context) ([]carddav.AddressBook, error) {
	return []carddav.AddressBook{{Path: bookPath, Name: "Contacts"}}, nil
}
func (b *cardBackend) GetAddressBook(context.Context, string) (*carddav.AddressBook, error) {
	return &carddav.AddressBook{Path: bookPath, Name: "Contacts"}, nil
}
func (b *cardBackend) CreateAddressBook(context.Context, *carddav.AddressBook) error { return nil }
func (b *cardBackend) DeleteAddressBook(context.Context, string) error               { return nil }
func (b *cardBackend) GetAddressObject(_ context.Context, p string, _ *carddav.AddressDataRequest) (*carddav.AddressObject, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c, ok := b.cards[p]
	if !ok {
		return nil, errors.New("not found")
	}
	return &carddav.AddressObject{Path: p, ETag: `"` + p + `"`, ModTime: time.Unix(0, 0), Card: c}, nil
}
func (b *cardBackend) ListAddressObjects(context.Context, string, *carddav.AddressDataRequest) ([]carddav.AddressObject, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []carddav.AddressObject
	for p, c := range b.cards {
		out = append(out, carddav.AddressObject{Path: p, ETag: `"` + p + `"`, ModTime: time.Unix(0, 0), Card: c})
	}
	return out, nil
}
func (b *cardBackend) QueryAddressObjects(ctx context.Context, p string, _ *carddav.AddressBookQuery) ([]carddav.AddressObject, error) {
	return b.ListAddressObjects(ctx, p, nil)
}
func (b *cardBackend) PutAddressObject(_ context.Context, p string, c vcard.Card, _ *carddav.PutAddressObjectOptions) (*carddav.AddressObject, error) {
	b.mu.Lock()
	b.cards[p] = c
	b.mu.Unlock()
	return &carddav.AddressObject{Path: p, ETag: `"` + p + `"`}, nil
}
func (b *cardBackend) DeleteAddressObject(_ context.Context, p string) error {
	b.mu.Lock()
	delete(b.cards, p)
	b.mu.Unlock()
	return nil
}

// cardServer checks the login user/password and serves one address book
// holding Anna, with a birthday Parley does not show.
func cardServer(t *testing.T, user string) (string, *cardBackend) {
	anna := vcard.Card{}
	anna.SetValue(vcard.FieldVersion, "3.0")
	anna.SetValue(vcard.FieldUID, "anna")
	anna.SetValue(vcard.FieldFormattedName, "Anna Petrova")
	anna.SetName(&vcard.Name{GivenName: "Anna", FamilyName: "Petrova"})
	anna.Add(vcard.FieldTelephone, &vcard.Field{Value: "+7 999 111-22-33", Params: vcard.Params{vcard.ParamType: {"CELL", "VOICE"}}})
	anna.Add(vcard.FieldEmail, &vcard.Field{Value: "anna@example.com", Params: vcard.Params{vcard.ParamType: {"INTERNET", "WORK"}}})
	anna.SetValue(vcard.FieldOrganization, "Acme;Sales")
	anna.SetValue(vcard.FieldBirthday, "1990-05-01")
	be := &cardBackend{cards: map[string]vcard.Card{bookPath + "anna.vcf": anna}}
	h := &carddav.Handler{Backend: be}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != user || p != "password" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		// Strict as Google: a multiget needs Depth: 0 and no allprop.
		if r.Method == "REPORT" {
			body, _ := io.ReadAll(r.Body)
			if bytes.Contains(body, []byte("addressbook-multiget")) && (r.Header.Get("Depth") != "0" || bytes.Contains(body, []byte("allprop"))) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, be
}

func TestCardDAV(t *testing.T) {
	base, be := cardServer(t, "username@gmail.com")
	ctx := context.Background()
	// Google gives the address book itself; it is found through its principal.
	cfg := config{Email: "username@gmail.com", Password: "password", CardDAV: base + bookPath}
	book, err := discoverAddressBook(ctx, http.DefaultClient, cfg)
	if err != nil || book != bookPath {
		t.Fatalf("discovery %q %v", book, err)
	}
	if _, err := discoverAddressBook(ctx, http.DefaultClient, config{Email: cfg.Email, Password: "bad", CardDAV: cfg.CardDAV}); err == nil {
		t.Fatal("a wrong password must fail discovery")
	}
	cfg.CardBook, cfg.IMAP, cfg.SMTP = book, "127.0.0.1:1", "127.0.0.1:1"
	sess, err := (&Provider{Plain: true}).Open(provider.Account{Params: cfg.params(methodServer)}, provider.Env{HTTP: http.DefaultClient})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sess.(provider.Calendars); ok {
		t.Fatal("calendar without CalDAV")
	}
	if _, ok := sess.(provider.Mailer); !ok {
		t.Fatal("no mail")
	}
	ed, ok := sess.(provider.ContactEditor)
	if !ok {
		t.Fatal("no contacts")
	}
	cs, err := sess.(provider.Contacts).Contacts(ctx)
	if err != nil || len(cs) != 1 {
		t.Fatalf("contacts %+v %v", cs, err)
	}
	a := cs[0]
	if a.ID != bookPath+"anna.vcf" || a.FirstName != "Anna" || a.LastName != "Petrova" || a.Org != "Acme" ||
		!slices.Equal(a.Phones, []model.ContactValue{{Value: "+7 999 111-22-33", Label: "cell"}}) ||
		!slices.Equal(a.Emails, []model.ContactValue{{Value: "anna@example.com", Label: "work"}}) {
		t.Fatalf("anna %+v", a)
	}

	a.LastName, a.Org = "Ivanova", "Globex"
	a.Phones = append(a.Phones, model.ContactValue{Value: "+7 495 000-00-00", Label: "work"})
	if _, err := ed.SaveContact(ctx, a); err != nil {
		t.Fatal(err)
	}
	be.mu.Lock()
	card := be.cards[bookPath+"anna.vcf"]
	be.mu.Unlock()
	if card.PreferredValue(vcard.FieldBirthday) != "1990-05-01" || card.PreferredValue(vcard.FieldOrganization) != "Globex;Sales" ||
		card.PreferredValue(vcard.FieldFormattedName) != "Anna Ivanova" || len(card[vcard.FieldTelephone]) != 2 {
		t.Fatalf("edited card %v", card)
	}

	boris, err := ed.SaveContact(ctx, model.Contact{FirstName: "Boris", Emails: []model.ContactValue{{Value: "boris@example.com"}}})
	if err != nil || boris.ID == "" || boris.FirstName != "Boris" {
		t.Fatalf("new %+v %v", boris, err)
	}
	if cs, _ = sess.(provider.Contacts).Contacts(ctx); len(cs) != 2 {
		t.Fatalf("after create %+v", cs)
	}
	if err := ed.DeleteContact(ctx, boris.ID); err != nil {
		t.Fatal(err)
	}
	if err := ed.DeleteContact(ctx, "/other/book/x.vcf"); err == nil {
		t.Fatal("a card outside the address book must be refused")
	}
	be.mu.Lock()
	n := len(be.cards)
	be.mu.Unlock()
	if n != 1 {
		t.Fatalf("cards left: %d", n)
	}
}

// SignIn checks the password over IMAP and keeps the DAV servers that
// answer: here the address book, not the calendar.
func TestSignIn(t *testing.T) {
	imapAddr, _ := imapServer(t)
	base, _ := cardServer(t, "username")
	p := &Provider{Plain: true}
	ctx := context.Background()
	srv := Servers{
		IMAP: imapAddr, SMTP: "127.0.0.1:1",
		CalDAV:  []string{base + "/nothing/"},
		CardDAV: []string{"http://127.0.0.1:1/{email}/", base + "/{email}/contacts/main/"},
	}
	var logged []string
	logf := func(f string, a ...any) { logged = append(logged, f) }
	params, err := p.SignIn(ctx, http.DefaultClient, "app", "username", "password", srv, logf)
	if err != nil {
		t.Fatal(err)
	}
	if params["method"] != "app" || params["caldav"] != "" || params["carddav"] != base+"/username/contacts/main/" || params["carddav_book"] != bookPath {
		t.Fatalf("params %v", params)
	}
	if len(logged) == 0 {
		t.Fatal("the servers that failed are not logged")
	}
	if _, err := p.SignIn(ctx, http.DefaultClient, "app", "username", "bad", srv, logf); !errors.Is(err, provider.ErrAuth) {
		t.Fatalf("wrong password: %v", err)
	}
}
