// Package discord is the Discord provider. An account signs in either with
// the token of the Discord web client (a user account: direct messages,
// group DMs and the servers the user is in) or with a bot token (an
// official bot: the servers it was added to and the DMs people send it).
// Both use Discord's REST API (v10) and the gateway websocket for live
// events. What only a user account sees (read states, mute settings, the
// READY of a user session) is not documented by Discord: see wire.go.
//
// Chat ids are Discord channel ids; message ids are message snowflakes.
// Each server is a chat folder whose id is the server (guild) id.
package discord

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/SelfHold/parley/core/provider"
)

// Type is the provider type.
const Type = "discord"

const (
	methodUser = "token"
	methodBot  = "bot"
)

const (
	keyMethod = "method"
	keyToken  = "token"
	keyUserID = "user_id"
)

// Provider is the Discord provider. APIURL is the REST base and CDNURL the
// host of avatars and emoji; tests point them at a local server.
type Provider struct {
	APIURL string
	CDNURL string
}

// New returns the provider.
func New() *Provider {
	return &Provider{APIURL: "https://discord.com/api/v10/", CDNURL: "https://cdn.discordapp.com/"}
}

func (*Provider) Info() provider.Info {
	return provider.Info{
		Type: Type, Name: "Discord",
		Methods: []provider.AuthMethod{
			{ID: methodUser, Name: "Browser session", Description: "Your own account, with the token of the Discord web client; unofficial"},
			{ID: methodBot, Name: "Bot", Description: "A bot of your own application: the servers it was added to"},
		},
		Caps: []provider.Capability{provider.CapMessages},
	}
}

func (p *Provider) api(params map[string]string, hc *http.Client) *api {
	return &api{base: p.APIURL, token: params[keyToken], bot: params[keyMethod] == methodBot, http: hc}
}

func (p *Provider) Login(_ context.Context, method string, acct *provider.Account, env provider.Env) (provider.Login, error) {
	hc := env.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	switch method {
	case methodUser, "":
		method = methodUser
	case methodBot:
	default:
		return nil, fmt.Errorf("discord: unknown sign-in method %q", method)
	}
	l := &login{p: p, http: hc, method: method}
	if acct != nil {
		l.login = acct.Login
	}
	return l, nil
}

type login struct {
	p      *Provider
	http   *http.Client
	method string
	login  string // a re-login must sign in as this user
}

// webScript reads the web client's token. UNVERIFIED: the client keeps it
// in localStorage under "token" (a JSON string) and hides localStorage from
// its own window, so it is read through a fresh iframe's.
const webScript = `(function () {
  try {
    var f = document.createElement("iframe");
    f.style.display = "none";
    document.body.appendChild(f);
    var t = f.contentWindow.localStorage.getItem("token");
    f.remove();
    if (!t) return null;
    t = JSON.parse(t);
    if (typeof t !== "string" || t.length < 20) return null;
    return JSON.stringify({ token: t });
  } catch (e) {
    return null;
  }
})()`

// webUserAgent is a desktop browser's: on a phone's, Discord offers its app
// instead of the web client.
const webUserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"

func (l *login) step(errMsg string) provider.Step {
	if l.method == methodBot {
		return provider.Step{
			Title: "Discord — bot",
			Message: "Create an application at discord.com/developers/applications, add a bot and copy its token " +
				"(Bot → Reset Token). Turn on Message Content Intent on the same page, then invite the bot to your " +
				"servers (OAuth2 → URL Generator, scope \"bot\").",
			Error:  errMsg,
			Fields: []provider.Field{{Key: "token", Label: "Bot token", Secret: true}},
		}
	}
	return provider.Step{
		Title: "Discord — browser session",
		Message: "Sign in on Discord's page, or sign in at discord.com/app in a browser, open the developer tools → " +
			"Network, pick any request to discord.com/api and copy its Authorization header. " +
			"Discord does not allow third-party clients on user accounts and may block the account; use it at your own risk.",
		Error: errMsg,
		Web: &provider.WebSignIn{
			URL: "https://discord.com/login", UserAgent: webUserAgent, Script: webScript,
		},
		Fields: []provider.Field{{Key: "token", Label: "Token", Secret: true}},
	}
}

func (l *login) Next(ctx context.Context, values map[string]string) (provider.Step, error) {
	if values == nil {
		return l.step(""), nil
	}
	token := strings.TrimSpace(values["token"])
	token = strings.Trim(token, `"`)
	if l.method == methodBot {
		token = strings.TrimSpace(strings.TrimPrefix(token, "Bot "))
	}
	if token == "" {
		return l.step("Enter the token"), nil
	}
	params := map[string]string{keyMethod: l.method, keyToken: token}
	me, err := l.p.api(params, l.http).me(ctx)
	if errors.Is(err, provider.ErrAuth) {
		// A token of the other kind is refused too: say which it is.
		other := map[string]string{keyMethod: methodBot, keyToken: token}
		hint := "This is a bot token; choose Bot for it"
		if l.method == methodBot {
			other[keyMethod], hint = methodUser, "This is the token of a user account; choose Browser session for it"
		}
		if _, err := l.p.api(other, l.http).me(ctx); err == nil {
			return l.step(hint), nil
		}
		return l.step("Discord did not accept the token"), nil
	}
	if err != nil {
		return l.step(err.Error()), nil
	}
	if l.method == methodBot && !me.Bot {
		return l.step("This is the token of a user account; choose Browser session for it"), nil
	}
	if l.method == methodUser && me.Bot {
		return l.step("This is a bot token; choose Bot for it"), nil
	}
	if l.login != "" && me.ID != l.login {
		return l.step("This token belongs to another account"), nil
	}
	params[keyUserID] = me.ID
	name := me.displayName()
	if me.Bot {
		name += " (bot)"
	}
	return provider.Step{Done: true, Result: &provider.Credentials{Login: me.ID, Name: name, Params: params}}, nil
}

func (l *login) Close() {}
