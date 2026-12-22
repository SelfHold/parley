package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"time"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// api is Discord's REST API with one account's token.
type api struct {
	base  string
	token string
	bot   bool
	http  *http.Client
}

// apiError is an error answer of the API. Its text carries no credentials.
type apiError struct {
	Status  int
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *apiError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("discord: %s (HTTP %d)", e.Message, e.Status)
	}
	return fmt.Sprintf("discord: HTTP %d", e.Status)
}

const (
	maxRetries  = 3
	maxRetryFor = 30 * time.Second
)

func (a *api) authorization() string {
	if a.bot {
		return "Bot " + a.token
	}
	return a.token
}

// do sends a request and decodes the JSON answer into out (may be nil).
// body is JSON-encoded unless it is a *multipartBody. A rate-limited
// request waits as long as Discord asks (up to maxRetryFor) and is sent
// again; 401 is provider.ErrAuth.
func (a *api) do(ctx context.Context, method, path string, q url.Values, body any, out any) error {
	u := a.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	for try := 0; ; try++ {
		var rd io.Reader
		var ctype string
		var length int64 = -1
		switch b := body.(type) {
		case nil:
		case *multipartBody:
			rd, ctype, length = provider.UploadReader(ctx, bytes.NewReader(b.data)), b.ctype, int64(len(b.data))
		default:
			data, err := json.Marshal(b)
			if err != nil {
				return err
			}
			rd, ctype, length = bytes.NewReader(data), "application/json", int64(len(data))
		}
		req, err := http.NewRequestWithContext(ctx, method, u, rd)
		if err != nil {
			return err
		}
		if length >= 0 {
			req.ContentLength = length
		}
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		req.Header.Set("Authorization", a.authorization())
		if a.bot {
			req.Header.Set("User-Agent", "DiscordBot (https://github.com/SelfHold/parley, 1)")
		} else {
			req.Header.Set("User-Agent", webUserAgent)
		}
		resp, err := a.http.Do(req)
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if err != nil {
			return err
		}
		switch {
		case resp.StatusCode == http.StatusTooManyRequests && try < maxRetries:
			var r struct {
				RetryAfter float64 `json:"retry_after"`
			}
			_ = json.Unmarshal(data, &r)
			wait := time.Duration(r.RetryAfter * float64(time.Second))
			if wait <= 0 {
				wait = time.Second
			}
			if wait > maxRetryFor {
				return &apiError{Status: resp.StatusCode, Message: "rate limited"}
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
			continue
		case resp.StatusCode == http.StatusUnauthorized:
			return fmt.Errorf("discord: %w", provider.ErrAuth)
		case resp.StatusCode >= 300:
			e := &apiError{Status: resp.StatusCode}
			_ = json.Unmarshal(data, e)
			return e
		}
		if out == nil || len(data) == 0 {
			return nil
		}
		return json.Unmarshal(data, out)
	}
}

func (a *api) get(ctx context.Context, path string, q url.Values, out any) error {
	return a.do(ctx, http.MethodGet, path, q, nil, out)
}

// --- Wire types ------------------------------------------------------------

type wUser struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	GlobalName string `json:"global_name"`
	Avatar     string `json:"avatar"`
	Bot        bool   `json:"bot"`
}

func (u wUser) displayName() string {
	if u.GlobalName != "" {
		return u.GlobalName
	}
	return u.Username
}

type wOverwrite struct {
	ID    string `json:"id"`
	Type  int    `json:"type"` // 0 role, 1 member
	Allow string `json:"allow"`
	Deny  string `json:"deny"`
}

type wChannel struct {
	ID            string       `json:"id"`
	Type          int          `json:"type"`
	GuildID       string       `json:"guild_id"`
	Name          string       `json:"name"`
	Topic         string       `json:"topic"`
	Position      int          `json:"position"`
	ParentID      string       `json:"parent_id"`
	LastMessageID string       `json:"last_message_id"`
	Icon          string       `json:"icon"`
	Recipients    []wUser      `json:"recipients"`
	Overwrites    []wOverwrite `json:"permission_overwrites"`
}

// Channel types (docs: Channel Object → Channel Types).
const (
	chanText         = 0
	chanDM           = 1
	chanVoice        = 2
	chanGroupDM      = 3
	chanCategory     = 4
	chanAnnouncement = 5
)

type wRole struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Permissions string `json:"permissions"`
}

type wEmbed struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

type wMember struct {
	User  *wUser   `json:"user"`
	Nick  string   `json:"nick"`
	Roles []string `json:"roles"`
}

type wGuild struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Icon        string     `json:"icon"`
	OwnerID     string     `json:"owner_id"`
	Roles       []wRole    `json:"roles"`
	Channels    []wChannel `json:"channels"`
	Members     []wMember  `json:"members"`
	Unavailable bool       `json:"unavailable"`
}

type wEmoji struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Animated bool   `json:"animated"`
}

type wReaction struct {
	Count int    `json:"count"`
	Me    bool   `json:"me"`
	Emoji wEmoji `json:"emoji"`
}

type wAttachment struct {
	ID          string  `json:"id"`
	Filename    string  `json:"filename"`
	ContentType string  `json:"content_type"`
	Size        int64   `json:"size"`
	URL         string  `json:"url"`
	ProxyURL    string  `json:"proxy_url"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	Duration    float64 `json:"duration_secs"`
}

type wSticker struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Format int    `json:"format_type"` // 1 PNG, 2 APNG, 3 Lottie, 4 GIF
}

type wReference struct {
	MessageID string `json:"message_id"`
	ChannelID string `json:"channel_id"`
	Type      int    `json:"type"` // 0 reply, 1 forward
}

type wSnapshot struct {
	Message struct {
		Content     string        `json:"content"`
		Attachments []wAttachment `json:"attachments"`
	} `json:"message"`
}

type wMessage struct {
	ID              string        `json:"id"`
	ChannelID       string        `json:"channel_id"`
	GuildID         string        `json:"guild_id"`
	Author          wUser         `json:"author"`
	Member          *wMember      `json:"member"`
	Content         string        `json:"content"`
	Timestamp       time.Time     `json:"timestamp"`
	EditedTimestamp *time.Time    `json:"edited_timestamp"`
	Type            int           `json:"type"`
	Flags           int           `json:"flags"`
	Mentions        []wUser       `json:"mentions"`
	MentionRoles    []string      `json:"mention_roles"`
	MentionEveryone bool          `json:"mention_everyone"`
	Attachments     []wAttachment `json:"attachments"`
	Stickers        []wSticker    `json:"sticker_items"`
	Reactions       []wReaction   `json:"reactions"`
	Reference       *wReference   `json:"message_reference"`
	Snapshots       []wSnapshot   `json:"message_snapshots"`
	Embeds          []wEmbed      `json:"embeds"`
}

// --- Calls -----------------------------------------------------------------

func (a *api) me(ctx context.Context) (wUser, error) {
	var u wUser
	err := a.get(ctx, "users/@me", nil, &u)
	return u, err
}

func (a *api) gatewayURL(ctx context.Context) (string, error) {
	var r struct {
		URL string `json:"url"`
	}
	if err := a.get(ctx, "gateway", nil, &r); err != nil {
		return "", err
	}
	if r.URL == "" {
		return "", fmt.Errorf("discord: no gateway address")
	}
	return r.URL, nil
}

func (a *api) dmChannels(ctx context.Context) ([]wChannel, error) {
	var cs []wChannel
	err := a.get(ctx, "users/@me/channels", nil, &cs)
	return cs, err
}

func (a *api) guilds(ctx context.Context) ([]wGuild, error) {
	var out []wGuild
	after := ""
	for range 10 { // 200 each; a user is in at most 200 (Nitro), a bot may be in more
		q := url.Values{"limit": {"200"}}
		if after != "" {
			q.Set("after", after)
		}
		var page []wGuild
		if err := a.get(ctx, "users/@me/guilds", q, &page); err != nil {
			return nil, err
		}
		out = append(out, page...)
		if len(page) < 200 {
			break
		}
		after = page[len(page)-1].ID
	}
	return out, nil
}

func (a *api) guild(ctx context.Context, id string) (wGuild, error) {
	var g wGuild
	err := a.get(ctx, "guilds/"+id, nil, &g)
	return g, err
}

func (a *api) guildChannels(ctx context.Context, id string) ([]wChannel, error) {
	var cs []wChannel
	err := a.get(ctx, "guilds/"+id+"/channels", nil, &cs)
	return cs, err
}

// selfMember is the account's member object in a guild: a user asks for
// its own (users/@me/guilds/{id}/member), a bot reads itself as a member.
func (a *api) selfMember(ctx context.Context, guildID, selfID string) (wMember, error) {
	var m wMember
	path := "users/@me/guilds/" + guildID + "/member"
	if a.bot {
		path = "guilds/" + guildID + "/members/" + selfID
	}
	err := a.get(ctx, path, nil, &m)
	return m, err
}

func (a *api) channel(ctx context.Context, id string) (wChannel, error) {
	var c wChannel
	err := a.get(ctx, "channels/"+id, nil, &c)
	return c, err
}

func (a *api) messages(ctx context.Context, channelID, before string, limit int) ([]wMessage, error) {
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	if before != "" {
		q.Set("before", before)
	}
	var ms []wMessage
	err := a.get(ctx, "channels/"+channelID+"/messages", q, &ms)
	return ms, err
}

func (a *api) message(ctx context.Context, channelID, id string) (wMessage, error) {
	var m wMessage
	err := a.get(ctx, "channels/"+channelID+"/messages/"+id, nil, &m)
	return m, err
}

type sendBody struct {
	Content     string        `json:"content,omitempty"`
	Nonce       string        `json:"nonce,omitempty"`
	Reference   *wReference   `json:"message_reference,omitempty"`
	Attachments []wAttachment `json:"attachments,omitempty"`
}

func newSend(o model.Outgoing) sendBody {
	b := sendBody{Content: outText(o), Nonce: strconv.FormatInt(time.Now().UnixNano(), 10)}
	if len(b.Nonce) > 25 {
		b.Nonce = b.Nonce[len(b.Nonce)-25:]
	}
	if o.ReplyTo != "" {
		b.Reference = &wReference{MessageID: o.ReplyTo}
	}
	return b
}

func (a *api) send(ctx context.Context, channelID string, b sendBody) (wMessage, error) {
	var m wMessage
	err := a.do(ctx, http.MethodPost, "channels/"+channelID+"/messages", nil, b, &m)
	return m, err
}

type multipartBody struct {
	data  []byte
	ctype string
}

// sendFiles posts files with the message (one message, up to 10 files).
func (a *api) sendFiles(ctx context.Context, channelID string, b sendBody, files []model.OutFile) (wMessage, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for i, f := range files {
		b.Attachments = append(b.Attachments, wAttachment{ID: strconv.Itoa(i), Filename: f.Name})
	}
	payload, err := json.Marshal(b)
	if err != nil {
		return wMessage{}, err
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="payload_json"`)
	h.Set("Content-Type", "application/json")
	pw, err := w.CreatePart(h)
	if err != nil {
		return wMessage{}, err
	}
	pw.Write(payload)
	for i, f := range files {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="files[%d]"; filename=%q`, i, f.Name))
		h.Set("Content-Type", f.MIME)
		pw, err := w.CreatePart(h)
		if err != nil {
			return wMessage{}, err
		}
		pw.Write(f.Data)
	}
	if err := w.Close(); err != nil {
		return wMessage{}, err
	}
	var m wMessage
	err = a.do(ctx, http.MethodPost, "channels/"+channelID+"/messages", nil, &multipartBody{data: buf.Bytes(), ctype: w.FormDataContentType()}, &m)
	return m, err
}

func (a *api) edit(ctx context.Context, channelID, id, content string) (wMessage, error) {
	var m wMessage
	err := a.do(ctx, http.MethodPatch, "channels/"+channelID+"/messages/"+id, nil, map[string]string{"content": content}, &m)
	return m, err
}

func (a *api) deleteMessage(ctx context.Context, channelID, id string) error {
	return a.do(ctx, http.MethodDelete, "channels/"+channelID+"/messages/"+id, nil, nil, nil)
}

// react adds (on) or removes the account's reaction; emoji is the API's
// form: the unicode emoji, or name:id of a custom one.
func (a *api) react(ctx context.Context, channelID, id, emoji string, on bool) error {
	method := http.MethodPut
	if !on {
		method = http.MethodDelete
	}
	return a.do(ctx, method, "channels/"+channelID+"/messages/"+id+"/reactions/"+url.PathEscape(emoji)+"/@me", nil, nil, nil)
}

func (a *api) openDM(ctx context.Context, userID string) (wChannel, error) {
	var c wChannel
	err := a.do(ctx, http.MethodPost, "users/@me/channels", nil, map[string]string{"recipient_id": userID}, &c)
	return c, err
}

func (a *api) searchMembers(ctx context.Context, guildID, query string, limit int) ([]wMember, error) {
	var ms []wMember
	err := a.get(ctx, "guilds/"+guildID+"/members/search", url.Values{"query": {query}, "limit": {strconv.Itoa(limit)}}, &ms)
	return ms, err
}

// ack marks a channel read up to a message. UNVERIFIED: the web client's
// endpoint (user accounts only); it takes {"token": null}.
func (a *api) ack(ctx context.Context, channelID, id string) error {
	return a.do(ctx, http.MethodPost, "channels/"+channelID+"/messages/"+id+"/ack", nil, map[string]any{"token": nil}, nil)
}

// isGone tells a 404 or a 403 (no longer allowed) answer.
func isGone(err error) bool {
	if ae, ok := err.(*apiError); ok {
		return ae.Status == http.StatusNotFound || ae.Status == http.StatusForbidden
	}
	return false
}
