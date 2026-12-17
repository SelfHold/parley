package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// --- Media ---------------------------------------------------------------

// limitWriter fails once more than n bytes were written.
type limitWriter struct {
	buf bytes.Buffer
	n   int64
	// progress hears what has arrived of total (0: unknown).
	progress provider.ProgressFunc
	total    int64
}

func (w *limitWriter) Write(p []byte) (int, error) {
	if int64(w.buf.Len()+len(p)) > w.n {
		return 0, provider.ErrTooLarge
	}
	n, err := w.buf.Write(p)
	if w.progress != nil {
		w.progress(int64(w.buf.Len()), w.total)
	}
	return n, err
}

func (s *session) Media(ctx context.Context, ref string, limit int64) ([]byte, string, error) {
	api, _, err := s.live()
	if err != nil {
		return nil, "", err
	}
	kind, rest, _ := strings.Cut(ref, ":")
	i := strings.LastIndexByte(rest, ':')
	if i < 0 {
		return nil, "", fmt.Errorf("telegram: bad media ref %q", ref)
	}
	chat, num := rest[:i], rest[i+1:]
	var (
		loc  tg.InputFileLocationClass
		mime string
		size int64
	)
	switch kind {
	case "a":
		photoID, err := strconv.ParseInt(num, 10, 64)
		if err != nil {
			return nil, "", fmt.Errorf("telegram: bad media ref %q", ref)
		}
		peer, err := s.inputPeer(chat)
		if err != nil {
			return nil, "", err
		}
		loc, mime = &tg.InputPeerPhotoFileLocation{Peer: peer, PhotoID: photoID}, "image/jpeg"
	case "m", "t":
		id, err := strconv.Atoi(num)
		if err != nil {
			return nil, "", fmt.Errorf("telegram: bad media ref %q", ref)
		}
		media, err := s.messageMedia(ctx, api, chat, id)
		if err != nil {
			return nil, "", err
		}
		if loc, mime, size, err = fileLocation(media, kind == "t"); err != nil {
			return nil, "", err
		}
	case richRefFile, richRefThumb:
		idText, fileText, _ := strings.Cut(num, ".")
		id, err1 := strconv.Atoi(idText)
		fileID, err2 := strconv.ParseInt(fileText, 10, 64)
		if err1 != nil || err2 != nil {
			return nil, "", fmt.Errorf("telegram: bad media ref %q", ref)
		}
		media, err := s.richMedia(ctx, api, chat, id, fileID)
		if err != nil {
			return nil, "", err
		}
		if loc, mime, size, err = fileLocation(media, kind == richRefThumb); err != nil {
			return nil, "", err
		}
	default:
		return nil, "", fmt.Errorf("telegram: bad media ref %q", ref)
	}
	if size > limit {
		return nil, "", provider.ErrTooLarge
	}
	w := &limitWriter{n: limit, progress: provider.Progress(ctx), total: size}
	w.progress(0, size)
	if _, err := downloader.NewDownloader().Download(api, loc).Stream(ctx, w); err != nil {
		return nil, "", authErr(err)
	}
	data := w.buf.Bytes()
	if mime == "" {
		mime = http.DetectContentType(data)
	}
	return data, mime, nil
}

// messageMedia fetches a message again for a fresh file reference.
func (s *session) messageMedia(ctx context.Context, api *tg.Client, chat string, id int) (tg.MessageMediaClass, error) {
	peer, err := s.inputPeer(chat)
	if err != nil {
		return nil, err
	}
	m, err := s.fetchMessage(ctx, api, peer, id)
	if err != nil {
		return nil, err
	}
	if m.Media == nil {
		return nil, errors.New("telegram: the message has no media (deleted?)")
	}
	return m.Media, nil
}

// richMedia fetches a rich message again for a fresh file reference and
// returns one of its files as media.
func (s *session) richMedia(ctx context.Context, api *tg.Client, chat string, id int, fileID int64) (tg.MessageMediaClass, error) {
	peer, err := s.inputPeer(chat)
	if err != nil {
		return nil, err
	}
	m, err := s.fetchMessage(ctx, api, peer, id)
	if err != nil {
		return nil, err
	}
	if media := richFile(m.RichMessage, fileID); media != nil {
		return media, nil
	}
	return nil, errors.New("telegram: the file is no longer in the message (edited?)")
}

// richFile is a rich message's photo or document by id, as media.
func richFile(rm tg.RichMessage, id int64) tg.MessageMediaClass {
	for _, p := range rm.Photos {
		if p.GetID() == id {
			return &tg.MessageMediaPhoto{Photo: p}
		}
	}
	for _, d := range rm.Documents {
		if d.GetID() == id {
			return &tg.MessageMediaDocument{Document: d}
		}
	}
	return nil
}

var _ provider.MessageGetter = (*session)(nil)

// Message fetches one message of a chat (the original of a reply).
func (s *session) Message(ctx context.Context, chatID, id string) (model.Message, error) {
	api, _, err := s.live()
	if err != nil {
		return model.Message{}, err
	}
	n, err := strconv.Atoi(id)
	if err != nil {
		return model.Message{}, fmt.Errorf("telegram: bad message id %q", id)
	}
	peer, err := s.inputPeer(chatID)
	if err != nil {
		return model.Message{}, err
	}
	m, err := s.fetchMessage(ctx, api, peer, n)
	if err != nil {
		return model.Message{}, err
	}
	out, ok := s.convert(m)
	if !ok {
		return model.Message{}, errors.New("telegram: message not found")
	}
	return out, nil
}

// fetchMessage fetches one message: channels.getMessages in channels
// and supergroups, messages.getMessages elsewhere.
func (s *session) fetchMessage(ctx context.Context, api *tg.Client, peer tg.InputPeerClass, id int) (*tg.Message, error) {
	ids := []tg.InputMessageClass{&tg.InputMessageID{ID: id}}
	var res tg.MessagesMessagesClass
	var err error
	if ch, ok := peer.(*tg.InputPeerChannel); ok {
		res, err = api.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{
			Channel: &tg.InputChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash}, ID: ids,
		})
	} else {
		res, err = api.MessagesGetMessages(ctx, ids)
	}
	if err != nil {
		return nil, authErr(err)
	}
	page, ok := res.AsModified()
	if !ok {
		return nil, errors.New("telegram: message not found")
	}
	s.learn(page.GetUsers(), page.GetChats())
	for _, mc := range page.GetMessages() {
		if m, ok := mc.(*tg.Message); ok && m.ID == id {
			return m, nil
		}
	}
	return nil, errors.New("telegram: message not found (deleted?)")
}

// fileLocation is where the file (or its preview) of a message's media is.
func fileLocation(media tg.MessageMediaClass, thumb bool) (tg.InputFileLocationClass, string, int64, error) {
	switch m := media.(type) {
	case *tg.MessageMediaPhoto:
		p, ok := m.Photo.(*tg.Photo)
		if !ok {
			return nil, "", 0, errors.New("telegram: photo is gone")
		}
		full, small, _, _, size := photoSizes(p.Sizes)
		typ := full
		if thumb {
			typ, size = small, 0
		}
		return &tg.InputPhotoFileLocation{ID: p.ID, AccessHash: p.AccessHash, FileReference: p.FileReference, ThumbSize: typ}, "image/jpeg", size, nil
	case *tg.MessageMediaDocument:
		d, ok := m.Document.(*tg.Document)
		if !ok {
			return nil, "", 0, errors.New("telegram: file is gone")
		}
		loc := &tg.InputDocumentFileLocation{ID: d.ID, AccessHash: d.AccessHash, FileReference: d.FileReference}
		if !thumb {
			return loc, d.MimeType, d.Size, nil
		}
		if _, small, _, _, _ := photoSizes(d.Thumbs); small != "" {
			loc.ThumbSize = small
			return loc, "", 0, nil
		}
		return loc, d.MimeType, d.Size, nil // no preview: the file itself (a small image)
	}
	return nil, "", 0, errors.New("telegram: no file in this message")
}

// --- Threads (channel comments) --------------------------------------------

func (s *session) Thread(ctx context.Context, chatID, threadID, beforeID string, limit int) ([]model.Message, bool, error) {
	api, _, err := s.live()
	if err != nil {
		return nil, false, err
	}
	peer, err := s.inputPeer(chatID)
	if err != nil {
		return nil, false, err
	}
	post, err := strconv.Atoi(threadID)
	if err != nil {
		return nil, false, fmt.Errorf("telegram: bad thread id %q", threadID)
	}
	offset := 0
	if beforeID != "" {
		if offset, err = strconv.Atoi(beforeID); err != nil {
			return nil, false, fmt.Errorf("telegram: bad message id %q", beforeID)
		}
	}
	res, err := api.MessagesGetReplies(ctx, &tg.MessagesGetRepliesRequest{Peer: peer, MsgID: post, OffsetID: offset, Limit: limit})
	if err != nil && post == generalTopic && s.forum(chatID) {
		// The general topic has no message that opened it.
		return s.generalTopic(ctx, api, peer, offset, limit)
	}
	if err != nil {
		return nil, false, authErr(err)
	}
	page, ok := res.AsModified()
	if !ok {
		return nil, false, nil
	}
	s.learn(page.GetUsers(), page.GetChats())
	raw := page.GetMessages()
	out := make([]model.Message, 0, len(raw))
	for _, mc := range raw {
		if m, ok := s.convert(mc); ok {
			m.Thread = nil
			out = append(out, m)
		}
	}
	return out, len(raw) >= limit, nil
}

// generalTopic reads a forum's general topic from the chat's history.
func (s *session) generalTopic(ctx context.Context, api *tg.Client, peer tg.InputPeerClass, offset, limit int) ([]model.Message, bool, error) {
	var out []model.Message
	for range 5 {
		res, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: peer, OffsetID: offset, Limit: 100})
		if err != nil {
			return out, len(out) > 0, authErr(err)
		}
		page, ok := res.AsModified()
		if !ok {
			return out, false, nil
		}
		s.learn(page.GetUsers(), page.GetChats())
		raw := page.GetMessages()
		for _, mc := range raw {
			if topicOf(mc) != generalTopic {
				continue
			}
			if m, ok := s.convert(mc); ok {
				out = append(out, m)
				if len(out) == limit {
					return out, true, nil
				}
			}
		}
		if len(raw) < 100 {
			return out, false, nil
		}
		offset = raw[len(raw)-1].GetID()
	}
	return out, true, nil
}

// discussion returns the comment group of a channel post and the id of
// the post's copy there, which comments reply to.
func (s *session) discussion(ctx context.Context, api *tg.Client, chatID string, post int) (string, int, error) {
	peer, err := s.inputPeer(chatID)
	if err != nil {
		return "", 0, err
	}
	res, err := api.MessagesGetDiscussionMessage(ctx, &tg.MessagesGetDiscussionMessageRequest{Peer: peer, MsgID: post})
	if err != nil {
		return "", 0, authErr(err)
	}
	s.learn(res.Users, res.Chats)
	for _, mc := range res.Messages {
		if m, ok := mc.(*tg.Message); ok {
			return peerKey(m.PeerID), m.ID, nil
		}
	}
	return "", 0, errors.New("telegram: comments are off for this post")
}

// --- Reactions -------------------------------------------------------------

func (s *session) React(ctx context.Context, chatID, msgID, emoji string, on bool) ([]model.Reaction, error) {
	api, gaps, err := s.live()
	if err != nil {
		return nil, err
	}
	peer, err := s.inputPeer(chatID)
	if err != nil {
		return nil, err
	}
	id, err := strconv.Atoi(msgID)
	if err != nil {
		return nil, fmt.Errorf("telegram: bad message id %q", msgID)
	}
	// One reaction per message (what any account may set): choosing one
	// replaces the previous, taking it back leaves none.
	req := &tg.MessagesSendReactionRequest{Peer: peer, MsgID: id, Reaction: []tg.ReactionClass{}}
	if on {
		req.Reaction = []tg.ReactionClass{&tg.ReactionEmoji{Emoticon: emoji}}
	}
	res, err := api.MessagesSendReaction(ctx, req)
	if err != nil {
		return nil, authErr(err)
	}
	out, found := reactionsIn(res, id)
	if err := gaps.Handle(ctx, res); err != nil {
		s.env.Logf("warn", "updates after reaction: %v", err)
	}
	if found {
		return out, nil
	}
	// The answer does not always carry the new reactions (an empty
	// updates, or an edit of another shape): ask for them.
	return s.currentReactions(ctx, api, peer, id)
}

// reactionsIn finds the reactions of message id in the answer to
// messages.sendReaction: an updateMessageReactions, or the message
// itself in an edit update, in any of the updates shapes.
func reactionsIn(res tg.UpdatesClass, id int) ([]model.Reaction, bool) {
	var list []tg.UpdateClass
	switch u := res.(type) {
	case *tg.Updates:
		list = u.Updates
	case *tg.UpdatesCombined:
		list = u.Updates
	case *tg.UpdateShort:
		list = []tg.UpdateClass{u.Update}
	}
	var out []model.Reaction
	found := false
	for _, x := range list {
		var m tg.MessageClass
		switch r := x.(type) {
		case *tg.UpdateMessageReactions:
			if r.MsgID == id {
				out, found = reactionsOf(r.Reactions), true
			}
			continue
		case *tg.UpdateEditMessage:
			m = r.Message
		case *tg.UpdateEditChannelMessage:
			m = r.Message
		default:
			continue
		}
		if msg, ok := m.(*tg.Message); ok && msg.ID == id {
			rs, _ := msg.GetReactions()
			out, found = reactionsOf(rs), true
		}
	}
	return out, found
}

// currentReactions asks for the current reactions of one message
// (messages.getMessagesReactions), falling back to the message itself.
func (s *session) currentReactions(ctx context.Context, api *tg.Client, peer tg.InputPeerClass, id int) ([]model.Reaction, error) {
	res, err := api.MessagesGetMessagesReactions(ctx, &tg.MessagesGetMessagesReactionsRequest{Peer: peer, ID: []int{id}})
	if err == nil {
		if out, ok := reactionsIn(res, id); ok {
			return out, nil
		}
	}
	m, err := s.fetchMessage(ctx, api, peer, id)
	if err != nil {
		return nil, err
	}
	rs, _ := m.GetReactions()
	return reactionsOf(rs), nil
}

// Edit changes the text (or caption) of one of the account's messages
// with messages.editMessage. The whole message comes back as an edit
// update; the answer here carries the new text only.
// Delete deletes messages: messages.deleteMessages (revoke = for
// everyone) in private chats and basic groups, channels.deleteMessages
// (always for everyone) in channels and supergroups.
func (s *session) Delete(ctx context.Context, chatID string, msgIDs []string, forAll bool) error {
	api, _, err := s.live()
	if err != nil {
		return err
	}
	peer, err := s.inputPeer(chatID)
	if err != nil {
		return err
	}
	ids := make([]int, 0, len(msgIDs))
	for _, m := range msgIDs {
		id, err := strconv.Atoi(m)
		if err != nil {
			return fmt.Errorf("telegram: bad message id %q", m)
		}
		ids = append(ids, id)
	}
	if ch, ok := peer.(*tg.InputPeerChannel); ok {
		if !forAll {
			return errors.New("in channels and supergroups a message can be deleted only for everyone")
		}
		_, err = api.ChannelsDeleteMessages(ctx, &tg.ChannelsDeleteMessagesRequest{
			Channel: &tg.InputChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash}, ID: ids,
		})
	} else {
		_, err = api.MessagesDeleteMessages(ctx, &tg.MessagesDeleteMessagesRequest{Revoke: forAll, ID: ids})
	}
	return authErr(err)
}

// DeletesForMe: outside channels and supergroups.
func (s *session) DeletesForMe() bool { return true }

func (s *session) Edit(ctx context.Context, chatID, msgID, text string) (model.Message, error) {
	api, gaps, err := s.live()
	if err != nil {
		return model.Message{}, err
	}
	peer, err := s.inputPeer(chatID)
	if err != nil {
		return model.Message{}, err
	}
	id, err := strconv.Atoi(msgID)
	if err != nil {
		return model.Message{}, fmt.Errorf("telegram: bad message id %q", msgID)
	}
	d, ents := s.outgoingText(model.Outgoing{Text: text}, text)
	req := &tg.MessagesEditMessageRequest{Peer: peer, ID: id}
	req.SetMessage(d.Text)
	// Always set, or an edit that removes all styles would keep the old ones.
	req.SetEntities(ents)
	res, err := api.MessagesEditMessage(ctx, req)
	if tgerr.Is(err, "MESSAGE_NOT_MODIFIED") {
		err = nil
	}
	if err != nil {
		return model.Message{}, authErr(err)
	}
	if res != nil {
		if err := gaps.Handle(ctx, res); err != nil {
			s.env.Logf("warn", "updates after edit: %v", err)
		}
	}
	return model.Message{ChatID: chatID, ID: msgID, Text: d.Text, Format: d.Spans, Edited: time.Now(), Outgoing: true}, nil
}
