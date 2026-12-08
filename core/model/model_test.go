package model

import "testing"

func TestQuotedText(t *testing.T) {
	for _, c := range []struct {
		o    Outgoing
		want string
	}{
		{Outgoing{Text: "hi"}, "hi"},
		{Outgoing{Text: "hi", Quote: "  \n "}, "hi"},
		{Outgoing{Text: "yes", Quote: "one\ntwo\n"}, "> one\n> two\nyes"},
	} {
		if got := c.o.QuotedText(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.o, got, c.want)
		}
	}
}

func TestMentionedText(t *testing.T) {
	text := "hi @Ann and @Bob <3"
	ms := []Mention{{Offset: 3, Length: 4, User: User{ID: "A"}}, {Offset: 12, Length: 4, User: User{ID: "B"}}, {Offset: 40, Length: 2}}
	got := MentionedText(text, ms, func(m Mention, span string) string { return "<" + m.User.ID + ":" + span + ">" }, func(s string) string { return "[" + s + "]" })
	if want := "[hi ]<A:@Ann>[ and ]<B:@Bob>[ <3]"; got != want {
		t.Fatalf("%q", got)
	}
}

func TestMatchUser(t *testing.T) {
	u := User{Name: "Анна Петрова", Username: "anna_p"}
	for q, want := range map[string]bool{"": true, "ann": true, "АН": true, "пет": true, "x": false, "анна п": true} {
		if MatchUser(u, q) != want {
			t.Errorf("%q: %v", q, !want)
		}
	}
}

func TestPollMerge(t *testing.T) {
	cur := Poll{Question: "Q", Quiz: true, Options: []PollOption{{ID: "a", Text: "A", Chosen: true}, {ID: "b", Text: "B"}}}
	// Results only, without the account's choice: texts and Chosen stay.
	got := cur.Merge(Poll{Min: true, Voters: 3, Options: []PollOption{{ID: "a", Votes: 1}, {ID: "b", Votes: 2, Correct: true}}})
	if got.Question != "Q" || !got.Quiz || got.Voters != 3 || got.Min || len(got.Options) != 2 {
		t.Fatalf("merged: %+v", got)
	}
	if a, b := got.Options[0], got.Options[1]; a != (PollOption{ID: "a", Text: "A", Votes: 1, Chosen: true}) || b != (PollOption{ID: "b", Text: "B", Votes: 2, Correct: true}) {
		t.Fatalf("options: %+v", got.Options)
	}
	// Full results replace the choice.
	got = got.Merge(Poll{Voters: 3, Options: []PollOption{{ID: "a", Votes: 1}, {ID: "b", Votes: 2, Chosen: true}}})
	if got.Options[0].Chosen || !got.Options[1].Chosen || got.Options[1].Text != "B" {
		t.Fatalf("choice: %+v", got.Options)
	}
	// A whole poll replaces everything.
	if got = got.Merge(Poll{Question: "R", Closed: true}); got.Question != "R" || !got.Closed || len(got.Options) != 0 {
		t.Fatalf("whole: %+v", got)
	}
}
