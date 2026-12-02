package rpc

import (
	"strings"
	"testing"

	"github.com/SelfHold/parley/core/model"
)

func TestMailHTML(t *testing.T) {
	m := &model.Mail{
		HTML: `<h1>Hi</h1><img src="cid:a@x"><img src="cid:b.png">`,
		Attachments: []model.Attachment{
			{Kind: model.AttachImage, Name: "a.png", Ref: "r1", ContentID: "A@x"},
			{Kind: model.AttachImage, Name: "b.png", Ref: "r2"},
			{Kind: model.AttachImage, Name: "c.png", Ref: "r3", ContentID: "c@x"},
			{Kind: model.AttachFile, Name: "p.pdf", Ref: "r4"},
		},
	}
	out := mailToPB(m)
	if !strings.Contains(out.Html, "parley-media:r1") || !strings.Contains(out.Html, "parley-media:r2") {
		t.Fatalf("html %s", out.Html)
	}
	for i, want := range []bool{true, true, false, false} {
		if out.Attachments[i].Inline != want {
			t.Errorf("attachment %d inline = %v", i, !want)
		}
	}
}

func TestMailMarkdown(t *testing.T) {
	for _, m := range []*model.Mail{{Text: "a **b**"}, {HTML: "<html><body><div>a **b**</div></body></html>"}} {
		if out := mailToPB(m); out.Html != "" || out.Text != "a b" || len(out.Format) != 1 {
			t.Errorf("%+v -> %q %v %q", m, out.Text, out.Format, out.Html)
		}
	}
}
