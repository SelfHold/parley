package rpc

import (
	"context"

	"github.com/SelfHold/parley/core/hub"
	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
	"github.com/SelfHold/parley/core/rpc/pb"
)

func init() {
	eventKindToPB[hub.EvContacts] = pb.Event_KIND_CONTACTS
}

// SetPhoneBook attaches the device's phone book (nil: detaches it). It
// stays attached across locks and unlocks.
func (s *Service) SetPhoneBook(pb provider.PhoneBook) {
	s.mu.Lock()
	s.phone = pb
	h := s.h
	s.mu.Unlock()
	if h != nil {
		h.SetPhoneBook(pb)
	}
}

func valuesToPB(vs []model.ContactValue) []*pb.ContactValue {
	out := make([]*pb.ContactValue, len(vs))
	for i, v := range vs {
		out[i] = &pb.ContactValue{Value: v.Value, Label: v.Label}
	}
	return out
}

func valuesOf(vs []*pb.ContactValue) []model.ContactValue {
	out := make([]model.ContactValue, 0, len(vs))
	for _, v := range vs {
		out = append(out, model.ContactValue{Value: v.GetValue(), Label: v.GetLabel()})
	}
	return out
}

func contactToPB(c model.Contact) *pb.Contact {
	return &pb.Contact{
		AccountId: c.AccountID, Id: c.ID, FirstName: c.FirstName, LastName: c.LastName,
		Phones: valuesToPB(c.Phones), Emails: valuesToPB(c.Emails), Org: c.Org,
		Avatar: c.Avatar, UserId: c.UserID, Username: c.Username,
	}
}

func contactOf(c *pb.Contact) model.Contact {
	return model.Contact{
		AccountID: c.GetAccountId(), ID: c.GetId(), FirstName: c.GetFirstName(), LastName: c.GetLastName(),
		Phones: valuesOf(c.GetPhones()), Emails: valuesOf(c.GetEmails()), Org: c.GetOrg(),
		UserID: c.GetUserId(), Username: c.GetUsername(),
	}
}

func (s *Service) Contacts(ctx context.Context, r *pb.AccountsRequest) (*pb.ContactsReply, error) {
	h, err := s.hub()
	if err != nil {
		return nil, err
	}
	people, errs := h.People(ctx, r.AccountIds)
	out := &pb.ContactsReply{Failed: failedToPB(errs)}
	for _, p := range people {
		pp := &pb.Person{
			Id: p.ID, Name: p.Name, Phones: valuesToPB(p.Phones), Emails: valuesToPB(p.Emails), Org: p.Org,
			Avatar: p.Avatar, AvatarAccount: p.AvatarAccount,
		}
		for _, c := range p.Contacts {
			pp.Contacts = append(pp.Contacts, contactToPB(c))
		}
		out.People = append(out.People, pp)
	}
	for _, src := range h.ContactSources() {
		out.Sources = append(out.Sources, &pb.ContactSource{
			AccountId: src.Account, Editable: src.Editable,
			Rules: &pb.ContactRules{NeedsPhone: src.Rules.NeedsPhone, OnePhone: src.Rules.OnePhone, NoEmails: src.Rules.NoEmails, NoOrg: src.Rules.NoOrg},
		})
	}
	return out, nil
}

func (s *Service) SaveContact(ctx context.Context, r *pb.Contact) (*pb.Contact, error) {
	h, err := s.hub()
	if err != nil {
		return nil, err
	}
	c, err := h.SaveContact(ctx, contactOf(r))
	if err != nil {
		return nil, toStatus(err)
	}
	return contactToPB(c), nil
}

func (s *Service) CreateContact(ctx context.Context, r *pb.CreateContactRequest) (*pb.CreateContactReply, error) {
	h, err := s.hub()
	if err != nil {
		return nil, err
	}
	saved, errs, err := h.CreateContact(ctx, contactOf(r.GetContact()), r.AccountIds)
	if err != nil {
		return nil, toStatus(err)
	}
	out := &pb.CreateContactReply{Failed: failedToPB(errs)}
	for _, c := range saved {
		out.Saved = append(out.Saved, contactToPB(c))
	}
	return out, nil
}

func (s *Service) DeleteContact(ctx context.Context, r *pb.DeleteContactRequest) (*pb.Empty, error) {
	h, err := s.hub()
	if err != nil {
		return nil, err
	}
	if err := h.DeleteContact(ctx, r.AccountId, r.Id); err != nil {
		return nil, toStatus(err)
	}
	return &pb.Empty{}, nil
}
