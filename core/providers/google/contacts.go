package google

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// Google contacts through the People API. A contact's id is its
// resource name ("people/c123").

const personFields = "names,emailAddresses,phoneNumbers,organizations,photos"

var (
	_ provider.Contacts      = (*session)(nil)
	_ provider.ContactEditor = (*session)(nil)
)

type gValue struct {
	Value         string `json:"value"`
	Type          string `json:"type,omitempty"`
	FormattedType string `json:"formattedType,omitempty"`
}

type gContact struct {
	ResourceName string `json:"resourceName,omitempty"`
	Etag         string `json:"etag,omitempty"`
	Names        []struct {
		GivenName  string `json:"givenName,omitempty"`
		FamilyName string `json:"familyName,omitempty"`
	} `json:"names,omitempty"`
	EmailAddresses []gValue         `json:"emailAddresses,omitempty"`
	PhoneNumbers   []gValue         `json:"phoneNumbers,omitempty"`
	Organizations  []map[string]any `json:"organizations,omitempty"`
	Photos         []struct {
		URL     string `json:"url"`
		Default bool   `json:"default,omitempty"`
	} `json:"photos,omitempty"`
}

func values(vs []gValue) []model.ContactValue {
	var out []model.ContactValue
	for _, v := range vs {
		if strings.TrimSpace(v.Value) == "" {
			continue
		}
		label := v.FormattedType
		if label == "" {
			label = v.Type
		}
		out = append(out, model.ContactValue{Value: v.Value, Label: label})
	}
	return out
}

func (g gContact) model() model.Contact {
	c := model.Contact{ID: g.ResourceName, Phones: values(g.PhoneNumbers), Emails: values(g.EmailAddresses)}
	if len(g.Names) > 0 {
		c.FirstName, c.LastName = g.Names[0].GivenName, g.Names[0].FamilyName
	}
	if len(g.Organizations) > 0 {
		c.Org, _ = g.Organizations[0]["name"].(string)
	}
	for _, p := range g.Photos {
		if !p.Default && strings.HasPrefix(p.URL, "https://") {
			c.Avatar = "photo:" + p.URL
			break
		}
	}
	return c
}

// contactsErr explains a refusal for want of the contacts scope, which
// accounts added before Parley read contacts have not granted.
func contactsErr(err error) error {
	if isStatus(err, http.StatusForbidden) {
		return fmt.Errorf("google: Parley may not read these contacts yet; sign in to the account again to allow it (%w)", err)
	}
	return err
}

func (s *session) Contacts(ctx context.Context) ([]model.Contact, error) {
	var out []model.Contact
	page := ""
	for {
		q := url.Values{"personFields": {personFields}, "pageSize": {"1000"}}
		if page != "" {
			q.Set("pageToken", page)
		}
		var r struct {
			Connections   []gContact `json:"connections"`
			NextPageToken string     `json:"nextPageToken"`
		}
		if err := s.c.do(ctx, http.MethodGet, s.p.People+"v1/people/me/connections?"+q.Encode(), nil, &r); err != nil {
			return nil, contactsErr(err)
		}
		for _, g := range r.Connections {
			out = append(out, g.model())
		}
		if r.NextPageToken == "" {
			return out, nil
		}
		page = r.NextPageToken
	}
}

func (s *session) ContactRules() model.ContactRules { return model.ContactRules{} }

func gValues(vs []model.ContactValue) []gValue {
	out := []gValue{}
	for _, v := range vs {
		out = append(out, gValue{Value: v.Value, Type: strings.ToLower(v.Label)})
	}
	return out
}

func resource(id string) (string, error) {
	if !strings.HasPrefix(id, "people/") || strings.ContainsAny(id, "?#") || strings.Contains(id, "..") {
		return "", fmt.Errorf("google: bad contact id %q", id)
	}
	return id, nil
}

func (s *session) SaveContact(ctx context.Context, c model.Contact) (model.Contact, error) {
	body := map[string]any{
		"names":          []map[string]string{{"givenName": c.FirstName, "familyName": c.LastName}},
		"emailAddresses": gValues(c.Emails),
		"phoneNumbers":   gValues(c.Phones),
	}
	var out gContact
	if c.ID == "" {
		if c.Org != "" {
			body["organizations"] = []map[string]any{{"name": c.Org}}
		}
		q := url.Values{"personFields": {personFields}}
		if err := s.c.do(ctx, http.MethodPost, s.p.People+"v1/people:createContact?"+q.Encode(), body, &out); err != nil {
			return model.Contact{}, contactsErr(err)
		}
		return out.model(), nil
	}
	rn, err := resource(c.ID)
	if err != nil {
		return model.Contact{}, err
	}
	// The etag says which version is changed; the organizations keep what
	// Parley does not show (title, department) of the first.
	var cur gContact
	if err := s.c.do(ctx, http.MethodGet, s.p.People+"v1/"+rn+"?"+url.Values{"personFields": {"organizations,metadata"}}.Encode(), nil, &cur); err != nil {
		return model.Contact{}, contactsErr(err)
	}
	orgs := cur.Organizations
	switch {
	case c.Org == "" && len(orgs) > 0:
		orgs = orgs[1:]
	case c.Org != "" && len(orgs) > 0:
		orgs[0]["name"] = c.Org
	case c.Org != "":
		orgs = []map[string]any{{"name": c.Org}}
	}
	if orgs == nil {
		orgs = []map[string]any{}
	}
	body["organizations"], body["etag"] = orgs, cur.Etag
	q := url.Values{"updatePersonFields": {"names,emailAddresses,phoneNumbers,organizations"}, "personFields": {personFields}}
	if err := s.c.do(ctx, http.MethodPatch, s.p.People+"v1/"+rn+":updateContact?"+q.Encode(), body, &out); err != nil {
		if isStatus(err, http.StatusBadRequest) && strings.Contains(err.Error(), "etag") {
			return model.Contact{}, errors.New("google: the contact changed meanwhile; try again")
		}
		return model.Contact{}, contactsErr(err)
	}
	return out.model(), nil
}

func (s *session) DeleteContact(ctx context.Context, id string) error {
	rn, err := resource(id)
	if err != nil {
		return err
	}
	return contactsErr(s.c.do(ctx, http.MethodDelete, s.p.People+"v1/"+rn+":deleteContact", nil, nil))
}
