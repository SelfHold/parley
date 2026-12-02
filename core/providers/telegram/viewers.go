package telegram

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

var _ provider.Viewers = (*session)(nil)

// reactorPages caps how many pages (of reactorPage) of who reacted are read.
const (
	reactorPage  = 100
	reactorPages = 5
)

// Viewers tells who saw a message and who reacted, as Telegram's own apps
// show it:
//   - a direct chat: when the person read the account's message
//     (messages.getOutboxReadDate; not told when either side hides read
//     times, or for old messages);
//   - a group: who read the account's message and when
//     (messages.getMessageReadParticipants; only small groups and recent
//     messages);
//   - a channel: the post's view count (messages.getMessagesViews); who
//     reacted to a post is not told;
//   - everywhere: who reacted and when (messages.getMessageReactionsList).
//
// A refusal from the server (too big, too old, private, not the account's
// message) leaves that part out; only a failed connection fails the call.
func (s *session) Viewers(ctx context.Context, chatID, msgID string) (model.Viewers, error) {
	api, _, err := s.live()
	if err != nil {
		return model.Viewers{}, err
	}
	peer, err := s.inputPeer(chatID)
	if err != nil {
		return model.Viewers{}, err
	}
	id, err := strconv.Atoi(msgID)
	if err != nil {
		return model.Viewers{}, fmt.Errorf("telegram: bad message id %q", msgID)
	}
	var (
		out   model.Viewers
		byKey = map[string]int{}
	)
	viewer := func(key string) *model.Viewer {
		if i, ok := byKey[key]; ok {
			return &out.List[i]
		}
		byKey[key] = len(out.List)
		out.List = append(out.List, model.Viewer{User: s.viewerUser(key)})
		return &out.List[len(out.List)-1]
	}

	s.mu.Lock()
	kind := s.kinds[chatID]
	s.mu.Unlock()
	switch peer.(type) {
	case *tg.InputPeerUser:
		d, err := api.MessagesGetOutboxReadDate(ctx, &tg.MessagesGetOutboxReadDateRequest{Peer: peer, MsgID: id})
		switch {
		case err == nil:
			out.Reads = true
			viewer(chatID).Read = time.Unix(int64(d.Date), 0)
		case tgerr.Is(err, "MESSAGE_NOT_READ_YET"):
			out.Reads = true
		default:
			if err := s.refused(err, "read date"); err != nil {
				return model.Viewers{}, err
			}
		}
	case *tg.InputPeerChat, *tg.InputPeerChannel:
		if kind == model.ChatChannel {
			res, err := api.MessagesGetMessagesViews(ctx, &tg.MessagesGetMessagesViewsRequest{Peer: peer, ID: []int{id}})
			if err != nil {
				if err := s.refused(err, "views"); err != nil {
					return model.Viewers{}, err
				}
			} else if len(res.Views) > 0 {
				s.learn(res.Users, res.Chats)
				out.Views = res.Views[0].Views
			}
			break
		}
		reads, err := api.MessagesGetMessageReadParticipants(ctx, &tg.MessagesGetMessageReadParticipantsRequest{Peer: peer, MsgID: id})
		if err != nil {
			if err := s.refused(err, "readers"); err != nil {
				return model.Viewers{}, err
			}
			break
		}
		out.Reads = true
		s.knowUsers(ctx, chatID, reads)
		for _, r := range reads {
			viewer("u" + strconv.FormatInt(r.UserID, 10)).Read = time.Unix(int64(r.Date), 0)
		}
	}

	offset := ""
	for range reactorPages {
		req := &tg.MessagesGetMessageReactionsListRequest{Peer: peer, ID: id, Limit: reactorPage}
		if offset != "" {
			req.SetOffset(offset)
		}
		res, err := api.MessagesGetMessageReactionsList(ctx, req)
		if err != nil {
			if err := s.refused(err, "reactions list"); err != nil {
				return model.Viewers{}, err
			}
			break
		}
		s.learn(res.Users, res.Chats)
		for _, r := range res.Reactions {
			e := reactionEmoji(r.Reaction)
			if e == "" {
				continue
			}
			v := viewer(peerKey(r.PeerID))
			v.Reactions = append(v.Reactions, e)
			if at := time.Unix(int64(r.Date), 0); at.After(v.Reacted) {
				v.Reacted = at
			}
		}
		next, ok := res.GetNextOffset()
		if !ok || next == "" || len(res.Reactions) == 0 {
			break
		}
		offset = next
	}
	self := s.selfUser().ID
	list := out.List[:0]
	for _, v := range out.List {
		// The account's own read is no news; its reaction is.
		if v.User.ID == self && len(v.Reactions) == 0 {
			continue
		}
		list = append(list, v)
	}
	out.List = list
	return out, nil
}

// refused tells a server's refusal to say (logged, nil: leave that part
// out) from a failure (returned).
func (s *session) refused(err error, what string) error {
	if rpc, ok := tgerr.As(err); ok && rpc.Code != 401 {
		s.env.Logf("info", "%s: %v", what, err)
		return nil
	}
	return authErr(err)
}

// knowUsers makes sure the readers of a group's message are known by name:
// read participants come as bare ids. Groups that tell them are small, so
// one members' read learns everyone.
func (s *session) knowUsers(ctx context.Context, chatID string, reads []tg.ReadParticipantDate) {
	for _, r := range reads {
		if _, ok := s.user("u" + strconv.FormatInt(r.UserID, 10)); !ok {
			if _, err := s.Members(ctx, chatID, "", 200); err != nil {
				s.env.Logf("info", "readers' names: %v", err)
			}
			return
		}
	}
}

// viewerUser is the person (or, for a channel reacting, the chat) behind a
// peer key; an unknown one is named by its id.
func (s *session) viewerUser(key string) model.User {
	if u, ok := s.user(key); ok {
		return u
	}
	if t := s.title(key); t != "" {
		u := model.User{ID: key, Name: t}
		s.mu.Lock()
		photo := s.photos[key]
		s.mu.Unlock()
		if photo != 0 {
			u.Avatar = avatarRef(key, photo)
		}
		return u
	}
	return model.User{ID: key, Name: key}
}

// reactionEmoji names a reaction as reactionsOf does ("": one the app
// cannot draw).
func reactionEmoji(r tg.ReactionClass) string {
	switch x := r.(type) {
	case *tg.ReactionEmoji:
		return x.Emoticon
	case *tg.ReactionPaid:
		return "⭐"
	}
	return ""
}

// TellsReads: direct chats, small groups and channel views.
func (s *session) TellsReads() bool { return true }
