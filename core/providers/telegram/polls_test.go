package telegram

import (
	"testing"

	"github.com/gotd/td/tg"

	"github.com/SelfHold/parley/core/model"
)

func testPoll() tg.Poll {
	return tg.Poll{ID: 77, Quiz: true, Question: tg.TextWithEntities{Text: "Largest?"}, Answers: []tg.PollAnswerClass{
		&tg.PollAnswer{Text: tg.TextWithEntities{Text: "Saturn"}, Option: []byte{0}},
		&tg.PollAnswer{Text: tg.TextWithEntities{Text: "Jupiter"}, Option: []byte{1}},
	}}
}

func TestPollMessage(t *testing.T) {
	res := tg.PollResults{}
	res.SetResults([]tg.PollAnswerVoters{{Option: []byte{0}, Voters: 2}, {Option: []byte{1}, Voters: 3, Chosen: true, Correct: true}})
	res.SetTotalVoters(5)
	res.SetSolution("Gas giant")
	m, ok := convertMessage(dir{}, &tg.Message{ID: 4, PeerID: &tg.PeerChannel{ChannelID: 9}, Date: 100, Media: &tg.MessageMediaPoll{Poll: testPoll(), Results: res}})
	if !ok || m.Text != "" || m.Poll == nil {
		t.Fatalf("message: %+v", m)
	}
	p := m.Poll
	if p.Question != "Largest?" || !p.Quiz || p.Voters != 5 || p.Solution != "Gas giant" || len(p.Options) != 2 || !p.Voted() {
		t.Fatalf("poll: %+v", p)
	}
	if o := p.Options[1]; o.Text != "Jupiter" || o.Votes != 3 || !o.Chosen || !o.Correct {
		t.Fatalf("option: %+v", o)
	}
	if b, err := optionBytes(p.Options[1].ID); err != nil || len(b) != 1 || b[0] != 1 {
		t.Fatalf("option id %q: %v %v", p.Options[1].ID, b, err)
	}
}

// An update that names only the poll finds its message through the
// messages seen before.
func TestPollUpdate(t *testing.T) {
	s := &session{msgChat: map[int]string{}, users: map[string]model.User{}, titles: map[string]string{}}
	if _, ok := s.convert(&tg.Message{ID: 4, PeerID: &tg.PeerUser{UserID: 7}, Date: 100, Media: &tg.MessageMediaPoll{Poll: testPoll()}}); !ok {
		t.Fatal("convert")
	}
	res := tg.PollResults{Min: true}
	res.SetResults([]tg.PollAnswerVoters{{Option: []byte{0}, Voters: 1}})
	res.SetTotalVoters(1)
	chat, msg, p, ok := s.pollUpdate(&tg.UpdateMessagePoll{PollID: 77, Results: res})
	if !ok || chat != "u7" || msg != 4 || p.Question != "" || !p.Min || p.Voters != 1 || p.Options[0].Votes != 1 {
		t.Fatalf("update: %s %d %+v %v", chat, msg, p, ok)
	}
	if _, _, _, ok := s.pollUpdate(&tg.UpdateMessagePoll{PollID: 78}); ok {
		t.Fatal("an unknown poll was placed")
	}
}
