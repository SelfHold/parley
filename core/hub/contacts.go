package hub

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SelfHold/parley/core/eventlog"
	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// Contacts are not cached on disk either: every account's address book
// (and the phone book, on Android) is read into memory, and the hub
// joins the entries that share a phone number or an e-mail address into
// people. The phone book also gets the people only the accounts know
// (Mirror), so that the phone's own apps see them.

// EvContacts: the contacts of AccountID (model.PhoneBook: the phone
// book) changed: read them again.
const EvContacts EventKind = 110

// contactTTL: how long an address book is used before it is read again
// (changes the sessions report drop it earlier).
const contactTTL = 10 * time.Minute

// mirrorDelay gathers changes before the phone book is brought up to date.
var mirrorDelay = 3 * time.Second

type contactCache struct {
	mu    sync.Mutex
	lists map[string]contactEntry // by account; kept past the TTL for the mirror
	phone provider.PhoneBook
	gen   int // counts SetPhoneBook calls: a mirror for an older one is dropped

	mirrorMu sync.Mutex // one Mirror at a time
	mirrored string     // hash of what the phone book holds; "": unknown
	timer    *time.Timer
}

type contactEntry struct {
	list []model.Contact
	at   time.Time
}

// SetPhoneBook attaches the device's phone book (nil: detaches it). An
// attached phone book is read with the accounts and brought up to date
// with them.
func (h *Hub) SetPhoneBook(pb provider.PhoneBook) {
	c := &h.contacts
	c.mu.Lock()
	c.phone = pb
	c.gen++
	delete(c.lists, model.PhoneBook)
	c.mu.Unlock()
	c.mirrorMu.Lock()
	c.mirrored = ""
	c.mirrorMu.Unlock()
	h.emit(Event{Kind: EvContacts, AccountID: model.PhoneBook})
	if pb != nil {
		h.mirrorSoon()
	}
}

// HasPhoneBook says whether a phone book is attached.
func (h *Hub) HasPhoneBook() bool {
	h.contacts.mu.Lock()
	defer h.contacts.mu.Unlock()
	return h.contacts.phone != nil
}

func (h *Hub) phoneBook() provider.PhoneBook {
	h.contacts.mu.Lock()
	defer h.contacts.mu.Unlock()
	return h.contacts.phone
}

func (h *Hub) contactsOf(acct string) (provider.Contacts, error) {
	if acct == model.PhoneBook {
		if pb := h.phoneBook(); pb != nil {
			return pb, nil
		}
		return nil, errors.New("the phone book is not connected")
	}
	s, err := h.session(acct)
	if err != nil {
		return nil, err
	}
	c, ok := s.(provider.Contacts)
	if !ok {
		return nil, provider.ErrUnsupported
	}
	return c, nil
}

func (h *Hub) contactEditor(acct string) (provider.ContactEditor, error) {
	c, err := h.contactsOf(acct)
	if err != nil {
		return nil, err
	}
	e, ok := c.(provider.ContactEditor)
	if !ok {
		return nil, fmt.Errorf("these contacts are read-only: %w", provider.ErrUnsupported)
	}
	return e, nil
}

func isContacts(s provider.Session) bool { _, ok := s.(provider.Contacts); return ok }

// contactList returns an account's address book, from memory when fresh.
func (h *Hub) contactList(ctx context.Context, acct string) ([]model.Contact, error) {
	c := &h.contacts
	c.mu.Lock()
	e, ok := c.lists[acct]
	c.mu.Unlock()
	if ok && time.Since(e.at) < contactTTL {
		return e.list, nil
	}
	src, err := h.contactsOf(acct)
	if err != nil {
		return nil, err
	}
	list, err := src.Contacts(ctx)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].AccountID = acct
	}
	c.mu.Lock()
	if c.lists == nil {
		c.lists = map[string]contactEntry{}
	}
	c.lists[acct] = contactEntry{list: list, at: time.Now()}
	c.mu.Unlock()
	return list, nil
}

// ContactSource is a place contacts are read from and saved to.
type ContactSource struct {
	Account  string // an account id, or model.PhoneBook
	Editable bool
	Rules    model.ContactRules
}

// ContactSources lists the accounts with contacts, then the phone book
// when one is attached: where a new contact can go.
func (h *Hub) ContactSources() []ContactSource {
	var out []ContactSource
	for _, a := range h.contactSources(nil) {
		src := ContactSource{Account: a}
		if e, err := h.contactEditor(a); err == nil {
			src.Editable, src.Rules = true, e.ContactRules()
		}
		out = append(out, src)
	}
	return out
}

// contactSources lists the accounts with contacts (all when none are
// given), then the phone book when one is attached.
func (h *Hub) contactSources(accounts []string) []string {
	explicit := len(accounts) > 0
	out := slices.DeleteFunc(slices.Clone(h.withCap(accounts, isContacts)), func(a string) bool { return a == model.PhoneBook })
	if h.HasPhoneBook() && (!explicit || slices.Contains(accounts, model.PhoneBook)) {
		out = append(out, model.PhoneBook)
	}
	return out
}

// People returns the contacts of the given sources (all when empty:
// every account with contacts and the phone book) joined into people,
// sorted by name.
func (h *Hub) People(ctx context.Context, accounts []string) ([]model.Person, []AccountError) {
	sources := h.contactSources(accounts)
	var mu sync.Mutex
	got := map[string][]model.Contact{}
	errs := fanOut(ctx, sources, func(ctx context.Context, a string) error {
		list, err := h.contactList(ctx, a)
		if err == nil {
			mu.Lock()
			got[a] = list
			mu.Unlock()
		}
		return err
	})
	var all []model.Contact
	for _, a := range sources {
		all = append(all, got[a]...)
	}
	if len(accounts) == 0 {
		h.mirrorSoon()
	}
	return Join(all, h.sourceOrder()), errs
}

// sourceOrder ranks sources for a person's own order: the phone book,
// then the accounts as the user ordered them.
func (h *Hub) sourceOrder() func(string) int {
	rank := map[string]int{model.PhoneBook: 0}
	for i, a := range h.v.Config().Accounts {
		rank[a.ID] = i + 1
	}
	return func(acct string) int {
		if r, ok := rank[acct]; ok {
			return r
		}
		return len(rank) + 1
	}
}

// Join groups contacts that share a phone number (model.PhoneKey) or an
// e-mail address (model.EmailKey), also through others (A shares a
// phone with B, B an address with C: one person). rank orders sources
// (lower first); the result is sorted by name, then id.
func Join(contacts []model.Contact, rank func(acct string) int) []model.Person {
	if rank == nil {
		rank = func(string) int { return 0 }
	}
	cs := slices.Clone(contacts)
	slices.SortStableFunc(cs, func(a, b model.Contact) int {
		if c := cmp.Compare(rank(a.AccountID), rank(b.AccountID)); c != 0 {
			return c
		}
		if c := cmp.Compare(a.AccountID, b.AccountID); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	parent := make([]int, len(cs))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	union := func(a, b int) {
		if ra, rb := find(a), find(b); ra != rb {
			if rb < ra {
				ra, rb = rb, ra
			}
			parent[rb] = ra
		}
	}
	owner := map[string]int{}
	link := func(kind, key string, i int) {
		if key == "" {
			return
		}
		key = kind + key
		if j, ok := owner[key]; ok {
			union(i, j)
		} else {
			owner[key] = i
		}
	}
	for i, c := range cs {
		for _, p := range c.Phones {
			link("p:", model.PhoneKey(p.Value), i)
		}
		for _, e := range c.Emails {
			link("e:", model.EmailKey(e.Value), i)
		}
	}
	groups := map[int][]model.Contact{}
	var roots []int
	for i, c := range cs {
		r := find(i)
		if _, ok := groups[r]; !ok {
			roots = append(roots, r)
		}
		groups[r] = append(groups[r], c)
	}
	out := make([]model.Person, 0, len(roots))
	for _, r := range roots {
		out = append(out, person(groups[r]))
	}
	slices.SortFunc(out, func(a, b model.Person) int {
		if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

// person joins the contacts of one person, given in source order.
func person(cs []model.Contact) model.Person {
	p := model.Person{Contacts: cs}
	for _, c := range cs {
		key := c.AccountID + "/" + c.ID
		if p.ID == "" || key < p.ID {
			p.ID = key
		}
	}
	for _, c := range cs {
		if n := strings.TrimSpace(c.FirstName + " " + c.LastName); n != "" {
			p.Name = n
			break
		}
	}
	seenPhone, seenEmail := map[string]bool{}, map[string]bool{}
	for _, c := range cs {
		if p.Name == "" {
			p.Name = c.Name()
		}
		if p.Org == "" {
			p.Org = c.Org
		}
		if p.Avatar == "" && c.Avatar != "" {
			p.Avatar, p.AvatarAccount = c.Avatar, c.AccountID
		}
		for _, v := range c.Phones {
			k := model.PhoneKey(v.Value)
			if k == "" {
				k = v.Value
			}
			if strings.TrimSpace(v.Value) != "" && !seenPhone[k] {
				seenPhone[k] = true
				p.Phones = append(p.Phones, v)
			}
		}
		for _, v := range c.Emails {
			k := model.EmailKey(v.Value)
			if k != "" && !seenEmail[k] {
				seenEmail[k] = true
				p.Emails = append(p.Emails, v)
			}
		}
	}
	return p
}

// cleanContact trims a contact to save and checks that something names it.
func cleanContact(c model.Contact) (model.Contact, error) {
	c.FirstName, c.LastName, c.Org = strings.TrimSpace(c.FirstName), strings.TrimSpace(c.LastName), strings.TrimSpace(c.Org)
	clean := func(vs []model.ContactValue) []model.ContactValue {
		var out []model.ContactValue
		for _, v := range vs {
			v.Value, v.Label = strings.TrimSpace(v.Value), strings.TrimSpace(v.Label)
			if v.Value != "" {
				out = append(out, v)
			}
		}
		return out
	}
	c.Phones, c.Emails = clean(c.Phones), clean(c.Emails)
	for _, e := range c.Emails {
		if model.EmailKey(e.Value) == "" {
			return c, fmt.Errorf("%q is not an e-mail address", e.Value)
		}
	}
	if c.FirstName == "" && c.LastName == "" && c.Org == "" && len(c.Phones) == 0 && len(c.Emails) == 0 {
		return c, errors.New("a contact needs a name, a phone number or an e-mail address")
	}
	return c, nil
}

// SaveContact creates (empty ID) or changes one contact of c.AccountID.
func (h *Hub) SaveContact(ctx context.Context, c model.Contact) (model.Contact, error) {
	c, err := cleanContact(c)
	if err != nil {
		return model.Contact{}, err
	}
	acct := c.AccountID
	e, err := h.contactEditor(acct)
	if err != nil {
		return model.Contact{}, err
	}
	out, err := e.SaveContact(ctx, c)
	if err != nil {
		return model.Contact{}, err
	}
	out.AccountID = acct
	h.logf(eventlog.Info, "contacts", acct, "saved a contact")
	h.contactsChanged(acct)
	return out, nil
}

// CreateContact saves a new contact to each of accounts (the phone book
// too): where it is to live. It returns what was stored and, by
// account, what failed; nothing is undone when one fails.
func (h *Hub) CreateContact(ctx context.Context, c model.Contact, accounts []string) ([]model.Contact, []AccountError, error) {
	if len(accounts) == 0 {
		return nil, nil, errors.New("choose where to save the contact")
	}
	if _, err := cleanContact(c); err != nil {
		return nil, nil, err
	}
	var mu sync.Mutex
	saved := map[string]model.Contact{}
	errs := fanOut(ctx, accounts, func(ctx context.Context, a string) error {
		in := c
		in.AccountID, in.ID = a, ""
		out, err := h.SaveContact(ctx, in)
		if err == nil {
			mu.Lock()
			saved[a] = out
			mu.Unlock()
		}
		return err
	})
	var out []model.Contact
	for _, a := range accounts {
		if s, ok := saved[a]; ok {
			out = append(out, s)
		}
	}
	return out, errs, nil
}

// DeleteContact deletes one contact of an account (or the phone book).
func (h *Hub) DeleteContact(ctx context.Context, acct, id string) error {
	e, err := h.contactEditor(acct)
	if err != nil {
		return err
	}
	if err := e.DeleteContact(ctx, id); err != nil {
		return err
	}
	h.logf(eventlog.Info, "contacts", acct, "deleted a contact")
	h.contactsChanged(acct)
	return nil
}

// contactsChanged drops an address book from memory and tells the app.
func (h *Hub) contactsChanged(acct string) {
	h.contacts.mu.Lock()
	if e, ok := h.contacts.lists[acct]; ok {
		e.at = time.Time{} // stale, but still what the mirror knows
		h.contacts.lists[acct] = e
	}
	h.contacts.mu.Unlock()
	h.emit(Event{Kind: EvContacts, AccountID: acct})
	h.mirrorSoon()
}

// --- the phone book's copy of the accounts' people ------------------------

// mirrorSoon brings the phone book up to date a moment later, once for
// changes that come together.
func (h *Hub) mirrorSoon() {
	c := &h.contacts
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.phone == nil || h.ctx.Err() != nil {
		return
	}
	if c.timer != nil {
		c.timer.Stop()
	}
	c.timer = time.AfterFunc(mirrorDelay, func() {
		ctx, cancel := context.WithTimeout(h.ctx, 2*perAccount)
		defer cancel()
		if err := h.mirror(ctx); err != nil {
			h.logf(eventlog.Error, "contacts", model.PhoneBook, "phone book: %v", err)
		}
	})
}

// MirrorEntries are what the phone book is to hold for people: the
// people with a phone number or an address and no phone book entry, as
// one contact each (ID: the person's id).
func MirrorEntries(people []model.Person) []model.Contact {
	var out []model.Contact
	for _, p := range people {
		if len(p.Phones) == 0 && len(p.Emails) == 0 {
			continue
		}
		if slices.ContainsFunc(p.Contacts, func(c model.Contact) bool { return c.AccountID == model.PhoneBook }) {
			continue
		}
		e := model.Contact{AccountID: model.PhoneBook, ID: p.ID, Phones: p.Phones, Emails: p.Emails, Org: p.Org}
		for _, c := range p.Contacts {
			if c.FirstName != "" || c.LastName != "" {
				e.FirstName, e.LastName = c.FirstName, c.LastName
				break
			}
		}
		// A person named only by its organization, number or address shows
		// as that in the phone book: no name to repeat it.
		named := p.Name != p.Org && !slices.ContainsFunc(append(slices.Clone(p.Phones), p.Emails...), func(v model.ContactValue) bool { return v.Value == p.Name })
		if e.FirstName == "" && e.LastName == "" && named {
			e.FirstName = p.Name
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b model.Contact) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// mirror reads every source and hands the phone book its entries when
// they differ from what it got last. It writes nothing unless the phone
// book and every account were read at least once: a source missing
// from the read would take its people off the phone.
func (h *Hub) mirror(ctx context.Context) error {
	c := &h.contacts
	c.mu.Lock()
	pb, gen := c.phone, c.gen
	c.mu.Unlock()
	if pb == nil {
		return nil
	}
	sources := h.contactSources(nil)
	_ = fanOut(ctx, sources, func(ctx context.Context, a string) error {
		_, err := h.contactList(ctx, a) // fills the lists; stale ones stay when a read fails
		return err
	})
	var all []model.Contact
	c.mu.Lock()
	for _, a := range sources {
		e, ok := c.lists[a]
		if !ok {
			c.mu.Unlock()
			return nil // not read yet: the next change tries again
		}
		all = append(all, e.list...)
	}
	c.mu.Unlock()
	entries := MirrorEntries(Join(all, h.sourceOrder()))
	raw, _ := json.Marshal(entries)
	sum := sha256.Sum256(raw)
	hash := fmt.Sprintf("%x", sum)
	c.mirrorMu.Lock()
	defer c.mirrorMu.Unlock()
	if hash == c.mirrored {
		return nil
	}
	c.mu.Lock()
	current := c.gen == gen
	c.mu.Unlock()
	if !current || h.ctx.Err() != nil {
		return nil // another phone book, or the hub closed
	}
	if err := pb.Mirror(ctx, entries); err != nil {
		return err
	}
	c.mirrored = hash
	h.logf(eventlog.Info, "contacts", model.PhoneBook, "phone book: %d people from the accounts", len(entries))
	return nil
}

// stopContacts stops a pending mirror (Close).
func (h *Hub) stopContacts() {
	h.contacts.mu.Lock()
	defer h.contacts.mu.Unlock()
	if h.contacts.timer != nil {
		h.contacts.timer.Stop()
	}
}
