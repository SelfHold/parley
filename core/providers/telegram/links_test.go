package telegram

import "testing"

func TestParseLink(t *testing.T) {
	for _, c := range []struct {
		in   string
		want tgLink
		ok   bool
	}{
		{"tg://join?invite=c2upKlDxBKRhNDZi", tgLink{invite: "c2upKlDxBKRhNDZi"}, true},
		{"tg:join?invite=c2upKlDxBKRhNDZi", tgLink{invite: "c2upKlDxBKRhNDZi"}, true},
		{"tg://resolve?domain=durov&post=12", tgLink{name: "durov"}, true},
		{"tg://privatepost?channel=1234&post=5", tgLink{channel: 1234}, true},
		{"https://t.me/+c2upKlDxBKRhNDZi", tgLink{invite: "c2upKlDxBKRhNDZi"}, true},
		{"https://t.me/joinchat/c2upKlDxBKRhNDZi", tgLink{invite: "c2upKlDxBKRhNDZi"}, true},
		{"https://telegram.me/durov", tgLink{name: "durov"}, true},
		{"http://www.t.me/durov/42?single", tgLink{name: "durov"}, true},
		{"https://t.me/s/durov", tgLink{name: "durov"}, true},
		{"https://t.me/c/1234/56", tgLink{channel: 1234}, true},
		{"https://t.me/+79991234567", tgLink{}, false},     // a phone number
		{"https://t.me/addstickers/Pack", tgLink{}, false}, // a sticker set
		{"https://t.me/share/url?url=x", tgLink{}, false},
		{"https://t.me/", tgLink{}, false},
		{"https://t.me/ab", tgLink{}, false},
		{"https://example.com/durov", tgLink{}, false},
		{"tg://msg_url?url=x", tgLink{}, false},
		{"tg://join?invite=", tgLink{}, false},
		{"mailto:a@b.c", tgLink{}, false},
	} {
		got, ok := parseLink(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("%s: %+v %v, want %+v %v", c.in, got, ok, c.want, c.ok)
		}
	}
}
