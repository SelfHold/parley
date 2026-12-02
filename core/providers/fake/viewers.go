package fake

import (
	"context"
	"fmt"
	"time"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

var _ provider.Viewers = (*session)(nil)

// demoColleagues are the people of a demo group beside its owner.
const demoColleagues = 3

// Viewers tells, as Telegram does: who read the account's message in a
// direct chat or group (once the other side has read it), the views of a
// channel post, and who chose each reaction outside channels. Times are
// made up from the message's.
func (c *session) Viewers(_ context.Context, chatID, msgID string) (model.Viewers, error) {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	ch := c.s.user(c.login).chats[chatID]
	if ch == nil {
		return model.Viewers{}, fmt.Errorf("fake: no chat %s", chatID)
	}
	m, ok := ch.message(msgID)
	if !ok {
		return model.Viewers{}, fmt.Errorf("fake: no message %s", msgID)
	}
	if ch.Kind == model.ChatChannel {
		return model.Viewers{Views: 40 + int(m.Seq%60)}, nil
	}
	// The people here: the contact of a direct chat; a group's owner and
	// colleagues.
	people := []model.User{{ID: "p" + chatID, Name: ch.Title, Avatar: ch.Avatar}}
	if ch.Kind == model.ChatGroup {
		for k := range demoColleagues {
			people = append(people, model.User{ID: fmt.Sprintf("q%d", k), Name: fmt.Sprintf("Colleague %d", k+1)})
		}
	}
	var out model.Viewers
	at := map[string]int{}
	viewer := func(u model.User) *model.Viewer {
		if i, ok := at[u.ID]; ok {
			return &out.List[i]
		}
		at[u.ID] = len(out.List)
		out.List = append(out.List, model.Viewer{User: u})
		return &out.List[len(out.List)-1]
	}
	later := func(n int) time.Time {
		t := m.Time.Add(time.Duration(n+1) * 37 * time.Second)
		if now := time.Now(); t.After(now) {
			return now
		}
		return t
	}
	if m.Outgoing {
		out.Reads = true
		if m.Seq <= ch.PeerRead {
			for k, u := range people {
				viewer(u).Read = later(k)
			}
		}
	}
	next := 0
	for _, r := range m.Reactions {
		n := r.Count
		if r.Mine {
			v := viewer(model.User{ID: "me", Name: c.login})
			v.Reactions, v.Reacted = append(v.Reactions, r.Emoji), later(len(people))
			n--
		}
		for ; n > 0; n-- {
			u := model.User{ID: fmt.Sprintf("r%d", next), Name: fmt.Sprintf("Reader %d", next+1)}
			if next < len(people) {
				u = people[next]
			}
			v := viewer(u)
			v.Reactions, v.Reacted = append(v.Reactions, r.Emoji), later(next)
			next++
		}
	}
	return out, nil
}

// message finds a message of the chat's history or of one of its threads.
func (ch *chat) message(id string) (model.Message, bool) {
	for _, m := range ch.msgs {
		if m.ID == id {
			return m, true
		}
	}
	for _, t := range ch.threads {
		for _, m := range t {
			if m.ID == id {
				return m, true
			}
		}
	}
	return model.Message{}, false
}

// TellsReads: as Telegram.
func (c *session) TellsReads() bool { return true }
