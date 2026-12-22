package discord

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/provider"
)

// --- A fake Discord ----------------------------------------------------------

type fakeDiscord struct {
	t   *testing.T
	srv *httptest.Server

	token string // the Authorization header it accepts
	bot   bool

	mu       sync.Mutex
	requests []string          // "METHOD path" of every REST call
	bodies   map[string][]byte // last body by "METHOD path"
	expired  bool              // attachment addresses answer 404 until a message is read again
	identify chan map[string]any
	resume   chan map[string]any
	push     chan any // frames the gateway sends
	conns    int
	ready    func() any // the READY of an identify
	closeAs  websocket.StatusCode
}

func newFake(t *testing.T, bot bool) *fakeDiscord {
	f := &fakeDiscord{
		t: t, bot: bot, token: "user-token-123456789012345", bodies: map[string][]byte{},
		identify: make(chan map[string]any, 4), resume: make(chan map[string]any, 4), push: make(chan any, 16),
	}
	if bot {
		f.token = "Bot bot-token-12345678901234"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v10/", f.rest)
	mux.HandleFunc("/gw", f.gateway)
	mux.HandleFunc("/avatars/", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "PNG") })
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		expired := f.expired && r.URL.Query().Get("v") != "2"
		f.mu.Unlock()
		if expired {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		io.WriteString(w, "PNG:"+r.URL.Path+"?"+r.URL.RawQuery)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeDiscord) provider() *Provider {
	return &Provider{APIURL: f.srv.URL + "/api/v10/", CDNURL: f.srv.URL + "/"}
}

func (f *fakeDiscord) params() map[string]string {
	if f.bot {
		return map[string]string{keyMethod: methodBot, keyToken: strings.TrimPrefix(f.token, "Bot "), keyUserID: "900"}
	}
	return map[string]string{keyMethod: methodUser, keyToken: f.token, keyUserID: "100"}
}

func (f *fakeDiscord) open(t *testing.T) *session {
	s, err := f.provider().Open(provider.Account{ID: "a1", Login: "100", Params: f.params()}, provider.Env{HTTP: f.srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	return s.(*session)
}

func (f *fakeDiscord) called(req string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.requests {
		if r == req {
			return true
		}
	}
	return false
}

func (f *fakeDiscord) body(req string) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bodies[req]
}

func (f *fakeDiscord) fileURL(name string) string { return f.srv.URL + "/files/" + name }

func user(id, name string) map[string]any {
	return map[string]any{"id": id, "username": strings.ToLower(name), "global_name": name, "avatar": "av" + id}
}

func (f *fakeDiscord) msg(id, channel, author, content string) map[string]any {
	return map[string]any{
		"id": id, "channel_id": channel, "author": user(author, map[string]string{"100": "Me", "200": "Ann", "300": "Bob", "900": "Botty"}[author]),
		"content": content, "timestamp": snowflakeTime(id).UTC().Format(time.RFC3339Nano), "type": 0,
	}
}

func (f *fakeDiscord) rest(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v10/")
	key := r.Method + " " + path
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, key)
	f.bodies[key] = body
	f.mu.Unlock()
	if r.Header.Get("Authorization") != f.token {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"message":"401: Unauthorized","code":0}`)
		return
	}
	reply := func(v any) { json.NewEncoder(w).Encode(v) }
	selfID := "100"
	if f.bot {
		selfID = "900"
	}
	switch {
	case key == "GET users/@me":
		u := user(selfID, "Me")
		u["bot"] = f.bot
		reply(u)
	case key == "GET gateway":
		reply(map[string]string{"url": "ws" + strings.TrimPrefix(f.srv.URL, "http") + "/gw"})
	case key == "GET users/@me/channels":
		reply([]any{map[string]any{"id": "10", "type": 1, "last_message_id": "1300", "recipients": []any{user("200", "Ann")}}})
	case key == "GET users/@me/guilds":
		reply([]any{map[string]any{"id": "50", "name": "Club"}})
	case key == "GET guilds/50":
		reply(guild50(false))
	case key == "GET guilds/50/channels":
		reply(guild50(true)["channels"])
	case key == "GET users/@me/guilds/50/member", key == "GET guilds/50/members/900":
		reply(map[string]any{"roles": []string{"51"}})
	case key == "GET channels/10/messages":
		if r.URL.Query().Get("before") == "" {
			m := f.msg("1300", "10", "200", "hi <@100> **bold**")
			m["mentions"] = []any{user("100", "Me")}
			reply([]any{m, f.msg("1200", "10", "100", "hello")})
			return
		}
		reply([]any{})
	case key == "GET channels/10/messages/1300":
		m := f.msg("1300", "10", "200", "pic")
		v := "1"
		f.mu.Lock()
		if f.expired {
			v = "2"
		}
		f.mu.Unlock()
		m["attachments"] = []any{map[string]any{
			"id": "7", "filename": "a.png", "content_type": "image/png", "size": 4, "width": 800, "height": 400,
			"url": f.fileURL("a.png?v=" + v), "proxy_url": f.fileURL("p/a.png?v=" + v),
		}}
		m["reactions"] = []any{
			map[string]any{"count": 2, "me": true, "emoji": map[string]any{"name": "👍"}},
			map[string]any{"count": 1, "emoji": map[string]any{"id": "77", "name": "party"}},
		}
		reply(m)
	case key == "POST channels/10/messages":
		m := f.msg("1400", "10", selfID, "")
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			m["attachments"] = []any{map[string]any{"id": "8", "filename": "x.txt", "url": f.fileURL("x.txt")}}
		} else {
			var b sendBody
			json.Unmarshal(body, &b)
			m["content"] = b.Content
		}
		reply(m)
	case key == "PATCH channels/10/messages/1300":
		var b map[string]string
		json.Unmarshal(body, &b)
		m := f.msg("1300", "10", selfID, b["content"])
		m["edited_timestamp"] = time.Now().UTC().Format(time.RFC3339)
		reply(m)
	case key == "DELETE channels/10/messages/1300", key == "POST channels/10/messages/1300/ack",
		strings.HasPrefix(key, "PUT channels/10/messages/1300/reactions/"), strings.HasPrefix(key, "DELETE channels/10/messages/1300/reactions/"):
		w.WriteHeader(http.StatusNoContent)
	case key == "DELETE channels/10/messages/1301":
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"message":"Unknown Message","code":10008}`)
	case key == "GET channels/70":
		reply(map[string]any{"id": "70", "type": 11, "guild_id": "50", "name": "a thread"})
	case key == "GET channels/80":
		reply(map[string]any{"id": "80", "type": 1, "recipients": []any{user("300", "Bob")}})
	case key == "POST users/@me/channels":
		reply(map[string]any{"id": "81", "type": 1, "recipients": []any{user("300", "Bob")}})
	case key == "GET guilds/50/members/search":
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"message":"Missing Access","code":50001}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"message":"Unknown","code":0}`)
	}
}

// guild50 is a server with a public channel, a read-only announcement
// channel, a channel only role 52 sees, a voice channel and a category.
func guild50(withChannels bool) map[string]any {
	g := map[string]any{
		"id": "50", "name": "Club", "icon": "ic", "owner_id": "1",
		"roles": []any{
			map[string]any{"id": "50", "name": "@everyone", "permissions": "68608"}, // view, send, history
			map[string]any{"id": "51", "name": "Members", "permissions": "0"},
		},
	}
	if withChannels {
		g["channels"] = []any{
			map[string]any{"id": "60", "type": 0, "guild_id": "50", "name": "general", "last_message_id": "1500"},
			map[string]any{"id": "61", "type": 5, "guild_id": "50", "name": "news", "last_message_id": "1100",
				"permission_overwrites": []any{map[string]any{"id": "50", "type": 0, "allow": "0", "deny": "2048"}}},
			map[string]any{"id": "62", "type": 0, "guild_id": "50", "name": "secret",
				"permission_overwrites": []any{map[string]any{"id": "50", "type": 0, "allow": "0", "deny": "1024"},
					map[string]any{"id": "52", "type": 0, "allow": "1024", "deny": "0"}}},
			map[string]any{"id": "63", "type": 2, "guild_id": "50", "name": "Voice"},
			map[string]any{"id": "64", "type": 4, "guild_id": "50", "name": "Text"},
		}
	}
	return g
}

func (f *fakeDiscord) gateway(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := r.Context()
	f.mu.Lock()
	f.conns++
	closeAs := f.closeAs
	f.mu.Unlock()
	send := func(v any) error {
		data, _ := json.Marshal(v)
		return c.Write(ctx, websocket.MessageText, data)
	}
	send(map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 100}})
	seq := 0
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case v := <-f.push:
				if fr, ok := v.(map[string]any); ok && fr["op"] == 0 {
					seq++
					fr["s"] = seq
				}
				if send(v) != nil {
					return
				}
			}
		}
	}()
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		var fr struct {
			Op int            `json:"op"`
			D  map[string]any `json:"d"`
		}
		json.Unmarshal(data, &fr)
		switch fr.Op {
		case 1:
			send(map[string]any{"op": 11})
		case 2:
			if closeAs != 0 {
				c.Close(closeAs, "no")
				return
			}
			f.identify <- fr.D
			f.push <- map[string]any{"op": 0, "t": "READY", "d": f.ready()}
		case 6:
			f.resume <- fr.D
			f.push <- map[string]any{"op": 0, "t": "RESUMED", "d": map[string]any{}}
		}
	}
}

// userReady is a user account's READY: the DM, the server with its
// channels, read states (in the {"entries"} form) and mutes.
func userReady(f *fakeDiscord) func() any {
	return func() any {
		g := guild50(true)
		return map[string]any{
			"session_id": "sess1", "resume_gateway_url": "ws" + strings.TrimPrefix(f.srv.URL, "http") + "/gw",
			"user":             user("100", "Me"),
			"private_channels": []any{map[string]any{"id": "10", "type": 1, "last_message_id": "1300", "recipients": []any{user("200", "Ann")}}},
			"guilds":           []any{g},
			"merged_members":   [][]any{{map[string]any{"user_id": "100", "roles": []string{"51"}}}},
			"read_state": map[string]any{"entries": []any{
				map[string]any{"id": "10", "last_message_id": "1200", "mention_count": 3},
				map[string]any{"id": "60", "last_message_id": 1500},
				map[string]any{"id": "61", "last_message_id": "1000"},
			}},
			"user_guild_settings": []any{map[string]any{"guild_id": "50", "muted": false,
				"channel_overrides": []any{map[string]any{"channel_id": "61", "muted": true}}}},
		}
	}
}

type sink struct {
	mu        sync.Mutex
	events    []model.Event
	connected chan model.User
}

func newSink() *sink { return &sink{connected: make(chan model.User, 4)} }

func (s *sink) Emit(ev model.Event) {
	s.mu.Lock()
	s.events = append(s.events, ev)
	s.mu.Unlock()
}
func (s *sink) Connected(u model.User)             { s.connected <- u }
func (s *sink) SaveParams(map[string]string) error { return nil }

func (s *sink) wait(t *testing.T, kind model.EventKind, ok func(model.Event) bool) model.Event {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		for _, ev := range s.events {
			if ev.Kind == kind && (ok == nil || ok(ev)) {
				s.mu.Unlock()
				return ev
			}
		}
		s.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no event %v", kind)
	return model.Event{}
}

func waitConnected(t *testing.T, s *sink) model.User {
	t.Helper()
	select {
	case u := <-s.connected:
		return u
	case <-time.After(5 * time.Second):
		t.Fatal("not connected")
		return model.User{}
	}
}

func run(t *testing.T, s *session, sk *sink) (cancel func(), done chan error) {
	ctx, cancel := context.WithCancel(context.Background())
	done = make(chan error, 1)
	go func() { done <- s.Run(ctx, sk) }()
	t.Cleanup(cancel)
	return cancel, done
}

func chatByID(cs []model.Chat, id string) (model.Chat, bool) {
	for _, c := range cs {
		if c.ID == id {
			return c, true
		}
	}
	return model.Chat{}, false
}

// --- Tests -------------------------------------------------------------------

func TestLogin(t *testing.T) {
	f := newFake(t, false)
	p := f.provider()
	env := provider.Env{HTTP: f.srv.Client()}
	l, err := p.Login(context.Background(), methodUser, nil, env)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := l.Next(context.Background(), nil)
	if len(st.Fields) != 1 || st.Fields[0].Key != "token" || st.Web == nil || st.Web.Script == "" {
		t.Fatalf("first step: %+v", st)
	}
	st, _ = l.Next(context.Background(), map[string]string{"token": "wrong"})
	if st.Done || st.Error == "" {
		t.Fatalf("a wrong token: %+v", st)
	}
	if strings.Contains(st.Error, "wrong") {
		t.Fatal("the error repeats the token")
	}
	st, err = l.Next(context.Background(), map[string]string{"token": ` "` + f.token + `" `})
	if err != nil || !st.Done {
		t.Fatalf("%+v %v", st, err)
	}
	r := st.Result
	if r.Login != "100" || r.Name != "Me" || r.Params[keyToken] != f.token || r.Params[keyMethod] != methodUser {
		t.Fatalf("%+v", r)
	}
	// A user token is no bot.
	l, _ = p.Login(context.Background(), methodBot, nil, env)
	st, _ = l.Next(context.Background(), map[string]string{"token": f.token})
	if st.Done || !strings.Contains(st.Error, "user account") || !strings.Contains(st.Error, "Browser session") {
		t.Fatalf("%+v", st)
	}
	// A re-login keeps the account.
	l, _ = p.Login(context.Background(), methodUser, &provider.Account{Login: "999"}, env)
	st, _ = l.Next(context.Background(), map[string]string{"token": f.token})
	if st.Done || !strings.Contains(st.Error, "another account") {
		t.Fatalf("%+v", st)
	}
	if _, err := p.Login(context.Background(), "oauth", nil, env); err == nil {
		t.Fatal("unknown method accepted")
	}
}

func TestBotLogin(t *testing.T) {
	f := newFake(t, true)
	l, _ := f.provider().Login(context.Background(), methodBot, nil, provider.Env{HTTP: f.srv.Client()})
	st, err := l.Next(context.Background(), map[string]string{"token": f.token}) // pasted with "Bot "
	if err != nil || !st.Done {
		t.Fatalf("%+v %v", st, err)
	}
	if st.Result.Login != "900" || st.Result.Name != "Me (bot)" || st.Result.Params[keyToken] != "bot-token-12345678901234" {
		t.Fatalf("%+v", st.Result)
	}
}

// wire turns a test map into a wire type.
func wire[T any](t *testing.T, v any) T {
	t.Helper()
	data, _ := json.Marshal(v)
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestText(t *testing.T) {
	f := newFake(t, false)
	s := f.open(t)
	s.st.setGuild(wire[wGuild](t, guild50(true)), "100")
	s.st.guilds["50"].roleNames["52"] = "mods"
	m := wire[wMessage](t, f.msg("1", "60", "200",
		"hey <@!100> and <@300>, see <#60> <@&52> <:party:77> <t:0:R> </ping:5> **bold** ||boo|| `<@100>`"))
	m.GuildID = "50"
	m.Mentions = []wUser{wire[wUser](t, user("100", "Me"))}
	msg := s.message(m)
	want := "hey @Me and @300, see #general @mods :party: " + time.Unix(0, 0).Local().Format("2006-01-02 15:04") + " /ping bold boo <@100>"
	if msg.Text != want {
		t.Fatalf("%q\n%q", msg.Text, want)
	}
	if !msg.Mentioned || msg.Outgoing || msg.Sender.Name != "Ann" || msg.Sender.Avatar != f.srv.URL+"/avatars/200/av200.png?size=128" {
		t.Fatalf("%+v", msg)
	}
	kinds := map[model.SpanKind]bool{}
	for _, sp := range msg.Format {
		kinds[sp.Kind] = true
	}
	if !kinds[model.SpanBold] || !kinds[model.SpanSpoiler] || !kinds[model.SpanCode] {
		t.Fatalf("spans %+v", msg.Format)
	}
	// A role of the account's is a mention; an everyone ping too.
	m = wire[wMessage](t, f.msg("2", "60", "200", "<@&51>"))
	m.GuildID, m.MentionRoles = "50", []string{"51"}
	if s.st.guilds["50"].selfRoles = []string{"51"}; !s.message(m).Mentioned {
		t.Fatal("role mention")
	}
	// Service messages and replies.
	m = wire[wMessage](t, f.msg("3", "60", "200", ""))
	m.Type = 7
	if msg := s.message(m); !msg.Service || msg.Text != "Ann joined the server" {
		t.Fatalf("%+v", msg)
	}
	m = wire[wMessage](t, f.msg("4", "60", "200", "yes"))
	m.Type, m.Reference = 19, &wReference{MessageID: "3"}
	if msg := s.message(m); msg.ReplyTo != "3" || msg.Service {
		t.Fatalf("%+v", msg)
	}
	m = wire[wMessage](t, f.msg("5", "60", "200", ""))
	m.Reference = &wReference{Type: 1, MessageID: "9"}
	m.Snapshots = []wSnapshot{{}}
	m.Snapshots[0].Message.Content = "fwd"
	if msg := s.message(m); !msg.Forwarded || msg.Text != "fwd" {
		t.Fatalf("%+v", msg)
	}

	out := outText(model.Outgoing{
		Text: "hi Bob **x**", Quote: "a\nb",
		Mentions: []model.Mention{{Offset: 3, Length: 3, User: model.User{ID: "300"}}},
	})
	if out != "> a\n> b\nhi <@300> **x**" {
		t.Fatalf("%q", out)
	}
}

func TestOrder(t *testing.T) {
	// Real snowflakes: the later last message comes first.
	cs := []model.Chat{{ID: "a", Updated: snowflakeTime("1100000000000000000")}, {ID: "b", Updated: snowflakeTime("1200000000000000000")}}
	sortChats(cs)
	if cs[0].ID != "b" || cs[0].Updated.Year() < 2023 {
		t.Fatal(cs)
	}
	if !newer("1200000000000000000", "999999999999999999") || newer("5", "5") {
		t.Fatal("newer")
	}
}

func TestPermissions(t *testing.T) {
	g := newGuild(wire[wGuild](t, guild50(true)))
	g.rolesKnown, g.selfRoles = true, []string{"51"}
	if !g.visible(g.channels["60"], "100") || g.visible(g.channels["62"], "100") {
		t.Fatal("view")
	}
	if g.perms(g.channels["61"], "100")&permSend != 0 {
		t.Fatal("news is read-only")
	}
	g.selfRoles = []string{"52"}
	if !g.visible(g.channels["62"], "100") {
		t.Fatal("a role's overwrite")
	}
	g.selfRoles = nil
	g.channels["62"].Overwrites = append(g.channels["62"].Overwrites, wOverwrite{ID: "100", Type: 1, Allow: "1024"})
	if !g.visible(g.channels["62"], "100") {
		t.Fatal("a member's overwrite")
	}
	g.owner = "100"
	if g.perms(g.channels["61"], "100")&permSend == 0 {
		t.Fatal("the owner may do anything")
	}
}

func TestUserGateway(t *testing.T) {
	f := newFake(t, false)
	f.ready = userReady(f)
	s := f.open(t)
	sk := newSink()
	_, done := run(t, s, sk)
	id := <-f.identify
	if id["token"] != f.token || id["intents"] != nil {
		t.Fatalf("identify %v", id)
	}
	if self := waitConnected(t, sk); self.ID != "100" || self.Name != "Me" {
		t.Fatal(self)
	}
	chats, err := s.Chats(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 3 {
		t.Fatalf("chats %+v", chats)
	}
	gen, _ := chatByID(chats, "60")
	if gen.Title != "#general · Club" || gen.Unread != 0 || gen.Folders[0] != "50" {
		t.Fatalf("general %+v", gen)
	}
	dm, _ := chatByID(chats, "10")
	if dm.Kind != model.ChatDirect || dm.Title != "Ann" || dm.Unread != 3 {
		t.Fatalf("dm %+v", dm)
	}
	news, _ := chatByID(chats, "61")
	if news.Kind != model.ChatChannel || news.Access != model.AccessRead || !news.Muted || news.Unread != 1 {
		t.Fatalf("news %+v", news)
	}
	if _, ok := chatByID(chats, "62"); ok {
		t.Fatal("a hidden channel is listed")
	}
	folders, _ := s.ChatFolders(context.Background())
	if len(folders) != 1 || folders[0].ID != "50" || folders[0].Title != "Club" {
		t.Fatalf("%+v", folders)
	}

	// A message that mentions us, in a channel that is known.
	m := f.msg("1600", "60", "200", "<@100> look")
	m["mentions"] = []any{user("100", "Me")}
	m["guild_id"] = "50"
	f.push <- map[string]any{"op": 0, "t": "MESSAGE_CREATE", "d": m}
	ev := sk.wait(t, model.EvMessageNew, nil)
	if ev.Message.ID != "1600" || !ev.Message.Mentioned || ev.Message.Text != "@Me look" || ev.Chat != nil {
		t.Fatalf("%+v", ev.Message)
	}
	// A thread's message is not a chat's.
	f.push <- map[string]any{"op": 0, "t": "MESSAGE_CREATE", "d": f.msg("1601", "70", "200", "in a thread")}
	// A DM with someone new.
	f.push <- map[string]any{"op": 0, "t": "MESSAGE_CREATE", "d": f.msg("1602", "80", "300", "hi")}
	ev = sk.wait(t, model.EvMessageNew, func(ev model.Event) bool { return ev.Message.ID == "1602" })
	if ev.Chat == nil || ev.Chat.Title != "Bob" || ev.Chat.Unread != -1 {
		t.Fatalf("%+v", ev.Chat)
	}
	f.push <- map[string]any{"op": 0, "t": "MESSAGE_ACK", "d": map[string]any{"channel_id": "10", "message_id": "1300"}}
	ev = sk.wait(t, model.EvRead, nil)
	if ev.Chat.ID != "10" || ev.Message.ID != "1300" {
		t.Fatalf("%+v", ev)
	}
	f.push <- map[string]any{"op": 0, "t": "TYPING_START", "d": map[string]any{"channel_id": "10", "user_id": "200"}}
	if ev = sk.wait(t, model.EvTyping, nil); ev.Message.Sender.Name != "Ann" {
		t.Fatalf("%+v", ev)
	}
	f.push <- map[string]any{"op": 0, "t": "PRESENCE_UPDATE", "d": map[string]any{"user": map[string]any{"id": "200"}, "status": "online"}}
	if ev = sk.wait(t, model.EvPresence, nil); ev.Chat.ID != "10" || !ev.Online {
		t.Fatalf("%+v", ev)
	}
	f.push <- map[string]any{"op": 0, "t": "MESSAGE_REACTION_ADD", "d": map[string]any{"channel_id": "10", "message_id": "1300"}}
	if ev = sk.wait(t, model.EvReactions, nil); len(ev.Message.Reactions) != 2 || ev.Message.Reactions[1].Emoji != ":party:" {
		t.Fatalf("%+v", ev.Message)
	}
	f.push <- map[string]any{"op": 0, "t": "CHANNEL_DELETE", "d": map[string]any{"id": "61", "guild_id": "50", "type": 5}}
	sk.wait(t, model.EvChatRemoved, func(ev model.Event) bool { return ev.Chat.ID == "61" })
	f.push <- map[string]any{"op": 0, "t": "MESSAGE_DELETE", "d": map[string]any{"id": "1600", "channel_id": "60"}}
	sk.wait(t, model.EvMessageDelete, nil)

	// The gateway asks to reconnect: the next Run resumes the session.
	f.push <- map[string]any{"op": 7}
	if err := <-done; err == nil || errors.Is(err, provider.ErrAuth) {
		t.Fatal(err)
	}
	_, done = run(t, s, sk)
	r := <-f.resume
	if r["session_id"] != "sess1" || r["seq"].(float64) < 8 {
		t.Fatalf("resume %v", r)
	}
	waitConnected(t, sk)
	if f.called("GET channels/70") != true || f.called("POST channels/70/messages") {
		t.Fatal("thread lookup")
	}
	_ = done
}

func TestBotGateway(t *testing.T) {
	f := newFake(t, true)
	f.ready = func() any {
		return map[string]any{
			"session_id": "b1", "resume_gateway_url": "ws" + strings.TrimPrefix(f.srv.URL, "http") + "/gw",
			"user": user("900", "Botty"), "guilds": []any{map[string]any{"id": "50", "unavailable": true}},
		}
	}
	s := f.open(t)
	sk := newSink()
	run(t, s, sk)
	id := <-f.identify
	if id["token"] != "bot-token-12345678901234" || id["intents"].(float64) != botIntents {
		t.Fatalf("identify %v", id)
	}
	waitConnected(t, sk)
	// The guild comes after READY; Chats waits for it.
	go func() {
		time.Sleep(100 * time.Millisecond)
		g := guild50(true)
		g["members"] = []any{map[string]any{"user": user("900", "Botty"), "roles": []string{"51"}}}
		f.push <- map[string]any{"op": 0, "t": "GUILD_CREATE", "d": g}
	}()
	chats, err := s.Chats(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 2 || chats[0].ID != "60" || chats[0].Unread != -1 {
		t.Fatalf("%+v", chats)
	}
	if f.called("GET users/@me/channels") || f.called("GET guilds/50/members/900") {
		t.Fatal("the gateway had it all")
	}
	if err := s.MarkRead(context.Background(), "60", ""); err != nil || f.called("POST channels/60/messages/1500/ack") {
		t.Fatal("a bot acked")
	}
}

func TestGatewayAuthFailed(t *testing.T) {
	f := newFake(t, false)
	f.closeAs = closeAuthFailed
	s := f.open(t)
	_, done := run(t, s, newSink())
	select {
	case err := <-done:
		if !errors.Is(err, provider.ErrAuth) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not end")
	}
	f.closeAs = closeDisallowedIntent
	_, done = run(t, f.open(t), newSink())
	if err := <-done; err == nil || !strings.Contains(err.Error(), "Message Content Intent") {
		t.Fatal(err)
	}
}

func TestGatewayHost(t *testing.T) {
	s := (&Provider{APIURL: "https://discord.com/api/v10/"})
	sess, _ := s.Open(provider.Account{Params: map[string]string{keyToken: "t"}}, provider.Env{})
	for addr, ok := range map[string]bool{
		"wss://gateway.discord.gg": true, "wss://gateway-us-east1-b.discord.gg": true,
		"ws://gateway.discord.gg": false, "wss://discord.gg.evil.example": false, "wss://evil.example": false,
	} {
		u, _ := url.Parse(addr)
		if sess.(*session).gatewayHost(u) != ok {
			t.Error(addr)
		}
	}
}

func TestRESTFallback(t *testing.T) {
	f := newFake(t, false)
	s := f.open(t) // no Run: the chats come over REST
	chats, err := s.Chats(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 3 {
		t.Fatalf("%+v", chats)
	}
	for _, c := range chats {
		if c.Unread != -1 {
			t.Fatalf("unread is not known over REST: %+v", c)
		}
	}
	if !f.called("GET users/@me/guilds/50/member") {
		t.Fatal("roles were not asked")
	}
}

func TestMessaging(t *testing.T) {
	f := newFake(t, false)
	s := f.open(t)
	ctx := context.Background()
	if _, err := s.Chats(ctx, 100); err != nil {
		t.Fatal(err)
	}
	msgs, more, err := s.History(ctx, "10", "", 2)
	if err != nil || !more || len(msgs) != 2 {
		t.Fatalf("%v %v %v", msgs, more, err)
	}
	if msgs[0].ID != "1300" || !msgs[0].Mentioned || msgs[0].Text != "hi @Me bold" || !msgs[1].Outgoing {
		t.Fatalf("%+v", msgs)
	}
	sent, err := s.Send(ctx, "10", model.Outgoing{Text: "hi Ann", ReplyTo: "1300",
		Mentions: []model.Mention{{Offset: 3, Length: 3, User: model.User{ID: "200"}}}})
	if err != nil || sent.ID != "1400" || !sent.Outgoing || sent.Text != "hi @Ann" {
		t.Fatalf("%+v %v", sent, err)
	}
	var b sendBody
	json.Unmarshal(f.body("POST channels/10/messages"), &b)
	if b.Content != "hi <@200>" || b.Reference == nil || b.Reference.MessageID != "1300" || b.Nonce == "" {
		t.Fatalf("%+v", b)
	}
	if err := s.MarkRead(ctx, "10", "1300"); err != nil || !f.called("POST channels/10/messages/1300/ack") {
		t.Fatal(err)
	}
	ed, err := s.Edit(ctx, "10", "1300", "fixed")
	if err != nil || ed.Text != "fixed" || ed.Edited.IsZero() {
		t.Fatalf("%+v %v", ed, err)
	}
	if err := s.Delete(ctx, "10", []string{"1300", "1301"}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "10", []string{"1300"}, false); err == nil {
		t.Fatal("deleted for me")
	}

	// Reactions: a custom emoji goes by name:id.
	got, err := s.Message(ctx, "10", "1300")
	if err != nil || len(got.Attachments) != 1 || got.Attachments[0].Kind != model.AttachImage {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := s.React(ctx, "10", "1300", ":party:", true); err != nil || !f.called("PUT channels/10/messages/1300/reactions/party:77/@me") {
		t.Fatal(err)
	}
	if rs, err := s.React(ctx, "10", "1300", "👍", false); err != nil || len(rs) != 2 || !rs[0].Mine {
		t.Fatal(rs, err)
	}

	// Files: the preview is scaled by the media proxy; an expired address
	// is looked up again.
	att := got.Attachments[0]
	data, _, err := s.Media(ctx, att.Thumb, 1<<20)
	if err != nil || !strings.Contains(string(data), "/files/p/a.png?v=1&format=webp&width=400&height=200") {
		t.Fatalf("%s %v", data, err)
	}
	f.mu.Lock()
	f.expired = true
	f.mu.Unlock()
	data, _, err = s.Media(ctx, att.Ref, 1<<20)
	if err != nil || !strings.Contains(string(data), "a.png?v=2") {
		t.Fatalf("%s %v", data, err)
	}
	if _, _, err := s.Media(ctx, att.Ref, 2); !errors.Is(err, provider.ErrTooLarge) {
		t.Fatal(err)
	}
	if _, _, err := s.Media(ctx, "https://evil.example/x.png", 1<<20); err == nil {
		t.Fatal("a foreign host was fetched")
	}
	if _, _, err := s.Media(ctx, got.Sender.Avatar, 1<<20); err != nil {
		t.Fatal(err)
	}

	out, err := s.SendFiles(ctx, "10", model.Outgoing{Text: "file", Files: []model.OutFile{{Name: "x.txt", MIME: "text/plain", Data: []byte("abc")}}})
	if err != nil || len(out) != 1 || len(out[0].Attachments) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	body := f.body("POST channels/10/messages")
	if !strings.Contains(string(body), `"content":"file"`) || !strings.Contains(string(body), "abc") {
		t.Fatalf("%s", body)
	}

	// Mentions: the server's search is refused to a user, so the people
	// who wrote lately are offered.
	s.History(ctx, "10", "", 2)
	us, err := s.Members(ctx, "60", "a", 10)
	if err != nil || len(us) != 0 {
		t.Fatal(us, err)
	}
	us, err = s.Members(ctx, "10", "an", 10)
	if err != nil || len(us) != 1 || us[0].ID != "200" {
		t.Fatal(us, err)
	}

	dm, err := s.DirectChat(ctx, "300")
	if err != nil || dm.ID != "81" || dm.Kind != model.ChatDirect || dm.Title != "Bob" {
		t.Fatalf("%+v %v", dm, err)
	}
	if dm, err := s.DirectChat(ctx, "200"); err != nil || dm.ID != "10" || f.called("POST users/@me/channels") && dm.ID != "10" {
		t.Fatalf("%+v %v", dm, err)
	}
}

func TestMultipartFiles(t *testing.T) {
	// Eleven files make two messages; the text goes with the first.
	f := newFake(t, false)
	s := f.open(t)
	var files []model.OutFile
	for range 11 {
		files = append(files, model.OutFile{Name: "f.txt", MIME: "text/plain", Data: []byte("x")})
	}
	out, err := s.SendFiles(context.Background(), "10", model.Outgoing{Text: "t", Files: files})
	if err != nil || len(out) != 2 {
		t.Fatal(out, err)
	}
	// The last body is the second message: one file, no text.
	body := f.body("POST channels/10/messages")
	_, params, _ := mime.ParseMediaType("multipart/form-data; boundary=" + strings.TrimPrefix(strings.SplitN(string(body), "\r\n", 2)[0], "--"))
	r := multipart.NewReader(strings.NewReader(string(body)), params["boundary"])
	parts := 0
	for {
		p, err := r.NextPart()
		if err != nil {
			break
		}
		data, _ := io.ReadAll(p)
		if p.FormName() == "payload_json" && strings.Contains(string(data), `"content"`) {
			t.Fatalf("text sent twice: %s", data)
		}
		parts++
	}
	if parts != 2 {
		t.Fatal(parts)
	}
}
