package telegram

import (
	"testing"

	"github.com/gotd/td/tg"

	"github.com/SelfHold/parley/core/model"
)

func TestParseLink(t *testing.T) {
	for _, c := range []struct {
		in   string
		want tgLink
		ok   bool
	}{
		{"tg://join?invite=c2upKlDxBKRhNDZi", tgLink{invite: "c2upKlDxBKRhNDZi"}, true},
		{"tg:join?invite=c2upKlDxBKRhNDZi", tgLink{invite: "c2upKlDxBKRhNDZi"}, true},
		{"tg://resolve?domain=durov&post=12", tgLink{name: "durov", post: 12}, true},
		{"tg://privatepost?channel=1234&post=5", tgLink{channel: 1234, post: 5}, true},
		{"tg://user?id=777", tgLink{user: 777}, true},
		{"tg://user?id=x", tgLink{}, false},
		{"https://t.me/+c2upKlDxBKRhNDZi", tgLink{invite: "c2upKlDxBKRhNDZi"}, true},
		{"https://t.me/joinchat/c2upKlDxBKRhNDZi", tgLink{invite: "c2upKlDxBKRhNDZi"}, true},
		{"https://telegram.me/durov", tgLink{name: "durov"}, true},
		{"http://www.t.me/durov/42?single", tgLink{name: "durov", post: 42}, true},
		{"https://t.me/s/durov", tgLink{name: "durov"}, true},
		{"https://t.me/c/1234/56", tgLink{channel: 1234, post: 56}, true},
		{"https://t.me/c/1234/7/56", tgLink{channel: 1234, post: 56}, true}, // in a topic
		{"https://t.me/c/1234", tgLink{channel: 1234}, true},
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

func TestMentionSpans(t *testing.T) {
	// "Привет @durov и Ann": offsets in UTF-16.
	text := "Привет @durov и Ann"
	got := spansOf(text, []tg.MessageEntityClass{
		&tg.MessageEntityMention{Offset: 7, Length: 6},
		&tg.MessageEntityMentionName{Offset: 16, Length: 3, UserID: 42},
		&tg.MessageEntityMention{Offset: 0, Length: 2}, // not a name
	})
	want := []model.TextSpan{
		{Kind: model.SpanLink, Offset: 7, Length: 6, URL: "https://t.me/durov"},
		{Kind: model.SpanLink, Offset: 16, Length: 3, URL: "tg://user?id=42"},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("spans %+v, want %+v", got, want)
	}
}
