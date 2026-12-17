package telegram

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/gotd/td/tg"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// The Telegram address book is the account's contacts: people with a
// name the user gave them and, when they show it, a phone number. A
// contact's id is the user's chat key ("u<id>").

var (
	_ provider.Contacts      = (*session)(nil)
	_ provider.ContactEditor = (*session)(nil)
)

func contactOf(u *tg.User) model.Contact {
	key := "u" + strconv.FormatInt(u.ID, 10)
	c := model.Contact{
		ID: key, FirstName: u.FirstName, LastName: u.LastName,
		UserID: key, Username: u.Username, Avatar: userOf(u).Avatar,
	}
	if u.Phone != "" {
		c.Phones = []model.ContactValue{{Value: "+" + strings.TrimPrefix(u.Phone, "+")}}
	}
	return c
}

func (s *session) Contacts(ctx context.Context) ([]model.Contact, error) {
	api, _, err := s.live()
	if err != nil {
		return nil, err
	}
	res, err := api.ContactsGetContacts(ctx, 0)
	if err != nil {
		return nil, authErr(err)
	}
	cs, ok := res.(*tg.ContactsContacts)
	if !ok {
		return nil, errors.New("telegram: the server sent no contacts")
	}
	s.learn(cs.Users, nil)
	out := make([]model.Contact, 0, len(cs.Users))
	for _, uc := range cs.Users {
		if u, ok := uc.(*tg.User); ok && !u.Self && !u.Deleted {
			out = append(out, contactOf(u))
		}
	}
	return out, nil
}

// ContactRules: Telegram keeps a first and a last name and one phone
// number, and finds new contacts by the number.
func (s *session) ContactRules() model.ContactRules {
	return model.ContactRules{NeedsPhone: true, OnePhone: true, NoEmails: true, NoOrg: true}
}

// tgPhone is a number as Telegram takes it: digits after a "+".
func tgPhone(v string) string {
	var b strings.Builder
	for _, r := range v {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "+" + b.String()
}

// tgNames are the names Telegram stores; a first name is required.
func tgNames(c model.Contact) (string, string, error) {
	first, last := c.FirstName, c.LastName
	if first == "" {
		first, last = last, ""
	}
	if first == "" {
		first = c.Org
	}
	if first == "" {
		return "", "", errors.New("telegram: a contact needs a name")
	}
	return first, last, nil
}

func (s *session) inputUser(key string) (*tg.InputUser, error) {
	kind, id, ok := parseKey(key)
	if !ok || kind != 'u' {
		return nil, fmt.Errorf("telegram: bad contact id %q", key)
	}
	h, ok := s.peers.get(key)
	if !ok {
		return nil, fmt.Errorf("telegram: unknown user %s (reload the contacts)", key)
	}
	return &tg.InputUser{UserID: id, AccessHash: h}, nil
}

// usersIn learns the users an answer brought and returns them by key.
func (s *session) usersIn(users []tg.UserClass) map[string]*tg.User {
	s.learn(users, nil)
	out := map[string]*tg.User{}
	for _, uc := range users {
		if u, ok := uc.(*tg.User); ok {
			out["u"+strconv.FormatInt(u.ID, 10)] = u
		}
	}
	return out
}

func (s *session) SaveContact(ctx context.Context, c model.Contact) (model.Contact, error) {
	api, gaps, err := s.live()
	if err != nil {
		return model.Contact{}, err
	}
	first, last, err := tgNames(c)
	if err != nil {
		return model.Contact{}, err
	}
	phone := ""
	if len(c.Phones) > 0 {
		phone = tgPhone(c.Phones[0].Value)
	}
	if c.ID == "" {
		// A new contact is found by the number.
		if phone == "" {
			return model.Contact{}, errors.New("telegram: a new contact needs a phone number")
		}
		var b [8]byte
		_, _ = rand.Read(b[:])
		clientID := int64(binary.LittleEndian.Uint64(b[:]) >> 1)
		res, err := api.ContactsImportContacts(ctx, []tg.InputPhoneContact{{ClientID: clientID, Phone: phone, FirstName: first, LastName: last}})
		if err != nil {
			return model.Contact{}, authErr(err)
		}
		users := s.usersIn(res.Users)
		for _, im := range res.Imported {
			if u := users["u"+strconv.FormatInt(im.UserID, 10)]; u != nil {
				return contactOf(u), nil
			}
		}
		return model.Contact{}, fmt.Errorf("telegram: nobody uses Telegram with the number %s", phone)
	}
	in, err := s.inputUser(c.ID)
	if err != nil {
		return model.Contact{}, err
	}
	res, err := api.ContactsAddContact(ctx, &tg.ContactsAddContactRequest{ID: in, FirstName: first, LastName: last, Phone: phone})
	if err != nil {
		return model.Contact{}, authErr(err)
	}
	if err := gaps.Handle(ctx, res); err != nil {
		s.env.Logf("warn", "updates after a contact change: %v", err)
	}
	if u, ok := res.(interface{ GetUsers() []tg.UserClass }); ok {
		if tu := s.usersIn(u.GetUsers())[c.ID]; tu != nil {
			return contactOf(tu), nil
		}
	}
	c.FirstName, c.LastName, c.Emails, c.Org = first, last, nil, ""
	return c, nil
}

func (s *session) DeleteContact(ctx context.Context, id string) error {
	api, gaps, err := s.live()
	if err != nil {
		return err
	}
	in, err := s.inputUser(id)
	if err != nil {
		return err
	}
	res, err := api.ContactsDeleteContacts(ctx, []tg.InputUserClass{in})
	if err != nil {
		return authErr(err)
	}
	if err := gaps.Handle(ctx, res); err != nil {
		s.env.Logf("warn", "updates after a contact change: %v", err)
	}
	return nil
}
