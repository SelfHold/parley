package telegram

import (
	"strconv"
	"strings"

	"github.com/gotd/td/tg"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/richtext"
)

// richText flattens a rich message (Telegram's block layout, the one of
// Instant View pages) into a text with styles: one line per paragraph,
// lists as "• " and "1. " lines indented by depth, tables as " | " rows.
// Its photos, videos and files become attachments, in the order they
// appear, with their captions in the text; media it does not carry (or a
// map) shows as a placeholder. chat and id name the message, for the refs.
func richText(rm tg.RichMessage, chat string, id int) (string, []model.TextSpan, []model.Attachment) {
	r := &richBuilder{
		ref:    ":" + chat + ":" + strconv.Itoa(id) + ".",
		photos: map[int64]tg.PhotoClass{},
		docs:   map[int64]*tg.Document{},
		seen:   map[int64]bool{},
	}
	for _, p := range rm.Photos {
		r.photos[p.GetID()] = p
	}
	for _, d := range rm.Documents {
		if doc, ok := d.(*tg.Document); ok {
			r.docs[doc.ID] = doc
		}
	}
	for _, b := range rm.Blocks {
		r.block(b)
	}
	return r.b.String(), r.spans, r.files
}

// Media refs of a file inside a rich message: "rm:<chat>:<msg>.<file id>"
// for the file, "rt:..." for its preview.
const (
	richRefFile  = "rm"
	richRefThumb = "rt"
)

type richBuilder struct {
	b      strings.Builder
	n      int // length of b in UTF-16 units
	spans  []model.TextSpan
	indent string
	fresh  bool // a list marker was just written: the next block goes on its line

	ref    string // ":<chat>:<msg>." for media refs
	photos map[int64]tg.PhotoClass
	docs   map[int64]*tg.Document
	seen   map[int64]bool // files already attached
	files  []model.Attachment
}

// photo attaches a photo of the message; false if it does not carry it.
func (r *richBuilder) photo(id int64) bool {
	p, ok := r.photos[id]
	if !ok || id == 0 {
		return false
	}
	if !r.seen[id] {
		r.seen[id] = true
		ref := r.ref + strconv.FormatInt(id, 10)
		r.files = append(r.files, photoAttachment(p, richRefFile+ref, richRefThumb+ref))
	}
	return true
}

// doc attaches a document of the message; false if it does not carry it.
func (r *richBuilder) doc(id int64) bool {
	d, ok := r.docs[id]
	if !ok || id == 0 {
		return false
	}
	if !r.seen[id] {
		r.seen[id] = true
		ref := r.ref + strconv.FormatInt(id, 10)
		r.files = append(r.files, docAttachment(d, richRefFile+ref, richRefThumb+ref))
	}
	return true
}

func (r *richBuilder) write(s string) {
	if r.indent != "" {
		s = strings.ReplaceAll(s, "\n", "\n"+r.indent)
	}
	r.b.WriteString(s)
	r.n += utf16Len(s)
}

// line starts a block on a new line, unless it is the first or follows a
// list marker.
func (r *richBuilder) line() {
	if r.fresh {
		r.fresh = false
		return
	}
	if r.b.Len() > 0 {
		r.write("\n")
	}
}

// wrap styles what fn writes.
func (r *richBuilder) wrap(k model.SpanKind, url, lang string, fn func()) {
	start := r.n
	fn()
	if r.n > start {
		r.spans = append(r.spans, model.TextSpan{Kind: k, Offset: start, Length: r.n - start, URL: url, Lang: lang})
	}
}

func (r *richBuilder) styled(k model.SpanKind, t tg.RichTextClass) {
	r.wrap(k, "", "", func() { r.inline(t) })
}

func (r *richBuilder) inline(t tg.RichTextClass) {
	switch x := t.(type) {
	case nil, *tg.TextEmpty:
	case *tg.TextImage:
		r.doc(x.DocumentID)
	case *tg.TextPlain:
		r.write(x.Text)
	case *tg.TextConcat:
		for _, p := range x.Texts {
			r.inline(p)
		}
	case *tg.TextBold:
		r.styled(model.SpanBold, x.Text)
	case *tg.TextItalic:
		r.styled(model.SpanItalic, x.Text)
	case *tg.TextUnderline:
		r.styled(model.SpanUnderline, x.Text)
	case *tg.TextStrike:
		r.styled(model.SpanStrike, x.Text)
	case *tg.TextFixed:
		r.styled(model.SpanCode, x.Text)
	case *tg.TextSpoiler:
		r.styled(model.SpanSpoiler, x.Text)
	case *tg.TextURL:
		r.link(x.URL, x.Text)
	case *tg.TextEmail:
		r.link("mailto:"+x.Email, x.Text)
	case *tg.TextMentionName:
		r.link("tg://user?id="+strconv.FormatInt(x.UserID, 10), x.Text)
	case *tg.TextMention:
		start := r.n
		r.inline(x.Text)
		if name := strings.TrimPrefix(r.since(start), "@"); usernameRe.MatchString(name) {
			r.spans = append(r.spans, model.TextSpan{Kind: model.SpanLink, Offset: start, Length: r.n - start, URL: "https://t.me/" + name})
		}
	case *tg.TextMath:
		r.wrap(model.SpanCode, "", "", func() { r.write(x.Source) })
	case *tg.TextCustomEmoji:
		r.write(x.Alt)
	case *tg.TextDiff:
		r.inline(x.Text)
	default:
		// Subscript, superscript, marked, anchors, hashtags, dates, buttons
		// and other auto-detected parts: their text, unstyled.
		if w, ok := t.(interface{ GetText() tg.RichTextClass }); ok {
			r.inline(w.GetText())
		}
	}
}

func (r *richBuilder) link(url string, t tg.RichTextClass) {
	if richtext.SafeURL(url) {
		r.wrap(model.SpanLink, url, "", func() { r.inline(t) })
		return
	}
	r.inline(t)
}

// since is what was written from the UTF-16 offset start on.
func (r *richBuilder) since(start int) string {
	return utf16Slice(r.b.String(), start, r.n-start)
}

func (r *richBuilder) para(k model.SpanKind, t tg.RichTextClass) {
	r.line()
	if k == model.SpanUnknown {
		r.inline(t)
		return
	}
	r.styled(k, t)
}

func (r *richBuilder) caption(c tg.PageCaption) {
	if isEmpty(c.Text) && isEmpty(c.Credit) {
		return
	}
	r.para(model.SpanItalic, c.Text)
	if !isEmpty(c.Credit) {
		r.para(model.SpanItalic, c.Credit)
	}
}

// media writes an attached file's caption, or a placeholder and the
// caption when the file is not attached.
func (r *richBuilder) media(attached bool, label string, c tg.PageCaption) {
	if !attached {
		r.line()
		r.write(label)
	}
	r.caption(c)
}

func (r *richBuilder) block(b tg.PageBlockClass) {
	switch x := b.(type) {
	case *tg.PageBlockParagraph:
		r.para(model.SpanUnknown, x.Text)
	case *tg.PageBlockFooter:
		r.para(model.SpanUnknown, x.Text)
	case *tg.PageBlockKicker:
		r.para(model.SpanUnknown, x.Text)
	case *tg.PageBlockAuthorDate:
		r.para(model.SpanItalic, x.Author)
	case *tg.PageBlockTitle:
		r.para(model.SpanHeading, x.Text)
	case *tg.PageBlockSubtitle:
		r.para(model.SpanHeading, x.Text)
	case *tg.PageBlockHeader:
		r.para(model.SpanHeading, x.Text)
	case *tg.PageBlockSubheader:
		r.para(model.SpanBold, x.Text)
	case *tg.PageBlockThinking:
		r.para(model.SpanItalic, x.Text)
	case *tg.PageBlockPreformatted:
		r.line()
		r.wrap(model.SpanPre, "", x.Language, func() { r.inline(x.Text) })
	case *tg.PageBlockMath:
		r.line()
		r.wrap(model.SpanPre, "", "", func() { r.write(x.Source) })
	case *tg.PageBlockBlockquote:
		r.para(model.SpanQuote, x.Text)
		if !isEmpty(x.Caption) {
			r.para(model.SpanItalic, x.Caption)
		}
	case *tg.PageBlockPullquote:
		r.para(model.SpanQuote, x.Text)
		if !isEmpty(x.Caption) {
			r.para(model.SpanItalic, x.Caption)
		}
	case *tg.PageBlockBlockquoteBlocks:
		r.line()
		r.wrap(model.SpanQuote, "", "", func() {
			r.fresh = true
			for _, c := range x.Blocks {
				r.block(c)
			}
		})
		if !isEmpty(x.Caption) {
			r.para(model.SpanItalic, x.Caption)
		}
	case *tg.PageBlockDivider:
		r.line()
		r.write("———")
	case *tg.PageBlockList:
		for _, it := range x.Items {
			r.listItem(it)
		}
	case *tg.PageBlockOrderedList:
		r.orderedList(x)
	case *tg.PageBlockDetails:
		r.para(model.SpanBold, x.Title)
		for _, c := range x.Blocks {
			r.block(c)
		}
	case *tg.PageBlockTable:
		if !isEmpty(x.Title) {
			r.para(model.SpanBold, x.Title)
		}
		for _, row := range x.Rows {
			r.line()
			for i, c := range row.Cells {
				if i > 0 {
					r.write(" | ")
				}
				if c.Header {
					r.styled(model.SpanBold, c.Text)
				} else {
					r.inline(c.Text)
				}
			}
		}
	case *tg.PageBlockPhoto:
		r.media(r.photo(x.PhotoID), "[photo]", x.Caption)
	case *tg.PageBlockVideo:
		r.media(r.doc(x.VideoID), "[video]", x.Caption)
	case *tg.PageBlockAudio:
		r.media(r.doc(x.AudioID), "[audio]", x.Caption)
	case *tg.PageBlockDocument:
		r.media(r.doc(x.DocumentID), "[file]", x.Caption)
	case *tg.PageBlockMap:
		r.media(false, "[location]", x.Caption)
	case *tg.PageBlockEmbed:
		r.line()
		if x.URL != "" && richtext.SafeURL(x.URL) {
			r.wrap(model.SpanLink, x.URL, "", func() { r.write(x.URL) })
		} else {
			r.write("[embed]")
		}
		r.caption(x.Caption)
	case *tg.PageBlockEmbedPost:
		if x.Author != "" {
			r.line()
			r.wrap(model.SpanBold, "", "", func() { r.write(x.Author) })
		}
		for _, c := range x.Blocks {
			r.block(c)
		}
		r.caption(x.Caption)
	case *tg.PageBlockCollage:
		for _, c := range x.Items {
			r.block(c)
		}
		r.caption(x.Caption)
	case *tg.PageBlockSlideshow:
		for _, c := range x.Items {
			r.block(c)
		}
		r.caption(x.Caption)
	case *tg.PageBlockCover:
		r.block(x.Cover)
	case *tg.PageBlockChannel:
		if c, ok := x.Channel.(*tg.Channel); ok {
			r.line()
			r.write(c.Title)
		}
	case *tg.PageBlockRelatedArticles:
		if !isEmpty(x.Title) {
			r.para(model.SpanBold, x.Title)
		}
		for _, a := range x.Articles {
			r.line()
			r.write("• ")
			title := a.Title
			if title == "" {
				title = a.URL
			}
			if richtext.SafeURL(a.URL) {
				r.wrap(model.SpanLink, a.URL, "", func() { r.write(title) })
			} else {
				r.write(title)
			}
		}
	case *tg.PageBlockButtonRow:
		r.line()
		for i, btn := range x.Buttons {
			if i > 0 {
				r.write(" · ")
			}
			r.styled(model.SpanBold, btn.Text)
		}
	}
	// Anchors and unsupported blocks show nothing.
}

// item writes one list entry: its marker, then its content indented under it.
func (r *richBuilder) item(marker string, checkbox, checked bool, text tg.RichTextClass, blocks []tg.PageBlockClass) {
	r.line()
	if checkbox {
		if checked {
			marker += "☑ "
		} else {
			marker += "☐ "
		}
	}
	r.write(marker)
	outer := r.indent
	r.indent += strings.Repeat(" ", len([]rune(marker)))
	if blocks == nil {
		r.inline(text)
	} else {
		r.fresh = true
		for _, c := range blocks {
			r.block(c)
		}
		r.fresh = false
	}
	r.indent = outer
}

func (r *richBuilder) listItem(it tg.PageListItemClass) {
	switch x := it.(type) {
	case *tg.PageListItemText:
		r.item("• ", x.Checkbox, x.Checked, x.Text, nil)
	case *tg.PageListItemBlocks:
		r.item("• ", x.Checkbox, x.Checked, nil, nonNil(x.Blocks))
	}
}

func (r *richBuilder) orderedList(l *tg.PageBlockOrderedList) {
	n, step := l.Start, 1
	if n == 0 {
		n = 1
		if l.Reversed {
			n = len(l.Items)
		}
	}
	if l.Reversed {
		step = -1
	}
	for _, it := range l.Items {
		switch x := it.(type) {
		case *tg.PageListOrderedItemText:
			r.item(listNum(x.Num, x.Value, n), x.Checkbox, x.Checked, x.Text, nil)
		case *tg.PageListOrderedItemBlocks:
			r.item(listNum(x.Num, x.Value, n), x.Checkbox, x.Checked, nil, nonNil(x.Blocks))
		default:
			continue
		}
		n += step
	}
}

// listNum is an ordered list's marker: the item's own label, its value,
// or its place in the list.
func listNum(num string, value, place int) string {
	switch {
	case num != "":
	case value != 0:
		num = strconv.Itoa(value)
	default:
		num = strconv.Itoa(place)
	}
	if !strings.HasSuffix(num, ".") && !strings.HasSuffix(num, ")") {
		num += "."
	}
	return num + " "
}

func nonNil(b []tg.PageBlockClass) []tg.PageBlockClass {
	if b == nil {
		return []tg.PageBlockClass{}
	}
	return b
}

func isEmpty(t tg.RichTextClass) bool {
	switch x := t.(type) {
	case nil, *tg.TextEmpty:
		return true
	case *tg.TextPlain:
		return x.Text == ""
	}
	return false
}
