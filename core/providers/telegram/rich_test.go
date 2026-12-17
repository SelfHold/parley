package telegram

import (
	"testing"

	"github.com/gotd/td/tg"

	"github.com/SelfHold/parley/core/model"
)

func span(t *testing.T, text string, spans []model.TextSpan, k model.SpanKind, want string) model.TextSpan {
	t.Helper()
	for _, s := range spans {
		if s.Kind == k && utf16Slice(text, s.Offset, s.Length) == want {
			return s
		}
	}
	t.Fatalf("no span %v over %q in %q: %+v", k, want, text, spans)
	return model.TextSpan{}
}

func TestRichMessage(t *testing.T) {
	rm := tg.RichMessage{Blocks: []tg.PageBlockClass{
		&tg.PageBlockHeader{Text: &tg.TextPlain{Text: "ТЗ: этап"}},
		&tg.PageBlockOrderedList{Items: []tg.PageListOrderedItemClass{
			&tg.PageListOrderedItemBlocks{Blocks: []tg.PageBlockClass{
				&tg.PageBlockParagraph{Text: &tg.TextConcat{Texts: []tg.RichTextClass{
					&tg.TextPlain{Text: "Пропуск "},
					&tg.TextFixed{Text: &tg.TextPlain{Text: "rr_approve"}},
				}}},
				&tg.PageBlockList{Items: []tg.PageListItemClass{
					&tg.PageListItemText{Text: &tg.TextBold{Text: &tg.TextPlain{Text: "sub"}}},
					&tg.PageListItemText{Checkbox: true, Checked: true, Text: &tg.TextURL{Text: &tg.TextPlain{Text: "link"}, URL: "https://example.org"}},
				}},
			}},
			&tg.PageListOrderedItemText{Text: &tg.TextPlain{Text: "two"}},
		}},
		&tg.PageBlockPreformatted{Language: "go", Text: &tg.TextPlain{Text: "a\nb"}},
	}}
	text, spans, files := richText(rm, "u7", 3)
	want := "ТЗ: этап\n1. Пропуск rr_approve\n   • sub\n   • ☑ link\n2. two\na\nb"
	if text != want {
		t.Fatalf("text:\n%s\nwant:\n%s", text, want)
	}
	span(t, text, spans, model.SpanHeading, "ТЗ: этап")
	span(t, text, spans, model.SpanCode, "rr_approve")
	span(t, text, spans, model.SpanBold, "sub")
	if s := span(t, text, spans, model.SpanLink, "link"); s.URL != "https://example.org" {
		t.Fatalf("link: %+v", s)
	}
	if s := span(t, text, spans, model.SpanPre, "a\nb"); s.Lang != "go" {
		t.Fatalf("pre: %+v", s)
	}
	if len(files) != 0 {
		t.Fatalf("files: %+v", files)
	}
}

func TestRichMessageMedia(t *testing.T) {
	photo := &tg.Photo{ID: 11, Sizes: []tg.PhotoSizeClass{&tg.PhotoSize{Type: "x", W: 800, H: 600, Size: 5000}}}
	video := &tg.Document{ID: 12, MimeType: "video/mp4", Size: 9000, Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{W: 640, H: 360, Duration: 3}}}
	cap := func(s string) tg.PageCaption {
		return tg.PageCaption{Text: &tg.TextPlain{Text: s}, Credit: &tg.TextEmpty{}}
	}
	rm := tg.RichMessage{
		Photos:    []tg.PhotoClass{photo},
		Documents: []tg.DocumentClass{video},
		Blocks: []tg.PageBlockClass{
			&tg.PageBlockParagraph{Text: &tg.TextPlain{Text: "look"}},
			&tg.PageBlockPhoto{PhotoID: 11, Caption: cap("a cat")},
			&tg.PageBlockVideo{VideoID: 12, Caption: tg.PageCaption{Text: &tg.TextEmpty{}, Credit: &tg.TextEmpty{}}},
			&tg.PageBlockPhoto{PhotoID: 99, Caption: cap("gone")},
		},
	}
	text, _, files := richText(rm, "c9", 4)
	if want := "look\na cat\n[photo]\ngone"; text != want {
		t.Fatalf("text %q, want %q", text, want)
	}
	if len(files) != 2 || files[0].Kind != model.AttachImage || files[0].Ref != "rm:c9:4.11" || files[0].Thumb != "rt:c9:4.11" ||
		files[0].Width != 800 || files[1].Kind != model.AttachVideo || files[1].Ref != "rm:c9:4.12" {
		t.Fatalf("files: %+v", files)
	}
	if _, ok := richFile(rm, 11).(*tg.MessageMediaPhoto); !ok {
		t.Fatal("photo not found by id")
	}
	if _, ok := richFile(rm, 12).(*tg.MessageMediaDocument); !ok {
		t.Fatal("video not found by id")
	}
	if richFile(rm, 99) != nil {
		t.Fatal("missing file found")
	}
	// The message carries them after its own media.
	m := &tg.Message{ID: 4, PeerID: &tg.PeerChannel{ChannelID: 9}}
	m.SetRichMessage(rm)
	if got, _ := convertMessage(dir{}, m); len(got.Attachments) != 2 || got.Text != text {
		t.Fatalf("%+v", got)
	}
}

func TestConvertRichMessage(t *testing.T) {
	m := &tg.Message{ID: 1, PeerID: &tg.PeerUser{UserID: 7}}
	m.SetRichMessage(tg.RichMessage{Blocks: []tg.PageBlockClass{&tg.PageBlockParagraph{Text: &tg.TextPlain{Text: "hello"}}}})
	if got, _ := convertMessage(dir{}, m); got.Text != "hello" {
		t.Fatalf("%+v", got)
	}
}

func TestListNum(t *testing.T) {
	for _, c := range []struct {
		num         string
		value, step int
		want        string
	}{{"", 0, 3, "3. "}, {"", 5, 1, "5. "}, {"a)", 0, 1, "a) "}, {"IV", 0, 1, "IV. "}} {
		if got := listNum(c.num, c.value, c.step); got != c.want {
			t.Fatalf("%+v: %q", c, got)
		}
	}
}
