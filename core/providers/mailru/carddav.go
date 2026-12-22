package mailru

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/emersion/go-vcard"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/carddav"

	"github.com/SelfHold/parley/core/crypto"
	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// Contacts over CardDAV, for accounts whose settings name an address book
// server (Google signed in with an app password). A contact's id is the
// path of its vCard.

type cardClient struct {
	c    *carddav.Client
	raw  davRaw
	book string // the address book's path, ending in "/"
}

func cardDAVClient(hc *http.Client, cfg config, base string, logf func(string, ...any)) (*carddav.Client, error) {
	c, _, err := cardDAVClients(hc, cfg, base, logf)
	return c, err
}

func cardDAVClients(hc *http.Client, cfg config, base string, logf func(string, ...any)) (*carddav.Client, davRaw, error) {
	u, err := url.Parse(base)
	if err != nil {
		return nil, davRaw{}, err
	}
	h := keepSlash{webdav.HTTPClientWithBasicAuth(hc, cfg.Email, cfg.Password), u.Path, logf}
	c, err := carddav.NewClient(h, base)
	return c, davRaw{hc: h, base: u}, err
}

// discoverAddressBook finds the account's first address book: through the
// principal at the address given (or its /.well-known/carddav), else the
// address names the address book itself.
func discoverAddressBook(ctx context.Context, hc *http.Client, cfg config) (string, error) {
	var firstErr error
	try := func(base string, find func(c *carddav.Client) (string, error)) string {
		c, err := cardDAVClient(hc, cfg, base, nil)
		if err == nil {
			var home string
			if home, err = find(c); err == nil {
				var books []carddav.AddressBook
				if books, err = c.FindAddressBooks(ctx, home); err == nil {
					if len(books) > 0 {
						return books[0].Path
					}
					err = errors.New("carddav: no address book")
				}
			}
		}
		if firstErr == nil {
			firstErr = err
		}
		return ""
	}
	viaPrincipal := func(c *carddav.Client) (string, error) {
		p, err := c.FindCurrentUserPrincipal(ctx)
		if err != nil {
			return "", err
		}
		return c.FindAddressBookHomeSet(ctx, p)
	}
	for _, base := range []string{cfg.CardDAV, strings.TrimSuffix(cfg.CardDAV, "/") + "/.well-known/carddav"} {
		if book := try(base, viaPrincipal); book != "" {
			return book, nil
		}
	}
	if u, err := url.Parse(cfg.CardDAV); err == nil {
		if book := try(cfg.CardDAV, func(*carddav.Client) (string, error) { return u.Path, nil }); book != "" {
			return book, nil
		}
	}
	return "", firstErr
}

func newCardClient(hc *http.Client, cfg config, logf func(string, ...any)) (*cardClient, error) {
	c, raw, err := cardDAVClients(hc, cfg, cfg.CardDAV, logf)
	if err != nil {
		return nil, err
	}
	book := cfg.CardBook
	if book == "" {
		u, err := url.Parse(cfg.CardDAV)
		if err != nil {
			return nil, err
		}
		book = u.Path
	}
	if !strings.HasSuffix(book, "/") {
		book += "/"
	}
	return &cardClient{c: c, raw: raw, book: book}, nil
}

// list returns the paths of the address book's cards. It asks for no
// property a server might leave out (go-webdav's ReadDir needs them all).
func (k *cardClient) list(ctx context.Context) ([]string, error) {
	body := xml.Header + `<D:propfind xmlns:D="DAV:"><D:prop><D:getetag/></D:prop></D:propfind>`
	resp, err := k.raw.do(ctx, "PROPFIND", k.book, map[string]string{"Depth": "1", "Content-Type": "application/xml; charset=utf-8"}, []byte(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var ms multistatus
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&ms); err != nil {
		return nil, fmt.Errorf("carddav: PROPFIND %s: %w", k.book, err)
	}
	var out []string
	for _, r := range ms.Responses {
		u, err := url.Parse(strings.TrimSpace(r.Href))
		if err != nil || u.Path == "" || strings.HasSuffix(u.Path, "/") || path.Clean(u.Path) == path.Clean(k.book) {
			continue // the address book itself, or a collection
		}
		out = append(out, u.Path)
	}
	return out, nil
}

// Contacts lists the address book, then reads its cards in batches, and
// one by one those a batch came back without.
func (k *cardClient) Contacts(ctx context.Context) ([]model.Contact, error) {
	paths, err := k.list(ctx)
	if err != nil {
		return nil, err
	}
	var out []model.Contact
	var firstErr error
	for len(paths) > 0 {
		n := min(len(paths), 100)
		got, err := k.multiget(ctx, paths[:n])
		if err != nil && firstErr == nil {
			firstErr = err
		}
		for _, p := range paths[:n] {
			card, ok := got[p]
			if !ok {
				o, err := k.c.GetAddressObject(ctx, p)
				if err != nil {
					if firstErr == nil {
						firstErr = fmt.Errorf("carddav: %s: %w", p, err)
					}
					continue
				}
				card = o.Card
			}
			out = append(out, contactOf(p, card))
		}
		paths = paths[n:]
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// multiget reads cards by path. It is written here rather than taken from
// go-webdav, which sends Depth: 1 and <address-data><allprop/>: Google
// refuses both with 400.
func (k *cardClient) multiget(ctx context.Context, paths []string) (map[string]vcard.Card, error) {
	var b strings.Builder
	b.WriteString(`<C:addressbook-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><D:getetag/><C:address-data/></D:prop>`)
	for _, p := range paths {
		b.WriteString("<D:href>")
		xml.EscapeText(&b, []byte((&url.URL{Path: p}).EscapedPath()))
		b.WriteString("</D:href>")
	}
	b.WriteString("</C:addressbook-multiget>")
	raws, err := k.raw.reportDepth(ctx, k.book, "0", b.String())
	if err != nil {
		return nil, fmt.Errorf("carddav: %w", err)
	}
	out := map[string]vcard.Card{}
	for _, r := range raws {
		if r.data == "" {
			continue
		}
		if card, err := vcard.NewDecoder(strings.NewReader(r.data)).Decode(); err == nil {
			out[r.path] = card
		}
	}
	return out, nil
}

func (k *cardClient) ContactRules() model.ContactRules { return model.ContactRules{} }

// object checks that id is a card of this address book.
func (k *cardClient) object(id string) (string, error) {
	if !strings.HasPrefix(id, k.book) || strings.Contains(id, "..") || strings.ContainsAny(id, "?#") || strings.HasSuffix(id, "/") {
		return "", fmt.Errorf("carddav: bad contact id %q", id)
	}
	return id, nil
}

func (k *cardClient) SaveContact(ctx context.Context, c model.Contact) (model.Contact, error) {
	var p string
	card := vcard.Card{}
	if c.ID == "" {
		uid := crypto.RandomID(16)
		p = k.book + uid + ".vcf"
		card.SetValue(vcard.FieldVersion, "3.0")
		card.SetValue(vcard.FieldUID, uid)
	} else {
		var err error
		if p, err = k.object(c.ID); err != nil {
			return model.Contact{}, err
		}
		// What Parley does not show (addresses, birthdays, notes) stays.
		cur, err := k.c.GetAddressObject(ctx, p)
		if err != nil {
			return model.Contact{}, fmt.Errorf("carddav: %w", err)
		}
		card = cur.Card
	}
	fillCard(card, c)
	if _, err := k.c.PutAddressObject(ctx, p, card); err != nil {
		return model.Contact{}, fmt.Errorf("carddav: %w", err)
	}
	return contactOf(p, card), nil
}

func (k *cardClient) DeleteContact(ctx context.Context, id string) error {
	p, err := k.object(id)
	if err != nil {
		return err
	}
	if err := k.c.RemoveAll(ctx, p); err != nil {
		return fmt.Errorf("carddav: %w", err)
	}
	return nil
}

var _ provider.ContactEditor = (*cardClient)(nil)

// --- vCards ------------------------------------------------------------------

// cardLabel is the first TYPE of a value that says what it is.
func cardLabel(f *vcard.Field) string {
	for _, t := range f.Params.Types() {
		switch t = strings.ToLower(t); t {
		case "pref", "voice", "internet", "x400":
		default:
			return t
		}
	}
	return ""
}

func cardValues(card vcard.Card, key string) []model.ContactValue {
	var out []model.ContactValue
	for _, f := range card[key] {
		v := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(f.Value, "tel:"), "mailto:"))
		if v != "" {
			out = append(out, model.ContactValue{Value: v, Label: cardLabel(f)})
		}
	}
	return out
}

func contactOf(p string, card vcard.Card) model.Contact {
	c := model.Contact{ID: p, Phones: cardValues(card, vcard.FieldTelephone), Emails: cardValues(card, vcard.FieldEmail)}
	if n := card.Name(); n != nil {
		c.FirstName, c.LastName = n.GivenName, n.FamilyName
	}
	if c.FirstName == "" && c.LastName == "" {
		c.FirstName = card.PreferredValue(vcard.FieldFormattedName)
	}
	c.Org, _, _ = strings.Cut(card.PreferredValue(vcard.FieldOrganization), ";")
	return c
}

func setValues(card vcard.Card, key string, vs []model.ContactValue) {
	delete(card, key)
	for _, v := range vs {
		if v = (model.ContactValue{Value: strings.TrimSpace(v.Value), Label: strings.TrimSpace(v.Label)}); v.Value == "" {
			continue
		}
		f := &vcard.Field{Value: v.Value, Params: vcard.Params{}}
		if v.Label != "" {
			f.Params.Set(vcard.ParamType, strings.ToUpper(v.Label))
		}
		card.Add(key, f)
	}
}

// fillCard writes the fields Parley edits into card and leaves the rest.
func fillCard(card vcard.Card, c model.Contact) {
	n := vcard.Name{Field: &vcard.Field{}}
	if cur := card.Name(); cur != nil {
		n = *cur
	}
	n.GivenName, n.FamilyName = strings.TrimSpace(c.FirstName), strings.TrimSpace(c.LastName)
	card.SetName(&n)
	c.ID = ""
	card.SetValue(vcard.FieldFormattedName, c.Name())
	setValues(card, vcard.FieldTelephone, c.Phones)
	setValues(card, vcard.FieldEmail, c.Emails)
	_, dept, _ := strings.Cut(card.PreferredValue(vcard.FieldOrganization), ";")
	switch org := strings.TrimSpace(c.Org); {
	case org == "":
		delete(card, vcard.FieldOrganization)
	case dept != "":
		card.SetValue(vcard.FieldOrganization, org+";"+dept)
	default:
		card.SetValue(vcard.FieldOrganization, org)
	}
}
