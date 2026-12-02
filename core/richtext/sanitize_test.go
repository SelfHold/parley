package richtext

import (
	"strings"
	"testing"
)

func TestSanitizeHTML(t *testing.T) {
	media := func(cid string) string {
		if cid == "logo@x" {
			return "part:1#2"
		}
		return ""
	}
	src := `<html><head><style>@media (max-width:1px){.c{color:green}} .c, td.d{color:#ff0000;background-image:url(http://t/x)} .gone{display:none}</style></head>
<body bgcolor="#eeeeee" onload="x()"><script>bad()</script><p class="c" onclick="x()">Hi</p><div class="gone">preheader</div>
<table width="600"><tr><td colspan="9999" style="width:50%;background:url(http://t/y);color:expression(1)">cell</td></tr></table>
<img src="cid:%6Cogo@x" width="10"><img src="http://t/pixel.gif"><img src="https://t/a.png" alt="Banner"><img src="file:///etc/passwd">
<img src="asset:x"><img src="cid:none"><img src="data:image/svg+xml;base64,AAAA"><img src="data:image/png;base64,iVBORw0=">
<a href="javascript:x()">js</a><a href="https://ok.example/">ok</a><svg><image href="http://t/z"/></svg><form action="http://t/f"><b>kept</b><input></form></body></html>`
	got, rich := SanitizeHTML(src, media)
	if !rich {
		t.Fatal("not rich")
	}
	for _, want := range []string{"color:#ff0000", `src="parley-media:part%3A1%232"`, "data:image/png", "[Banner]", `href="https://ok.example/"`,
		"<table", "cell", "background-color:#eeeeee", "width:50%", "<b>kept</b>"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	for _, bad := range []string{"http://t", "https://t", "script", "onload", "onclick", "javascript", "url(", "expression", "file:", "asset:", "svg",
		"preheader", "<form", "<input", "9999", "green", "cid:"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q survived in %s", bad, got)
		}
	}
}

func TestSanitizeTable(t *testing.T) {
	got, _ := SanitizeHTML(`<table align="center"><tr><td bgcolor="#ef3124" align="center">x</td></tr></table>`, func(string) string { return "" })
	for _, want := range []string{"margin-left:auto", "text-align:left", "background-color:#ef3124", `<td align="center"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, `<table align`) {
		t.Errorf("the table's align centers its text: %s", got)
	}
}

func TestSanitizePlainHTML(t *testing.T) {
	none := func(string) string { return "" }
	if _, rich := SanitizeHTML("<html><body><div>**bold**<br>text</div></body></html>", none); rich {
		t.Fatal("plain text is rich")
	}
}

func FuzzSanitizeHTML(f *testing.F) {
	f.Add(`<style>a{b:c}</style><p style="color:red">x`)
	f.Fuzz(func(t *testing.T, s string) { SanitizeHTML(s, func(string) string { return "" }) })
}
