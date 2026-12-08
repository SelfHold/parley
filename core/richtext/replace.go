package richtext

import (
	"sort"
	"strings"

	"github.com/SelfHold/parley/core/model"
)

// Edit replaces text[Start:End] (bytes) with Text. A Link makes the new
// text a link (SpanLink) to it.
type Edit struct {
	Start, End int
	Text       string
	Link       string
}

// Replace applies edits to text and moves its spans (UTF-16 offsets) to
// match: a span around an edit grows or shrinks with it, one that starts
// or ends inside an edit takes it in whole. Overlapping or out-of-range
// edits are skipped.
func Replace(text string, spans []model.TextSpan, edits []Edit) (string, []model.TextSpan) {
	if len(edits) == 0 {
		return text, spans
	}
	edits = append([]Edit(nil), edits...)
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].Start < edits[j].Start })
	type moved struct{ from, to, newFrom, newTo int } // UTF-16, old and new
	var b strings.Builder
	var done []moved
	var links []model.TextSpan
	at, u16, out16 := 0, 0, 0
	for _, e := range edits {
		if e.Start < at || e.End < e.Start || e.End > len(text) {
			continue
		}
		gap := utf16Len(text[at:e.Start])
		b.WriteString(text[at:e.Start])
		u16 += gap
		out16 += gap
		old := utf16Len(text[e.Start:e.End])
		n := utf16Len(e.Text)
		done = append(done, moved{u16, u16 + old, out16, out16 + n})
		if e.Link != "" && n > 0 {
			links = append(links, model.TextSpan{Kind: model.SpanLink, Offset: out16, Length: n, URL: e.Link})
		}
		b.WriteString(e.Text)
		u16 += old
		out16 += n
		at = e.End
	}
	b.WriteString(text[at:])
	// where puts an old offset into the new text; inside an edit, a start
	// goes to the edit's new start and an end to its new end.
	where := func(p int, end bool) int {
		shift := 0
		for _, m := range done {
			switch {
			case p <= m.from:
				return p + shift
			case p < m.to:
				if end {
					return m.newTo
				}
				return m.newFrom
			}
			shift = m.newTo - m.to
		}
		return p + shift
	}
	out := make([]model.TextSpan, 0, len(spans)+len(links))
	for _, s := range spans {
		from, to := where(s.Offset, false), where(s.Offset+s.Length, true)
		if to <= from {
			continue
		}
		s.Offset, s.Length = from, to-from
		out = append(out, s)
	}
	out = append(out, links...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Offset < out[j].Offset })
	return b.String(), out
}
