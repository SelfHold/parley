package discord

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// --- Media -------------------------------------------------------------------

// mediaHosts are where Discord serves files. No credentials go to them:
// the addresses carry their own signatures.
var mediaHosts = map[string]bool{"cdn.discordapp.com": true, "media.discordapp.net": true}

func (s *session) mediaHost(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return false
	}
	if mediaHosts[u.Hostname()] && u.Scheme == "https" {
		return true
	}
	cdn, err := url.Parse(s.p.CDNURL)
	return err == nil && u.Host == cdn.Host && u.Scheme == cdn.Scheme
}

// thumbSize is the longer side of a preview in pixels.
const thumbSize = 400

// fileURL is the address of an attachment, or of its preview: Discord's
// media proxy scales pictures and gives a video's first frame.
func fileURL(a wAttachment, thumb bool) string {
	if !thumb || a.ProxyURL == "" {
		return a.URL
	}
	w, h := a.Width, a.Height
	if w > thumbSize || h > thumbSize {
		if w >= h {
			w, h = thumbSize, max(1, h*thumbSize/max(w, 1))
		} else {
			w, h = max(1, w*thumbSize/max(h, 1)), thumbSize
		}
	}
	sep := "?"
	if strings.Contains(a.ProxyURL, "?") {
		sep = "&"
	}
	q := "format=webp"
	if strings.HasPrefix(a.ContentType, "video/") {
		q = "format=jpeg"
	}
	if w > 0 && h > 0 {
		q += "&width=" + strconv.Itoa(w) + "&height=" + strconv.Itoa(h)
	}
	return a.ProxyURL + sep + q
}

func (s *session) Media(ctx context.Context, ref string, limit int64) ([]byte, string, error) {
	if !strings.HasPrefix(ref, attPrefix) {
		if !s.mediaHost(ref) {
			return nil, "", errors.New("discord: bad media ref")
		}
		data, mime, _, err := s.fetch(ctx, ref, limit)
		return data, mime, err
	}
	parts := strings.Split(strings.TrimPrefix(ref, attPrefix), ":")
	if len(parts) < 3 {
		return nil, "", errors.New("discord: bad media ref")
	}
	chatID, msgID, attID := parts[0], parts[1], parts[2]
	thumb := len(parts) > 3 && parts[3] == "thumb"
	s.mu.Lock()
	a, ok := s.files[attID]
	s.mu.Unlock()
	if ok {
		data, mime, status, err := s.fetch(ctx, fileURL(a, thumb), limit)
		if err == nil || (status != http.StatusNotFound && status != http.StatusForbidden) {
			return data, mime, err
		}
	}
	// Unknown here, or its address expired: the message has a fresh one.
	m, err := s.api.message(ctx, chatID, msgID)
	if err != nil {
		return nil, "", err
	}
	found := false
	for _, at := range append(m.Attachments, snapshotFiles(m)...) {
		s.mu.Lock()
		s.files[at.ID] = at
		s.mu.Unlock()
		if at.ID == attID {
			a, found = at, true
		}
	}
	if !found {
		return nil, "", errors.New("discord: the file is gone")
	}
	data, mime, _, err := s.fetch(ctx, fileURL(a, thumb), limit)
	return data, mime, err
}

func snapshotFiles(m wMessage) []wAttachment {
	var out []wAttachment
	for _, sn := range m.Snapshots {
		out = append(out, sn.Message.Attachments...)
	}
	return out
}

func (s *session) fetch(ctx context.Context, raw string, limit int64) ([]byte, string, int, error) {
	if !s.mediaHost(raw) {
		return nil, "", 0, errors.New("discord: file outside Discord refused")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, "", 0, err
	}
	resp, err := s.api.http.Do(req)
	if err != nil {
		return nil, "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", resp.StatusCode, fmt.Errorf("discord: file: HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return nil, "", resp.StatusCode, provider.ErrTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(provider.ProgressReader(ctx, resp.Body, resp.ContentLength), limit+1))
	if err != nil {
		return nil, "", resp.StatusCode, err
	}
	if int64(len(data)) > limit {
		return nil, "", resp.StatusCode, provider.ErrTooLarge
	}
	return data, resp.Header.Get("Content-Type"), resp.StatusCode, nil
}

// --- Reactions, edits, deletes, files ----------------------------------------

func (s *session) React(ctx context.Context, chatID, msgID, emoji string, on bool) ([]model.Reaction, error) {
	api := emoji
	s.mu.Lock()
	if v, ok := s.emoji[emoji]; ok {
		api = v
	}
	s.mu.Unlock()
	if strings.HasPrefix(api, ":") && strings.HasSuffix(api, ":") {
		return nil, errors.New("discord: unknown custom emoji " + emoji)
	}
	if err := s.api.react(ctx, chatID, msgID, api, on); err != nil {
		return nil, err
	}
	m, err := s.api.message(ctx, chatID, msgID)
	if err != nil {
		return nil, err
	}
	return s.reactions(m.Reactions), nil
}

func (s *session) Edit(ctx context.Context, chatID, msgID, text string) (model.Message, error) {
	m, err := s.api.edit(ctx, chatID, msgID, text)
	if err != nil {
		return model.Message{}, err
	}
	m.ChannelID = chatID
	return s.message(m), nil
}

func (s *session) Delete(ctx context.Context, chatID string, msgIDs []string, forAll bool) error {
	if !forAll {
		return errors.New("discord: messages can only be deleted for everyone")
	}
	for _, id := range msgIDs {
		if err := s.api.deleteMessage(ctx, chatID, id); err != nil && !isGone(err) {
			return err
		}
	}
	return nil
}

// DeletesForMe: Discord deletes for everyone only.
func (s *session) DeletesForMe() bool { return false }

// filesPerMessage is how many files Discord takes in one message.
const filesPerMessage = 10

// SendFiles sends the files as messages of up to ten files each; the text
// goes with the first.
func (s *session) SendFiles(ctx context.Context, chatID string, o model.Outgoing) ([]model.Message, error) {
	var out []model.Message
	for i := 0; i < len(o.Files); i += filesPerMessage {
		part := o
		if i > 0 {
			part.Text, part.Quote, part.Mentions = "", "", nil
		}
		b := newSend(part)
		m, err := s.api.sendFiles(ctx, chatID, b, o.Files[i:min(i+filesPerMessage, len(o.Files))])
		if err != nil {
			return out, err
		}
		m.ChannelID = chatID
		s.sentIn(chatID, m.ID)
		out = append(out, s.message(m))
	}
	return out, nil
}

func (s *session) Message(ctx context.Context, chatID, id string) (model.Message, error) {
	m, err := s.api.message(ctx, chatID, id)
	if err != nil {
		return model.Message{}, err
	}
	m.ChannelID = chatID
	return s.message(m), nil
}

// --- Members, folders, direct chats ------------------------------------------

// Members returns people to mention: the recipients of a DM, a server's
// members that match (Discord answers this search for bots with the
// Server Members intent), else the people who wrote in the channel lately.
func (s *session) Members(ctx context.Context, chatID, query string, limit int) ([]model.User, error) {
	if limit <= 0 {
		limit = 20
	}
	s.mu.Lock()
	var recips []wUser
	guildID := ""
	if c := s.st.findChannel(chatID); c != nil {
		recips, guildID = append([]wUser(nil), c.Recipients...), c.GuildID
	}
	authors := append([]string(nil), s.authors[chatID]...)
	s.mu.Unlock()

	var out []model.User
	seen := map[string]bool{s.selfID: true}
	add := func(u model.User) bool {
		if seen[u.ID] || !model.MatchUser(u, query) {
			return false
		}
		seen[u.ID] = true
		out = append(out, u)
		return len(out) >= limit
	}
	for _, r := range recips {
		if add(s.user(r)) {
			return out, nil
		}
	}
	if guildID != "" && strings.TrimSpace(query) != "" {
		if ms, err := s.api.searchMembers(ctx, guildID, strings.TrimSpace(query), limit); err == nil {
			for _, m := range ms {
				if m.User != nil && add(s.userOf(*m.User, m.Nick)) {
					return out, nil
				}
			}
		} else if errors.Is(err, provider.ErrAuth) {
			return nil, err
		}
	}
	for _, id := range authors {
		if u, ok := s.knownUser(id); ok && add(u) {
			break
		}
	}
	return out, nil
}

// ChatFolders: one folder per server.
func (s *session) ChatFolders(ctx context.Context) ([]model.ChatFolder, error) {
	if err := s.ensureLoaded(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.folders(), nil
}

func (s *session) DirectChat(ctx context.Context, userID string) (model.Chat, error) {
	if userID == "" || userID == s.selfID {
		return model.Chat{}, provider.ErrUnsupported
	}
	s.mu.Lock()
	var found *wChannel
	for _, c := range s.st.dms {
		if c.Type == chanDM && len(c.Recipients) > 0 && c.Recipients[0].ID == userID {
			cc := *c
			found = &cc
			break
		}
	}
	reads := s.reads
	s.mu.Unlock()
	if found == nil {
		c, err := s.api.openDM(ctx, userID)
		if err != nil {
			return model.Chat{}, err
		}
		s.mu.Lock()
		s.st.putChannel(c)
		s.mu.Unlock()
		found = &c
	}
	return s.chatOf(found, reads), nil
}
