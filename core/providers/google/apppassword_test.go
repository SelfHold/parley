package google

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/backend"
	"github.com/emersion/go-imap/backend/memory"
	"github.com/emersion/go-imap/server"

	"github.com/SelfHold/parley/core/provider"
	"github.com/SelfHold/parley/core/providers/mailru"
)

// gmailIMAP signs me@gmail.com in with the app password "abcdefghijklmnop".
type gmailIMAP struct{ *memory.Backend }

func (b gmailIMAP) Login(c *imap.ConnInfo, user, pass string) (backend.User, error) {
	if user != "me@gmail.com" || pass != "abcdefghijklmnop" {
		return nil, errors.New("bad credentials")
	}
	return b.Backend.Login(c, "username", "password")
}

// Signed in with an app password, the account is checked over IMAP and
// served by the mailru code.
func TestAppPassword(t *testing.T) {
	s := server.New(gmailIMAP{memory.New()})
	s.AllowInsecureAuth = true
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(ln)
	t.Cleanup(func() { s.Close() })

	p := New()
	p.Mail = &mailru.Provider{Plain: true}
	p.Servers = mailru.Servers{IMAP: ln.Addr().String(), SMTP: "127.0.0.1:1"}
	DefaultClientID = ""
	if m := p.Info().Methods; m[0].ID != methodAppPassword {
		t.Fatalf("without a built-in client the app password comes first: %+v", m)
	}
	ctx := context.Background()
	env := provider.Env{HTTP: http.DefaultClient}
	l, err := p.Login(ctx, methodAppPassword, &provider.Account{Login: "me@gmail.com"}, env)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	st, _ := l.Next(ctx, nil)
	if len(st.Fields) != 2 || st.Fields[0].Default != "me@gmail.com" {
		t.Fatalf("first step %+v", st)
	}
	if st, _ = l.Next(ctx, map[string]string{"email": "me@gmail.com", "password": "wrong"}); st.Done || st.Error == "" {
		t.Fatalf("a wrong password: %+v", st)
	}
	// Google shows the password in groups of four.
	st, err = l.Next(ctx, map[string]string{"email": " Me@Gmail.com ", "password": "abcd efgh ijkl mnop"})
	if err != nil || !st.Done {
		t.Fatalf("not signed in: %+v %v", st, err)
	}
	cr := st.Result
	if cr.Login != "me@gmail.com" || cr.Params["method"] != methodAppPassword || cr.Params["password"] != "abcdefghijklmnop" {
		t.Fatalf("credentials %+v", cr)
	}
	sess, err := p.Open(provider.Account{Login: cr.Login, Params: cr.Params}, env)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sess.(provider.Mailer); !ok {
		t.Fatalf("no mail in %T", sess)
	}
	if _, ok := sess.(*session); ok {
		t.Fatal("an app password account opened as an OAuth one")
	}
	if _, err := p.Login(ctx, "nope", nil, env); err == nil {
		t.Fatal("an unknown method must be refused")
	}
}
