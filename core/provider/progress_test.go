package provider

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestProgressReader(t *testing.T) {
	r := strings.NewReader("hello world")
	if ProgressReader(context.Background(), r, 11) != io.Reader(r) {
		t.Fatal("no ProgressFunc: the reader is not wrapped")
	}
	var calls [][2]int64
	ctx := WithProgress(context.Background(), func(d, t int64) { calls = append(calls, [2]int64{d, t}) })
	b, err := io.ReadAll(ProgressReader(ctx, iotest(r), -1))
	if err != nil || string(b) != "hello world" {
		t.Fatalf("%q %v", b, err)
	}
	if len(calls) < 3 || calls[0] != [2]int64{0, 0} || calls[len(calls)-1] != [2]int64{11, 0} {
		t.Fatalf("calls: %v", calls)
	}
	Progress(context.Background())(1, 2) // a no-op without one
}

// iotest reads four bytes at a time.
func iotest(r io.Reader) io.Reader { return io.LimitReader(&chunky{r}, 1<<20) }

type chunky struct{ r io.Reader }

func (c *chunky) Read(b []byte) (int, error) { return c.r.Read(b[:min(len(b), 4)]) }
