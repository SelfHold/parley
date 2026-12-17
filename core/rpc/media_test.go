package rpc

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/SelfHold/parley/core/providers/fake"
	"github.com/SelfHold/parley/core/rpc/pb"
)

func TestMediaDownload(t *testing.T) {
	c, _, ctx := serve(t)
	if _, err := c.CreateVault(ctx, &pb.PasswordRequest{Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	step, err := c.StartLogin(ctx, &pb.StartLoginRequest{Provider: fake.Type})
	if err != nil {
		t.Fatal(err)
	}
	done, err := c.LoginStep(ctx, &pb.LoginStepRequest{LoginId: step.LoginId, Values: map[string]string{"name": "zoe"}})
	if err != nil || !done.Done {
		t.Fatalf("login: %v %v", done, err)
	}
	acct := done.Account.Id
	// A Demo text file, which downloads slowly with progress.
	var doc *pb.Attachment
	for deadline := time.Now().Add(5 * time.Second); doc == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no Demo file in the history")
		}
		cs, _ := c.Chats(ctx, &pb.ChatsRequest{})
		for _, ch := range cs.GetChats() {
			h, _ := c.History(ctx, &pb.HistoryRequest{AccountId: acct, ChatId: ch.Id, Limit: 50})
			for _, m := range h.GetMessages() {
				for _, a := range m.Attachments {
					if strings.HasPrefix(a.Ref, "doc:") && (doc == nil || a.Size < doc.Size) {
						doc = a
					}
				}
			}
		}
	}
	s, err := c.MediaDownload(ctx, &pb.MediaRequest{AccountId: acct, Ref: doc.Ref, MaxBytes: 64 << 20})
	if err != nil {
		t.Fatal(err)
	}
	var data []byte
	progress, last, mime := 0, false, ""
	var prev int64
	for {
		ch, err := s.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if ch.Done < prev || (ch.Total != 0 && ch.Total != doc.Size) {
			t.Fatalf("progress went back or the size is wrong: %v (before %d)", ch, prev)
		}
		prev = ch.Done
		if len(ch.Data) == 0 && !ch.Last {
			progress++
			continue
		}
		if ch.Mime != "" {
			mime = ch.Mime
		}
		data = append(data, ch.Data...)
		last = ch.Last
	}
	if !last || int64(len(data)) != doc.Size || mime != "text/plain" || progress == 0 {
		t.Fatalf("got %d of %d bytes, last %v, mime %q, %d progress messages", len(data), doc.Size, last, mime, progress)
	}
	// Cached now: no progress, the content at once.
	s, err = c.MediaDownload(ctx, &pb.MediaRequest{AccountId: acct, Ref: doc.Ref, MaxBytes: 64 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if ch, err := s.Recv(); err != nil || len(ch.Data) == 0 {
		t.Fatalf("cached: %v %v", ch, err)
	}
	// Too large for the caller.
	s, err = c.MediaDownload(ctx, &pb.MediaRequest{AccountId: acct, Ref: doc.Ref, MaxBytes: 10})
	if err == nil {
		_, err = s.Recv()
	}
	if err == nil {
		t.Fatal("a file over max_bytes came through")
	}
}

func TestSendFilesProgress(t *testing.T) {
	c, _, ctx := serve(t)
	if _, err := c.CreateVault(ctx, &pb.PasswordRequest{Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	step, err := c.StartLogin(ctx, &pb.StartLoginRequest{Provider: fake.Type})
	if err != nil {
		t.Fatal(err)
	}
	done, err := c.LoginStep(ctx, &pb.LoginStepRequest{LoginId: step.LoginId, Values: map[string]string{"name": "una"}})
	if err != nil || !done.Done {
		t.Fatalf("login: %v %v", done, err)
	}
	acct := done.Account.Id
	files := []*pb.OutFile{{Name: "a.bin", Data: make([]byte, 300<<10)}, {Name: "b.txt", Data: []byte("hello")}}
	const total = 300<<10 + 5
	var s pb.Parley_SendFilesClient
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		// The account may not be online yet.
		if s, err = c.SendFiles(ctx, &pb.SendRequest{AccountId: acct, ChatId: "c1", Text: "two", Files: files}); err == nil {
			if _, err = s.Recv(); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
	progress := 1
	var prev int64
	var last *pb.SendProgress
	for {
		p, err := s.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if p.Total != total || p.Done < prev || p.Done > total {
			t.Fatalf("progress %v after %d", p, prev)
		}
		prev = p.Done
		if p.Last {
			last = p
		} else {
			progress++
		}
	}
	if last == nil || last.Done != total || last.Message.GetId() == "" || progress < 2 {
		t.Fatalf("last %v, %d progress messages", last, progress)
	}
	if s, err = c.SendFiles(ctx, &pb.SendRequest{AccountId: acct, ChatId: "c1"}); err == nil {
		_, err = s.Recv()
	}
	if err == nil {
		t.Fatal("an empty message was sent")
	}
}
