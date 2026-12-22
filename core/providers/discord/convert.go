package discord

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/richtext"
)

// Message types that are someone's message (docs: Message Types); the
// others are service messages.
var ordinaryTypes = map[int]bool{0: true, 19: true, 20: true, 23: true}

const flagVoice = 1 << 13 // IS_VOICE_MESSAGE

// serviceText says what a service message is about, for the types with
// nothing in content (or whose content is the new name).
func serviceText(m wMessage, who string) string {
	switch m.Type {
	case 1:
		if len(m.Mentions) > 0 {
			return who + " added " + m.Mentions[0].displayName()
		}
		return who + " added someone"
	case 2:
		if len(m.Mentions) > 0 && m.Mentions[0].ID != m.Author.ID {
			return who + " removed " + m.Mentions[0].displayName()
		}
		return who + " left"
	case 3:
		return who + " started a call"
	case 4:
		return who + " changed the name: " + m.Content
	case 5:
		return who + " changed the icon"
	case 6:
		return who + " pinned a message"
	case 7:
		return who + " joined the server"
	case 8, 9, 10, 11:
		return who + " boosted the server"
	case 18:
		return who + " started a thread: " + m.Content
	}
	if m.Content != "" {
		return m.Content
	}
	return who + " did something Parley does not show"
}

// userOf converts a Discord user and remembers them; nick is their
// server nickname (may be empty).
func (s *session) userOf(u wUser, nick string) model.User {
	out := model.User{ID: u.ID, Name: u.displayName(), Username: u.Username}
	if nick != "" {
		out.Name = nick
	}
	if u.Avatar != "" {
		out.Avatar = s.p.CDNURL + "avatars/" + u.ID + "/" + u.Avatar + ".png?size=128"
	}
	if out.Name == "" {
		out.Name = u.ID
	}
	s.mu.Lock()
	if old, ok := s.users[u.ID]; ok && nick == "" && old.Name != "" && u.Username == "" {
		out = old
	} else {
		s.users[u.ID] = out
	}
	s.mu.Unlock()
	return out
}

// user converts a user without a nickname (locks s.mu itself).
func (s *session) user(u wUser) model.User { return s.userOf(u, "") }

// knownUser is a user the session saw before, by id.
func (s *session) knownUser(id string) (model.User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	return u, ok
}

var markupToken = regexp.MustCompile(`<(@!?|@&|#|a?:[A-Za-z0-9_~]+:|t:|/[^:<>]+:)([0-9]+)(:[tTdDfFR])?>`)

// text turns Discord's message markup into text and spans: mentions,
// channels, custom emoji and timestamps become plain words (kept out of
// the Markdown parse), the rest is Discord's Markdown.
func (s *session) text(m wMessage, content string) (string, []model.TextSpan) {
	if content == "" {
		return "", nil
	}
	mentioned := map[string]wUser{}
	for _, u := range m.Mentions {
		mentioned[u.ID] = u
	}
	var b strings.Builder
	var keep []richtext.Range
	at := 0
	code := codeRanges(content)
	for _, loc := range markupToken.FindAllStringSubmatchIndex(content, -1) {
		if inRanges(code, loc[0]) {
			continue
		}
		kind, id := content[loc[2]:loc[3]], content[loc[4]:loc[5]]
		word := ""
		switch {
		case kind == "@" || kind == "@!":
			if u, ok := mentioned[id]; ok {
				word = "@" + u.displayName()
			} else if u, ok := s.knownUser(id); ok {
				word = "@" + u.Name
			} else {
				word = "@" + id
			}
		case kind == "@&":
			word = "@" + s.roleName(m.GuildID, id)
		case kind == "#":
			word = "#" + s.channelName(id)
		case kind == "t:":
			n, _ := strconv.ParseInt(id, 10, 64)
			word = time.Unix(n, 0).Local().Format("2006-01-02 15:04")
		case strings.HasPrefix(kind, "/"):
			word = strings.TrimSuffix(kind, ":")
		default: // <:name:id>, <a:name:id>
			word = ":" + strings.Split(kind, ":")[1] + ":"
		}
		b.WriteString(content[at:loc[0]])
		keep = append(keep, richtext.Range{Offset: b.Len(), Length: len(word)})
		b.WriteString(word)
		at = loc[1]
	}
	b.WriteString(content[at:])
	d := richtext.Parse(b.String(), richtext.Markdown, keep...)
	return d.Text, d.Spans
}

// codeRanges are the byte ranges of code blocks and inline code, where
// Discord shows markup as it is.
func codeRanges(src string) [][2]int {
	var out [][2]int
	for i := 0; i < len(src); {
		if src[i] != '`' {
			i++
			continue
		}
		n := 1
		for i+n < len(src) && src[i+n] == '`' && n < 3 {
			n++
		}
		fence := strings.Repeat("`", n)
		end := strings.Index(src[i+n:], fence)
		if end < 0 {
			i += n
			continue
		}
		stop := i + n + end + n
		out = append(out, [2]int{i, stop})
		i = stop
	}
	return out
}

func inRanges(rs [][2]int, at int) bool {
	for _, r := range rs {
		if at >= r[0] && at < r[1] {
			return true
		}
	}
	return false
}

func (s *session) roleName(guildID, id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if g, ok := s.st.guilds[guildID]; ok {
		if n := g.roleNames[id]; n != "" {
			return n
		}
	}
	return "role"
}

func (s *session) channelName(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.st.findChannel(id); c != nil && c.Name != "" {
		return c.Name
	}
	return id
}

// message converts a Discord message.
func (s *session) message(m wMessage) model.Message {
	nick := ""
	if m.Member != nil {
		nick = m.Member.Nick
	}
	sender := s.userOf(m.Author, nick)
	out := model.Message{
		ChatID: m.ChannelID, ID: m.ID, Sender: sender, Time: m.Timestamp,
		Outgoing: m.Author.ID == s.selfID,
	}
	if out.Time.IsZero() {
		out.Time = snowflakeTime(m.ID)
	}
	if n, err := strconv.ParseInt(m.ID, 10, 64); err == nil {
		out.Seq = n
	}
	if m.EditedTimestamp != nil {
		out.Edited = *m.EditedTimestamp
	}
	content, atts := m.Content, m.Attachments
	if m.Reference != nil {
		switch {
		case m.Reference.Type == 1:
			out.Forwarded = true
			if len(m.Snapshots) > 0 {
				content, atts = m.Snapshots[0].Message.Content, m.Snapshots[0].Message.Attachments
			}
		case m.Type == 19:
			out.ReplyTo = m.Reference.MessageID
		}
	}
	if ordinaryTypes[m.Type] {
		out.Text, out.Format = s.text(m, content)
	} else {
		out.Service = true
		out.Text = serviceText(m, sender.Name)
	}
	if out.Text == "" && len(m.Embeds) > 0 {
		e := m.Embeds[0]
		out.Text = strings.TrimSpace(e.Title + "\n" + e.Description)
	}
	for _, a := range atts {
		out.Attachments = append(out.Attachments, s.attachment(m, a))
	}
	for _, st := range m.Stickers {
		if st.Format == 3 { // Lottie: nothing the app can draw
			if out.Text == "" {
				out.Text = "Sticker: " + st.Name
			}
			continue
		}
		ext := ".png"
		if st.Format == 4 {
			ext = ".gif"
		}
		out.Attachments = append(out.Attachments, model.Attachment{
			Kind: model.AttachSticker, Name: st.Name, MIME: "image/" + strings.TrimPrefix(ext, "."),
			Ref: s.p.CDNURL + "stickers/" + st.ID + ext,
		})
	}
	out.Reactions = s.reactions(m.Reactions)
	out.Mentioned = !out.Outgoing && s.mentions(m)
	return out
}

func (s *session) mentions(m wMessage) bool {
	if m.MentionEveryone {
		return true
	}
	for _, u := range m.Mentions {
		if u.ID == s.selfID {
			return true
		}
	}
	if len(m.MentionRoles) == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if g, ok := s.st.guilds[m.GuildID]; ok {
		for _, r := range m.MentionRoles {
			if slices.Contains(g.selfRoles, r) {
				return true
			}
		}
	}
	return false
}

// Attachment refs name the attachment, not its address: Discord's file
// addresses are signed and expire, so Media looks the current one up.
const attPrefix = "att:"

func attRef(channelID, msgID, attID string, thumb bool) string {
	r := attPrefix + channelID + ":" + msgID + ":" + attID
	if thumb {
		r += ":thumb"
	}
	return r
}

func (s *session) attachment(m wMessage, a wAttachment) model.Attachment {
	s.mu.Lock()
	s.files[a.ID] = a
	s.mu.Unlock()
	out := model.Attachment{
		Kind: model.AttachFile, Name: a.Filename, MIME: a.ContentType, Size: a.Size,
		Ref: attRef(m.ChannelID, m.ID, a.ID, false), Width: a.Width, Height: a.Height,
		Duration: time.Duration(a.Duration * float64(time.Second)),
	}
	ct := strings.ToLower(a.ContentType)
	switch {
	case m.Flags&flagVoice != 0:
		out.Kind = model.AttachVoice
	case strings.HasPrefix(ct, "image/"):
		out.Kind = model.AttachImage
		out.Thumb = attRef(m.ChannelID, m.ID, a.ID, true)
	case strings.HasPrefix(ct, "video/"):
		out.Kind = model.AttachVideo
		out.Thumb = attRef(m.ChannelID, m.ID, a.ID, true)
	case strings.HasPrefix(ct, "audio/"):
		out.Kind = model.AttachAudio
	}
	return out
}

// emojiName is how a reaction's emoji is shown: the emoji itself, or a
// custom one by its name in colons (whose API form is remembered).
func (s *session) emojiName(e wEmoji) string {
	if e.ID == "" {
		return e.Name
	}
	name := ":" + e.Name + ":"
	s.mu.Lock()
	s.emoji[name] = e.Name + ":" + e.ID
	s.mu.Unlock()
	return name
}

func (s *session) reactions(rs []wReaction) []model.Reaction {
	var out []model.Reaction
	for _, r := range rs {
		out = append(out, model.Reaction{Emoji: s.emojiName(r.Emoji), Count: r.Count, Mine: r.Me})
	}
	return out
}

// outText is what Discord gets for an outgoing text: a quote as "> "
// lines, mentions as <@id>, the Markdown as typed (Discord renders it).
func outText(o model.Outgoing) string {
	head := ""
	if strings.TrimSpace(o.Quote) != "" {
		q := o
		q.Text = ""
		head = q.QuotedText()
	}
	return head + model.MentionedText(o.Text, o.Mentions, func(m model.Mention, _ string) string {
		return "<@" + m.User.ID + ">"
	}, nil)
}
