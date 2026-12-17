package provider

import (
	"bytes"
	"context"
	"io"
	"testing"
)

func TestUploadReader(t *testing.T) {
	ctx := context.Background()
	r := bytes.NewReader([]byte("plain"))
	if UploadWatched(ctx) || UploadReader(ctx, r) != io.Reader(r) {
		t.Fatal("no reporter: the reader must stay as it is")
	}
	Uploaded(ctx, 5) // nobody to tell: nothing happens
	var sum int64
	ctx = WithUploadProgress(ctx, func(n int64) { sum += n })
	if !UploadWatched(ctx) {
		t.Fatal("reporter not seen")
	}
	data := bytes.Repeat([]byte("x"), 10000)
	if got, err := io.ReadAll(UploadReader(ctx, bytes.NewReader(data))); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("read: %d %v", len(got), err)
	}
	Uploaded(ctx, 0)
	Uploaded(ctx, 7)
	if sum != 10007 {
		t.Fatalf("reported %d", sum)
	}
}
