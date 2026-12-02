package richtext

import (
	"net/url"
	"regexp"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// MediaScheme starts the address of a picture that is a part of the message:
// the rest is its media ref, query-escaped.
const MediaScheme = "parley-media:"

// SanitizeHTML rebuilds an HTML part from what is known to be safe: structure,
// tables, presentational CSS, links to web and mail addresses, and pictures
// that came with the message. media gives the media ref of a Content-ID ("":
// no such part). Everything remote is dropped, as are scripts, forms and
// unknown elements. Simple rules of <style> blocks are moved onto the
// elements. rich is false when nothing but paragraphs of plain text is left.
func SanitizeHTML(src string, media func(cid string) string) (out string, rich bool) {
	if len(src) > 4*maxSource {
		src = src[:4*maxSource]
	}
	root, err := xhtml.Parse(strings.NewReader(src))
	if err != nil {
		return "", false
	}
	s := &sanitizer{media: media}
	s.collect(root, 0)
	top := &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div}
	s.walk(top, root, 0)
	var b strings.Builder
	if err := xhtml.Render(&b, top); err != nil {
		return "", false
	}
	return b.String(), s.rich
}

const (
	maxCSSRules  = 400
	maxStyleWork = 2 << 20 // selector matches tried per message
)

type cssRule struct {
	tag, id string
	classes []string
	decls   string
}

type sanitizer struct {
	media func(string) string
	rules []cssRule
	work  int
	rich  bool
}

var allowedTags = map[string]bool{
	"div": true, "p": true, "span": true, "br": true, "hr": true, "a": true, "img": true, "b": true, "strong": true,
	"i": true, "em": true, "u": true, "ins": true, "s": true, "strike": true, "del": true, "code": true, "kbd": true,
	"samp": true, "tt": true, "pre": true, "blockquote": true, "center": true, "font": true, "small": true, "big": true,
	"sub": true, "sup": true, "cite": true, "q": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"ul": true, "ol": true, "li": true, "dl": true, "dt": true, "dd": true, "table": true, "thead": true, "tbody": true,
	"tfoot": true, "tr": true, "td": true, "th": true, "caption": true,
	"section": true, "article": true, "header": true, "footer": true, "address": true,
}

// plainTags alone do not make a message formatted.
var plainTags = map[string]bool{"div": true, "p": true, "span": true, "br": true}

var droppedTags = map[string]bool{
	"script": true, "style": true, "head": true, "title": true, "template": true, "noscript": true, "iframe": true,
	"object": true, "embed": true, "svg": true, "math": true, "select": true, "textarea": true,
	"audio": true, "video": true, "canvas": true, "meta": true, "link": true, "base": true, "input": true,
}

var allowedCSS = map[string]bool{
	"color": true, "background-color": true, "font-size": true, "font-weight": true, "font-style": true,
	"line-height": true, "text-align": true, "text-decoration": true, "vertical-align": true, "white-space": true,
	"width": true, "max-width": true, "min-width": true, "height": true, "display": true, "list-style-type": true,
	"padding": true, "padding-top": true, "padding-right": true, "padding-bottom": true, "padding-left": true,
	"margin": true, "margin-top": true, "margin-right": true, "margin-bottom": true, "margin-left": true,
	"border": true, "border-top": true, "border-right": true, "border-bottom": true, "border-left": true,
	"border-radius": true, "border-collapse": true, "border-spacing": true,
}

var (
	colorRe    = regexp.MustCompile(`^(#[0-9a-fA-F]{3,8}|[a-zA-Z]{3,24}|rgba?\([0-9., %]{5,40}\))$`)
	sizeRe     = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4})?(px|%)?$`)
	wordRe     = regexp.MustCompile(`^[a-zA-Z0-9]{1,12}$`)
	valueRe    = regexp.MustCompile(`^[-a-zA-Z0-9#%., ()]{1,120}$`)
	functionRe = regexp.MustCompile(`[-a-z0-9]*\(`)
	commentRe  = regexp.MustCompile(`(?s)/\*.*?\*/`)
	selectorRe = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9]*)?((?:[.#][-_a-zA-Z0-9]+)*)$`)
	partRe     = regexp.MustCompile(`[.#][-_a-zA-Z0-9]+`)
	dataImage  = regexp.MustCompile(`^data:image/(png|jpeg|jpg|gif|webp);base64,[A-Za-z0-9+/=\s]+$`)
	spaceRe    = regexp.MustCompile(`\s+`)
)

// collect reads the simple rules (tag, .class, #id and their compounds) of
// the <style> blocks; at-rules and selectors with combinators are skipped.
func (s *sanitizer) collect(n *xhtml.Node, depth int) {
	if depth > maxHTMLDepth {
		return
	}
	if n.Type == xhtml.ElementNode && n.Data == "style" && n.FirstChild != nil {
		s.css(n.FirstChild.Data)
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		s.collect(c, depth+1)
	}
}

func (s *sanitizer) css(src string) {
	src = commentRe.ReplaceAllString(src, "")
	src = strings.NewReplacer("<!--", "", "-->", "").Replace(src)
	for len(s.rules) < maxCSSRules {
		open := strings.IndexByte(src, '{')
		if open < 0 {
			return
		}
		sel := strings.TrimSpace(src[:open])
		if i := strings.LastIndexByte(sel, ';'); i >= 0 { // after @import …;
			sel = strings.TrimSpace(sel[i+1:])
		}
		end, level := -1, 0
		for i := open; i < len(src); i++ {
			if src[i] == '{' {
				level++
			} else if src[i] == '}' {
				if level--; level == 0 {
					end = i
					break
				}
			}
		}
		if end < 0 {
			return
		}
		body := src[open+1 : end]
		src = src[end+1:]
		if strings.HasPrefix(sel, "@") || strings.ContainsAny(body, "{}") {
			continue
		}
		for _, one := range strings.Split(sel, ",") {
			m := selectorRe.FindStringSubmatch(strings.TrimSpace(one))
			if m == nil || m[0] == "" || len(s.rules) >= maxCSSRules {
				continue
			}
			r := cssRule{tag: strings.ToLower(m[1]), decls: body}
			for _, p := range partRe.FindAllString(m[2], -1) {
				if p[0] == '#' {
					r.id = p[1:]
				} else {
					r.classes = append(r.classes, p[1:])
				}
			}
			s.rules = append(s.rules, r)
		}
	}
}

// declarations are the style of an element: matching rules from the least to
// the most specific kind, then its own.
func (s *sanitizer) declarations(n *xhtml.Node) string {
	var by [3]strings.Builder
	classes, id := strings.Fields(attr(n, "class")), attr(n, "id")
	for _, r := range s.rules {
		if s.work++; s.work > maxStyleWork {
			break
		}
		if r.tag != "" && r.tag != n.Data || r.id != "" && r.id != id {
			continue
		}
		ok := true
		for _, c := range r.classes {
			found := false
			for _, have := range classes {
				found = found || have == c
			}
			ok = ok && found
		}
		if !ok {
			continue
		}
		k := 0
		if r.id != "" {
			k = 2
		} else if len(r.classes) > 0 {
			k = 1
		}
		by[k].WriteString(r.decls + ";")
	}
	return by[0].String() + by[1].String() + by[2].String() + attr(n, "style")
}

// safeStyle keeps the harmless declarations; hide reports an element that is not
// shown (preheaders, tracking text).
func safeStyle(src string) (out string, hide bool) {
	vals := map[string]string{}
	var order []string
	zero := map[string]bool{}
	for _, d := range strings.Split(src, ";") {
		k, v, ok := strings.Cut(d, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(strings.ReplaceAll(strings.ToLower(v), "!important", ""))
		v = spaceRe.ReplaceAllString(v, " ")
		switch {
		case k == "visibility" && v == "hidden", k == "mso-hide" && v == "all":
			hide = true
		case k == "max-height" || k == "opacity":
			zero[k] = v == "0" || v == "0px"
		case k == "overflow":
			zero[k] = v == "hidden"
		}
		if k == "background" && colorRe.MatchString(v) {
			k = "background-color"
		}
		if !allowedCSS[k] || !valueRe.MatchString(v) {
			continue
		}
		// Only colour functions: nothing that can name a resource.
		bad := false
		for _, f := range functionRe.FindAllString(v, -1) {
			bad = bad || f != "rgb(" && f != "rgba("
		}
		if bad {
			continue
		}
		if _, seen := vals[k]; !seen {
			order = append(order, k)
		}
		vals[k] = v
	}
	if vals["display"] == "none" || zero["opacity"] || zero["max-height"] && zero["overflow"] {
		hide = true
	}
	var b strings.Builder
	for _, k := range order {
		if k == "display" && vals[k] != "block" && vals[k] != "inline-block" && vals[k] != "inline" {
			continue
		}
		b.WriteString(k + ":" + vals[k] + ";")
	}
	return b.String(), hide
}

func (s *sanitizer) children(to, n *xhtml.Node, depth int) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		s.walk(to, c, depth+1)
	}
}

func (s *sanitizer) walk(to, n *xhtml.Node, depth int) {
	if depth > maxHTMLDepth {
		return
	}
	switch n.Type {
	case xhtml.TextNode:
		to.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: n.Data})
		return
	case xhtml.DocumentNode:
		s.children(to, n, depth)
		return
	case xhtml.ElementNode:
	default:
		return
	}
	if droppedTags[n.Data] || n.Namespace != "" {
		return
	}
	if _, ok := attrOK(n, "hidden"); ok {
		return
	}
	st, hide := safeStyle(s.declarations(n))
	if hide {
		return
	}
	tag := n.Data
	if tag == "body" {
		tag = "div"
	}
	if !allowedTags[tag] { // unknown: only what is in it
		s.children(to, n, depth)
		return
	}
	e := &xhtml.Node{Type: xhtml.ElementNode, Data: tag, DataAtom: atom.Lookup([]byte(tag))}
	set := func(k, v string) { e.Attr = append(e.Attr, xhtml.Attribute{Key: k, Val: v}) }
	if tag == "img" {
		src := s.picture(strings.TrimSpace(attr(n, "src")))
		if src == "" {
			// A remote picture is never loaded; its description stays.
			if alt := strings.TrimSpace(attr(n, "alt")); alt != "" {
				to.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: "[" + strings.Join(strings.Fields(alt), " ") + "]"})
			}
			return
		}
		set("src", src)
		if alt := attr(n, "alt"); alt != "" {
			set("alt", alt)
		}
	}
	if tag == "a" {
		if h := strings.TrimSpace(attr(n, "href")); SafeURL(h) {
			set("href", h)
		}
	}
	for _, a := range n.Attr {
		v := strings.TrimSpace(a.Val)
		ok := false
		switch a.Key {
		case "width", "height", "cellpadding", "cellspacing", "border", "colspan", "rowspan", "size", "start":
			ok = sizeRe.MatchString(v)
		case "bgcolor", "color":
			ok = colorRe.MatchString(v)
		case "align", "valign", "type":
			ok = wordRe.MatchString(v)
		case "dir":
			ok = v == "rtl" || v == "ltr"
		}
		// A huge span would make the table's layout allocate that many cells.
		if a.Key == "colspan" || a.Key == "rowspan" {
			ok = ok && len(v) <= 2
		}
		if !ok {
			continue
		}
		switch {
		case a.Key == "bgcolor": // CSS wins over it
			st = "background-color:" + v + ";" + st
		case a.Key == "align" && tag == "table": // places the table, not the text in it
			if strings.EqualFold(v, "center") {
				st = "margin-left:auto;margin-right:auto;text-align:left;" + st
			}
		default:
			set(a.Key, v)
		}
	}
	if st != "" {
		set("style", st)
	}
	if !plainTags[tag] {
		s.rich = true
	}
	if strings.Contains(st, "color:") || strings.Contains(st, "font-weight") || strings.Contains(st, "font-style") ||
		strings.Contains(st, "text-decoration") {
		s.rich = true
	}
	to.AppendChild(e)
	if tag != "img" && tag != "br" && tag != "hr" {
		s.children(e, n, depth)
	}
}

// picture is the address a picture is shown from; "": it is not shown.
func (s *sanitizer) picture(src string) string {
	if len(src) >= 4 && strings.EqualFold(src[:4], "cid:") {
		id, err := url.PathUnescape(src[4:])
		if err != nil {
			id = src[4:]
		}
		if ref := s.media(strings.Trim(id, "<> ")); ref != "" {
			return MediaScheme + url.QueryEscape(ref)
		}
		return ""
	}
	if dataImage.MatchString(src) {
		return src
	}
	return ""
}
