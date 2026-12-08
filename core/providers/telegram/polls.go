package telegram

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"

	"github.com/gotd/td/tg"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// A poll option's id is its option bytes, base64 (URL alphabet, no padding).

func optionID(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func optionBytes(id string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(id) }

// pollOf maps a poll with its results.
func pollOf(p tg.Poll, r tg.PollResults) *model.Poll {
	out := &model.Poll{
		Question: p.Question.Text, Multiple: p.MultipleChoice, Quiz: p.Quiz,
		Public: p.PublicVoters, Closed: p.Closed,
	}
	for _, a := range p.Answers {
		if a, ok := a.(*tg.PollAnswer); ok {
			out.Options = append(out.Options, model.PollOption{ID: optionID(a.Option), Text: a.Text.Text})
		}
	}
	res := resultsOf(r)
	out.Voters, out.Solution, out.Min = res.Voters, res.Solution, res.Min
	byID := map[string]model.PollOption{}
	for _, o := range res.Options {
		byID[o.ID] = o
	}
	for i, o := range out.Options {
		if v, ok := byID[o.ID]; ok {
			out.Options[i].Votes, out.Options[i].Chosen, out.Options[i].Correct = v.Votes, v.Chosen, v.Correct
		}
	}
	return out
}

// resultsOf maps results alone (an empty Question: see model.Poll.Merge).
func resultsOf(r tg.PollResults) model.Poll {
	out := model.Poll{Min: r.Min}
	out.Voters, _ = r.GetTotalVoters()
	out.Solution, _ = r.GetSolution()
	list, _ := r.GetResults()
	for _, v := range list {
		out.Options = append(out.Options, model.PollOption{
			ID: optionID(v.Option), Votes: v.Voters, Chosen: v.Chosen && !r.Min, Correct: v.Correct,
		})
	}
	return out
}

// pollRef is the message that carries a poll, for updates that name
// only the poll.
type pollRef struct {
	chat string
	msg  int
}

// maxPolls bounds the poll id → message map.
const maxPolls = 5000

// notePoll remembers which message carries a poll.
func (s *session) notePoll(mc tg.MessageClass) {
	m, ok := mc.(*tg.Message)
	if !ok {
		return
	}
	mp, ok := m.Media.(*tg.MessageMediaPoll)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.polls == nil || len(s.polls) >= maxPolls {
		s.polls = map[int64]pollRef{}
	}
	s.polls[mp.Poll.ID] = pollRef{peerKey(m.PeerID), m.ID}
}

// pollUpdate maps an updateMessagePoll to the message it concerns; ok is
// false when that message is unknown.
func (s *session) pollUpdate(u *tg.UpdateMessagePoll) (chat string, msg int, p model.Poll, ok bool) {
	if peer, has := u.GetPeer(); has {
		chat = peerKey(peer)
	}
	msg, _ = u.GetMsgID()
	if chat == "" || msg == 0 {
		s.mu.Lock()
		ref, known := s.polls[u.PollID]
		s.mu.Unlock()
		if !known {
			return "", 0, model.Poll{}, false
		}
		chat, msg = ref.chat, ref.msg
	}
	if poll, has := u.GetPoll(); has {
		p = *pollOf(poll, u.Results)
	} else {
		p = resultsOf(u.Results)
	}
	return chat, msg, p, true
}

func (s *session) emitPoll(sink provider.Sink, u *tg.UpdateMessagePoll) {
	chat, msg, p, ok := s.pollUpdate(u)
	if !ok {
		return
	}
	sink.Emit(model.Event{Kind: model.EvPoll, Message: &model.Message{ChatID: chat, ID: strconv.Itoa(msg), Poll: &p}})
}

// Vote chooses options of a poll with messages.sendVote (none: retracts).
func (s *session) Vote(ctx context.Context, chatID, msgID string, options []string) (model.Poll, error) {
	api, gaps, err := s.live()
	if err != nil {
		return model.Poll{}, err
	}
	peer, err := s.inputPeer(chatID)
	if err != nil {
		return model.Poll{}, err
	}
	id, err := strconv.Atoi(msgID)
	if err != nil {
		return model.Poll{}, fmt.Errorf("telegram: bad message id %q", msgID)
	}
	opts := make([][]byte, 0, len(options))
	for _, o := range options {
		b, err := optionBytes(o)
		if err != nil {
			return model.Poll{}, fmt.Errorf("telegram: bad poll option %q", o)
		}
		opts = append(opts, b)
	}
	res, err := api.MessagesSendVote(ctx, &tg.MessagesSendVoteRequest{Peer: peer, MsgID: id, Options: opts})
	if err != nil {
		return model.Poll{}, authErr(err)
	}
	out, found := pollIn(res)
	if err := gaps.Handle(ctx, res); err != nil {
		s.env.Logf("warn", "updates after vote: %v", err)
	}
	if found {
		return out, nil
	}
	// No poll in the answer: read the message again.
	m, err := s.fetchMessage(ctx, api, peer, id)
	if err != nil {
		return model.Poll{}, err
	}
	mp, ok := m.Media.(*tg.MessageMediaPoll)
	if !ok {
		return model.Poll{}, fmt.Errorf("telegram: message %s is not a poll", msgID)
	}
	return *pollOf(mp.Poll, mp.Results), nil
}

// pollIn finds the poll's new state in the answer to messages.sendVote.
func pollIn(res tg.UpdatesClass) (model.Poll, bool) {
	var list []tg.UpdateClass
	switch u := res.(type) {
	case *tg.Updates:
		list = u.Updates
	case *tg.UpdatesCombined:
		list = u.Updates
	case *tg.UpdateShort:
		list = []tg.UpdateClass{u.Update}
	}
	for _, x := range list {
		if u, ok := x.(*tg.UpdateMessagePoll); ok {
			if poll, has := u.GetPoll(); has {
				return *pollOf(poll, u.Results), true
			}
			return resultsOf(u.Results), true
		}
	}
	return model.Poll{}, false
}
