package fake

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// book is an account's address book.
type book struct {
	seq      int
	contacts []model.Contact
}

// demoContacts are in every demo address book; the salt of the login
// picks which, so that two demo accounts share some people (by phone or
// address) and differ in others.
var demoContacts = []model.Contact{
	{FirstName: "Anna", LastName: "Petrova", Emails: []model.ContactValue{{Value: "anna@example.com", Label: "work"}}, Org: "Example Ltd"},
	{FirstName: "Anna", LastName: "P.", Phones: []model.ContactValue{{Value: "+7 916 123-45-67", Label: "mobile"}}, Emails: []model.ContactValue{{Value: "Anna@Example.com"}}},
	{FirstName: "Boris", LastName: "Ivanov", Phones: []model.ContactValue{{Value: "8 (903) 555-01-02", Label: "mobile"}}},
	{FirstName: "Boris", Phones: []model.ContactValue{{Value: "+79035550102"}}, Username: "boris_i"},
	{FirstName: "Clara", LastName: "Schmidt", Emails: []model.ContactValue{{Value: "clara@example.net"}}, Phones: []model.ContactValue{{Value: "+49 30 1234567", Label: "work"}}},
	{FirstName: "Daniel", LastName: "Kim", Emails: []model.ContactValue{{Value: "daniel@example.com"}}},
	{FirstName: "Eva", LastName: "Novak", Phones: []model.ContactValue{{Value: "+420 601 234 567"}}},
	{Org: "Travel Agency", Emails: []model.ContactValue{{Value: "booking@example.travel"}}, Phones: []model.ContactValue{{Value: "+1 555 0100", Label: "work"}}},
}

// book returns the address book of login, filling it on first use (s.mu
// held).
func (s *Server) book(login string) *book {
	u := s.user(login)
	if u.book != nil {
		return u.book
	}
	b := &book{}
	salt := 0
	for _, r := range login {
		salt += int(r)
	}
	for i, c := range demoContacts {
		if (i+salt)%3 == 0 {
			continue // each login misses some
		}
		b.seq++
		c.ID = "k" + strconv.Itoa(b.seq)
		c.Phones, c.Emails = slices.Clone(c.Phones), slices.Clone(c.Emails)
		if c.Username != "" {
			c.UserID = "u-" + c.Username
		}
		b.contacts = append(b.contacts, c)
	}
	u.book = b
	return b
}

var (
	_ provider.Contacts      = (*session)(nil)
	_ provider.ContactEditor = (*session)(nil)
)

func (c *session) Contacts(context.Context) ([]model.Contact, error) {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	return slices.Clone(c.s.book(c.login).contacts), nil
}

func (c *session) SaveContact(_ context.Context, in model.Contact) (model.Contact, error) {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	b := c.s.book(c.login)
	if in.ID == "" {
		b.seq++
		in.ID = "k" + strconv.Itoa(b.seq)
		b.contacts = append(b.contacts, in)
		return in, nil
	}
	i := slices.IndexFunc(b.contacts, func(x model.Contact) bool { return x.ID == in.ID })
	if i < 0 {
		return model.Contact{}, errors.New("fake: no such contact")
	}
	in.Avatar, in.UserID, in.Username = b.contacts[i].Avatar, b.contacts[i].UserID, b.contacts[i].Username
	b.contacts[i] = in
	return in, nil
}

func (c *session) DeleteContact(_ context.Context, id string) error {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	b := c.s.book(c.login)
	n := len(b.contacts)
	b.contacts = slices.DeleteFunc(b.contacts, func(x model.Contact) bool { return x.ID == id })
	if len(b.contacts) == n {
		return errors.New("fake: no such contact")
	}
	return nil
}

func (c *session) ContactRules() model.ContactRules { return model.ContactRules{} }

// PhoneBook is an in-memory phone book for tests and the Demo.
type PhoneBook struct {
	mu       sync.Mutex
	book     book
	mirrors  []model.Contact
	mirrored int
}

var _ provider.PhoneBook = (*PhoneBook)(nil)

// Add puts a contact into the phone book, as if made on the phone.
func (p *PhoneBook) Add(c model.Contact) model.Contact {
	c.ID = ""
	out, _ := p.SaveContact(context.Background(), c)
	return out
}

// Mirrored returns what Mirror got last and how often it was called.
func (p *PhoneBook) Mirrored() ([]model.Contact, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.mirrors), p.mirrored
}

func (p *PhoneBook) Contacts(context.Context) ([]model.Contact, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.book.contacts), nil
}

func (p *PhoneBook) SaveContact(_ context.Context, in model.Contact) (model.Contact, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if in.ID == "" {
		p.book.seq++
		in.ID = "pb" + strconv.Itoa(p.book.seq)
		p.book.contacts = append(p.book.contacts, in)
		return in, nil
	}
	i := slices.IndexFunc(p.book.contacts, func(x model.Contact) bool { return x.ID == in.ID })
	if i < 0 {
		return model.Contact{}, errors.New("fake: no such contact")
	}
	p.book.contacts[i] = in
	return in, nil
}

func (p *PhoneBook) DeleteContact(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.book.contacts = slices.DeleteFunc(p.book.contacts, func(x model.Contact) bool { return x.ID == id })
	return nil
}

func (p *PhoneBook) ContactRules() model.ContactRules { return model.ContactRules{} }

func (p *PhoneBook) Media(context.Context, string, int64) ([]byte, string, error) {
	return nil, "", errors.New("fake: no photos")
}

func (p *PhoneBook) Mirror(_ context.Context, people []model.Contact) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.mirrors = slices.Clone(people)
	p.mirrored++
	return nil
}
