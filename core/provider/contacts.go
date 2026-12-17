package provider

import (
	"context"

	"github.com/SelfHold/parley/core/model"
)

// Contacts is implemented by sessions with an address book (CapContacts):
// Google contacts, Telegram contacts. Live changes come as
// model.EvContactsChanged.
type Contacts interface {
	// Contacts returns the whole address book.
	Contacts(ctx context.Context) ([]model.Contact, error)
}

// ContactEditor is implemented by address books that can be changed
// (CapEditContacts).
type ContactEditor interface {
	// SaveContact creates (empty ID) or changes a contact and returns it
	// as stored. Fields a source does not keep (Telegram: e-mails) are
	// dropped; one it needs and does not get is an error.
	SaveContact(ctx context.Context, c model.Contact) (model.Contact, error)
	DeleteContact(ctx context.Context, id string) error
	// ContactRules says what SaveContact keeps.
	ContactRules() model.ContactRules
}

// PhoneBook is the device's own address book (Android), outside the
// vault: account model.PhoneBook. Parley reads and edits it, and keeps
// the people only other sources know in it (Mirror).
type PhoneBook interface {
	Contacts
	ContactEditor
	Media
	// Mirror makes the phone book's Parley entries exactly people: adds
	// the new ones, changes the changed, removes those not listed. A
	// mirror entry's ID is the person's id; Contacts never returns them.
	Mirror(ctx context.Context, people []model.Contact) error
}
