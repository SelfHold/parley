package vkteams

import (
	"context"
	"regexp"
	"time"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/richtext"
)

// Members returns people of a chat to mention: a group's members (as
// getChatInfo lists them), or the person of a direct chat.
func (s *session) Members(ctx context.Context, chatID, query string, limit int) ([]model.User, error) {
	var all []model.User
	if isGroup(chatID) {
		aimsid, err := s.live()
		if err != nil {
			return nil, err
		}
		c, err := s.srv.chatProfile(ctx, aimsid, chatID)
		if err != nil {
			return nil, err
		}
		s.learn(c.Members)
		for _, m := range c.Members {
			if id := m.id(); id != "" {
				on, _ := m.online()
				all = append(all, model.User{ID: id, Name: s.personName(id), Avatar: avatarRef(id), Online: on, LastSeen: m.lastSeen()})
			}
		}
	} else {
		if query == "" { // a fresh presence: an open chat shows it
			aimsid, err := s.live()
			if err != nil {
				return nil, err
			}
			p, err := s.srv.getUserInfo(ctx, aimsid, chatID)
			if err != nil {
				return nil, err
			}
			s.mu.Lock()
			sink := s.sink
			s.mu.Unlock()
			if on, ok := p.online(); ok && sink != nil {
				sink.Emit(presenceEvent(chatID, on, p.lastSeen()))
			}
		}
		all = append(all, model.User{ID: chatID, Name: s.personName(chatID), Avatar: avatarRef(chatID)})
	}
	self := s.selfUser().ID
	var out []model.User
	for _, u := range all {
		if u.ID != self && model.MatchUser(u, query) {
			out = append(out, u)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}

// outText is the text to send: a quote as "> " lines, a mention as
// "@[aimId]" (UNVERIFIED wire, see mentions in wire.go).
func outText(o model.Outgoing) string {
	head := ""
	if o.Quote != "" {
		q := o
		q.Text = ""
		head = q.QuotedText()
	}
	return head + model.MentionedText(o.Text, o.Mentions, func(m model.Mention, _ string) string { return "@[" + m.User.ID + "]" }, nil)
}

// mentionRe is a mention in a message's text: "@[aimId]" for a person,
// "@[id@chat.agent]" for a group.
var mentionRe = regexp.MustCompile(`@\[([^\[\]\s]+)\]`)

// mentionWait bounds asking the server for the name of one mentioned id.
const mentionWait = 3 * time.Second

// mentionNames shows the mentions of a text by name: "@[aimId]" becomes
// "@Name", and the spans of text move along.
func (s *session) mentionNames(text string, spans []model.TextSpan) (string, []model.TextSpan) {
	found := mentionRe.FindAllStringSubmatchIndex(text, -1)
	if len(found) == 0 {
		return text, spans
	}
	edits := make([]richtext.Edit, 0, len(found))
	for _, m := range found {
		edits = append(edits, richtext.Edit{Start: m[0], End: m[1], Text: "@" + s.mentionName(text[m[2]:m[3]])})
	}
	return richtext.Replace(text, spans, edits)
}

// mentionName is the name of a person or group, asked for once per run
// when unknown; the id itself when there is none.
func (s *session) mentionName(id string) string {
	if n := s.knownName(id); n != "" {
		return n
	}
	s.mu.Lock()
	ask := !s.unnamed[id] && s.online && s.aimsid != ""
	aimsid, ctx := s.aimsid, s.runCtx
	if ask {
		s.unnamed[id] = true // asked: not again in this run
	}
	s.mu.Unlock()
	if !ask {
		return id
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, mentionWait)
	defer cancel()
	var name string
	if isGroup(id) {
		name, _ = s.srv.chatName(ctx, aimsid, id)
	} else if p, err := s.srv.getUserInfo(ctx, aimsid, id); err == nil {
		name = p.name()
	}
	if name == "" || name == id {
		return id
	}
	s.mu.Lock()
	s.people[id] = name
	delete(s.unnamed, id)
	s.mu.Unlock()
	return name
}

// knownName is the name of a person or the title of a chat already known.
func (s *session) knownName(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := s.people[id]; n != "" {
		return n
	}
	if d := s.dialogs[id]; d != nil {
		return d.Title
	}
	return ""
}
