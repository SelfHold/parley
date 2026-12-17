package rpc

import (
	"testing"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/providers/fake"
	"github.com/SelfHold/parley/core/rpc/pb"
)

func TestContacts(t *testing.T) {
	var svc *Service
	c, _, ctx := serveWith(t, func(s *Service) { svc = s })
	// Attached while locked: it comes with the unlock.
	book := &fake.PhoneBook{}
	book.Add(model.Contact{FirstName: "Zed", Phones: []model.ContactValue{{Value: "+1 555 0101"}}})
	svc.SetPhoneBook(book)
	if _, err := c.CreateVault(ctx, &pb.PasswordRequest{Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	r, err := c.Contacts(ctx, &pb.AccountsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.People) != 1 || r.People[0].Name != "Zed" || r.People[0].Contacts[0].AccountId != model.PhoneBook {
		t.Fatalf("people %v", r.People)
	}
	if len(r.Sources) != 1 || r.Sources[0].AccountId != model.PhoneBook || !r.Sources[0].Editable {
		t.Fatalf("sources %v", r.Sources)
	}
	out, err := c.CreateContact(ctx, &pb.CreateContactRequest{
		Contact:    &pb.Contact{FirstName: "Amy", Emails: []*pb.ContactValue{{Value: "amy@example.com", Label: "work"}}},
		AccountIds: []string{model.PhoneBook, "gone"},
	})
	if err != nil || len(out.Saved) != 1 || out.Saved[0].Emails[0].Label != "work" || len(out.Failed) != 1 || out.Failed[0].AccountId != "gone" {
		t.Fatalf("create %v %v", out, err)
	}
	saved := out.Saved[0]
	saved.LastName = "Pond"
	if got, err := c.SaveContact(ctx, saved); err != nil || got.LastName != "Pond" {
		t.Fatalf("save %v %v", got, err)
	}
	if _, err := c.DeleteContact(ctx, &pb.DeleteContactRequest{AccountId: model.PhoneBook, Id: saved.Id}); err != nil {
		t.Fatal(err)
	}
	// It stays attached after a lock.
	if _, err := c.LockVault(ctx, &pb.Empty{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Unlock(ctx, &pb.PasswordRequest{Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	if r, err := c.Contacts(ctx, &pb.AccountsRequest{}); err != nil || len(r.People) != 1 {
		t.Fatalf("after unlock %v %v", r, err)
	}
	svc.SetPhoneBook(nil)
	if r, _ := c.Contacts(ctx, &pb.AccountsRequest{}); len(r.People) != 0 || len(r.Sources) != 0 {
		t.Fatalf("detached %v", r)
	}
}
