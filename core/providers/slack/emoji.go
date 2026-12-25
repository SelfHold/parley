package slack

import (
	"regexp"
	"strings"
)

// emojiNames maps Slack's emoji names to the emoji: the standard ones
// (emojiTable) and a few aliases Slack takes too. Custom emoji of a
// workspace have no character and stay ":name:".
var emojiNames = func() map[string]string {
	m := make(map[string]string, len(emojiTable)+1)
	for n, e := range emojiTable {
		m[n] = e
	}
	m["facepalm"] = "🤦"
	return m
}()

var emojiByChar = func() map[string]string {
	m := make(map[string]string, len(emojiNames))
	for name, e := range emojiNames {
		if old, ok := m[e]; !ok || len(name) < len(old) || (len(name) == len(old) && name < old) {
			m[e] = name
		}
	}
	m["👍"], m["👎"] = "+1", "-1"
	return m
}()

// skinTones are the modifiers of "name::skin-tone-N".
var skinTones = map[string]string{
	"skin-tone-2": "\U0001F3FB", "skin-tone-3": "\U0001F3FC", "skin-tone-4": "\U0001F3FD",
	"skin-tone-5": "\U0001F3FE", "skin-tone-6": "\U0001F3FF",
}

// emojiChar is the emoji of a name ("+1", "eyes::skin-tone-2"), or "".
func emojiChar(name string) string {
	base, mod, _ := strings.Cut(name, "::")
	e, ok := emojiNames[base]
	if !ok {
		return ""
	}
	if t, ok := skinTones[mod]; ok {
		// The tone follows the first character, in place of its
		// presentation selector.
		r := []rune(e)
		rest := r[1:]
		if len(rest) > 0 && rest[0] == '️' {
			rest = rest[1:]
		}
		e = string(r[0]) + t + string(rest)
	}
	return e
}

// emojiOf turns a reaction name ("+1", "eyes::skin-tone-2") into the emoji.
func emojiOf(name string) string {
	if e := emojiChar(name); e != "" {
		return e
	}
	return ":" + name + ":"
}

// emojiName is emojiOf the other way round.
func emojiName(emoji string) string {
	if n, ok := emojiByChar[emoji]; ok {
		return n
	}
	if n, ok := emojiByChar[emoji+"️"]; ok {
		return n
	}
	if n, ok := emojiByChar[strings.TrimSuffix(emoji, "️")]; ok {
		return n
	}
	return strings.Trim(emoji, ":")
}

// reShortcode is one ":name:" or ":name::skin-tone-N:" of a text.
var reShortcode = regexp.MustCompile(`:([a-z0-9_+'-]+(?:::skin-tone-[2-6])?):`)

// emojiText turns the emoji names of a text into the emoji, outside code
// (Slack shows code as written). Unknown names stay.
func emojiText(s string) string {
	if !strings.Contains(s, ":") {
		return s
	}
	var b strings.Builder
	for i, part := range strings.Split(s, "`") {
		if i > 0 {
			b.WriteByte('`')
		}
		if i%2 == 1 {
			b.WriteString(part)
			continue
		}
		b.WriteString(reShortcode.ReplaceAllStringFunc(part, func(m string) string {
			if e := emojiChar(m[1 : len(m)-1]); e != "" {
				return e
			}
			return m
		}))
	}
	return b.String()
}
