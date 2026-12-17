package model

import (
	"strings"
	"unicode"
)

// PhoneBook is the account id of the device's phone book (Android): a
// contact source that is not an account of the vault. Vault account ids
// are hex, so it never names one.
const PhoneBook = "phone"

// ContactValue is one phone number or e-mail address of a contact.
type ContactValue struct {
	Value string `json:"value"`
	// Label as the source names it ("mobile", "work", ...); empty: none.
	Label string `json:"label,omitempty"`
}

// Contact is one entry of one source's address book: a Google contact, a
// Telegram contact, a phone book contact.
type Contact struct {
	AccountID string `json:"account_id"`
	// ID names the contact in its source; empty for a new one.
	ID        string         `json:"id"`
	FirstName string         `json:"first_name,omitempty"`
	LastName  string         `json:"last_name,omitempty"`
	Phones    []ContactValue `json:"phones,omitempty"`
	Emails    []ContactValue `json:"emails,omitempty"`
	Org       string         `json:"org,omitempty"`
	// Avatar is a media ref of the source (see Media); empty: none.
	Avatar string `json:"avatar,omitempty"`
	// UserID is the person in a messenger (DirectChat opens the chat with
	// them); Username their public name there. Empty in address books.
	UserID   string `json:"user_id,omitempty"`
	Username string `json:"username,omitempty"`
}

// Name is the contact's full name, else what else names it.
func (c Contact) Name() string {
	if n := strings.TrimSpace(c.FirstName + " " + c.LastName); n != "" {
		return n
	}
	switch {
	case c.Org != "":
		return c.Org
	case c.Username != "":
		return c.Username
	case len(c.Emails) > 0:
		return c.Emails[0].Value
	case len(c.Phones) > 0:
		return c.Phones[0].Value
	}
	return ""
}

// Person is one human over all sources: the contacts that share a phone
// number or an e-mail address, joined.
type Person struct {
	// ID is the key of one of its contacts ("account/contact"), the
	// same for the same set of contacts on every read.
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Phones []ContactValue `json:"phones,omitempty"`
	Emails []ContactValue `json:"emails,omitempty"`
	Org    string         `json:"org,omitempty"`
	// Avatar is a media ref of the account AvatarAccount (Media).
	Avatar        string `json:"avatar,omitempty"`
	AvatarAccount string `json:"avatar_account,omitempty"`
	// Contacts are the entries it is made of, phone book first.
	Contacts []Contact `json:"contacts"`
}

// PhoneKey is what two phone numbers that are the same number share: its
// last ten digits (a country code and a trunk prefix such as 8 drop
// off), or all of them for shorter numbers. "" for no number.
func PhoneKey(phone string) string {
	var b strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if len(d) < 5 {
		return "" // a short code joins nobody
	}
	if len(d) > 10 {
		d = d[len(d)-10:]
	}
	return d
}

// EmailKey is what two spellings of one address share.
func EmailKey(email string) string {
	e := strings.ToLower(strings.TrimFunc(email, unicode.IsSpace))
	if !strings.Contains(e, "@") {
		return ""
	}
	return e
}

// ContactRules say what an address book keeps of a contact, so that the
// app can tell before saving what reaches it.
type ContactRules struct {
	NeedsPhone bool `json:"needs_phone,omitempty"` // no contact without a phone number (Telegram)
	OnePhone   bool `json:"one_phone,omitempty"`   // only the first phone number is kept
	NoEmails   bool `json:"no_emails,omitempty"`   // e-mail addresses are dropped
	NoOrg      bool `json:"no_org,omitempty"`      // the organization is dropped
}
