package mobilebind

import (
	"context"
	"encoding/json"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// PhoneBook is Android's address book (ContactsContract), implemented in
// Kotlin. Contacts travel as JSON of model.Contact ({"id",
// "first_name", "last_name", "phones": [{"value","label"}], "emails",
// "org", "avatar"}). Calls come from Go's goroutines, never the main
// thread, and may block.
type PhoneBook interface {
	// List returns every contact of the phone book, Parley's own entries
	// (Mirror) left out, as a JSON array.
	List() (string, error)
	// Save creates (empty id) or changes a contact and returns it as stored.
	Save(contact string) (string, error)
	Delete(id string) error
	// Photo returns the picture of an avatar ref List gave.
	Photo(ref string) ([]byte, error)
	// Mirror makes Parley's own entries exactly people (a JSON array; a
	// person's "id" names its entry from one call to the next).
	Mirror(people string) error
}

var phoneBook PhoneBook

// SetPhoneBook attaches the phone book once the user allowed contacts
// (nil detaches it). It may come before or after Start.
func SetPhoneBook(p PhoneBook) {
	mu.Lock()
	defer mu.Unlock()
	phoneBook = p
	if core != nil {
		core.Service.SetPhoneBook(phoneBookOf(p))
	}
}

func phoneBookOf(p PhoneBook) provider.PhoneBook {
	if p == nil {
		return nil
	}
	return androidBook{p}
}

// androidBook adapts PhoneBook to the core's provider.PhoneBook.
type androidBook struct{ p PhoneBook }

func (b androidBook) Contacts(context.Context) ([]model.Contact, error) {
	raw, err := b.p.List()
	if err != nil {
		return nil, err
	}
	var out []model.Contact
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (b androidBook) SaveContact(_ context.Context, c model.Contact) (model.Contact, error) {
	in, _ := json.Marshal(c)
	raw, err := b.p.Save(string(in))
	if err != nil {
		return model.Contact{}, err
	}
	var out model.Contact
	err = json.Unmarshal([]byte(raw), &out)
	return out, err
}

func (b androidBook) DeleteContact(_ context.Context, id string) error { return b.p.Delete(id) }

func (b androidBook) ContactRules() model.ContactRules { return model.ContactRules{} }

func (b androidBook) Media(_ context.Context, ref string, limit int64) ([]byte, string, error) {
	data, err := b.p.Photo(ref)
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > limit {
		return nil, "", provider.ErrTooLarge
	}
	return data, "", nil
}

func (b androidBook) Mirror(_ context.Context, people []model.Contact) error {
	raw, _ := json.Marshal(people)
	return b.p.Mirror(string(raw))
}
