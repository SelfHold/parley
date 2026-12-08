package slack

import (
	"context"
	"net/url"
	"time"
)

// nameOf names an id a message's markup mentions: a person (U…, W…), a
// channel (C…, G…) or a user group (S…). Unknown ones are asked for once
// and remembered; the id itself when Slack gives no name.
func (s *session) nameOf(id string) string {
	if id == "" {
		return ""
	}
	switch id[0] {
	case 'C', 'G':
		return s.channelName(id)
	case 'S':
		return s.groupName(id)
	}
	return s.userOf(context.Background(), id).Name
}

// channelName is the name of a channel: from the chat list, else
// conversations.info (also for channels the account is not in).
func (s *session) channelName(id string) string {
	s.mu.Lock()
	if c, ok := s.chats[id]; ok && c.Name != "" {
		s.mu.Unlock()
		return c.Name
	}
	n, asked := s.names[id]
	s.mu.Unlock()
	if !asked {
		var r struct {
			Channel wChannel `json:"channel"`
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := s.call(ctx, "conversations.info", url.Values{"channel": {id}}, &r); err == nil {
			n = r.Channel.Name
		}
		s.remember(id, n)
	}
	if n == "" {
		return id
	}
	return n
}

// groupName is the handle of a user group (usergroups.list, asked once:
// it needs a scope a token may lack).
func (s *session) groupName(id string) string {
	s.mu.Lock()
	n, asked := s.names[id]
	listed := s.groupsListed
	s.groupsListed = true
	s.mu.Unlock()
	if !asked && !listed {
		var r struct {
			Usergroups []struct {
				ID     string `json:"id"`
				Handle string `json:"handle"`
				Name   string `json:"name"`
			} `json:"usergroups"`
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := s.call(ctx, "usergroups.list", url.Values{}, &r); err == nil {
			for _, g := range r.Usergroups {
				h := g.Handle
				if h == "" {
					h = g.Name
				}
				s.remember(g.ID, h)
				if g.ID == id {
					n = h
				}
			}
		}
	}
	if n == "" {
		return id
	}
	return n
}

// remember keeps the name of a channel or user group for this run; ""
// when Slack gave none.
func (s *session) remember(id, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.names == nil {
		s.names = map[string]string{}
	}
	s.names[id] = name
}
