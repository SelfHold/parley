package provider

import (
	"context"
	"io"
)

// ProgressFunc hears how much of a download has arrived: done bytes of
// total (0: unknown). It is called from the downloading goroutine, often;
// it must be quick and must not block.
type ProgressFunc func(done, total int64)

type progressKey struct{}

// WithProgress returns a context whose downloads (Media) report to fn.
func WithProgress(ctx context.Context, fn ProgressFunc) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, progressKey{}, fn)
}

// Progress returns the ProgressFunc of ctx; one that does nothing when
// there is none. Media implementations call it as bytes arrive.
func Progress(ctx context.Context) ProgressFunc {
	if fn, ok := ctx.Value(progressKey{}).(ProgressFunc); ok {
		return fn
	}
	return func(int64, int64) {}
}

// ProgressReader wraps r so that reading from it reports to the
// ProgressFunc of ctx; total is the expected size (0 or less: unknown).
func ProgressReader(ctx context.Context, r io.Reader, total int64) io.Reader {
	fn, ok := ctx.Value(progressKey{}).(ProgressFunc)
	if !ok {
		return r
	}
	if total < 0 {
		total = 0
	}
	fn(0, total)
	return &progressReader{r: r, fn: fn, total: total}
}

type progressReader struct {
	r     io.Reader
	fn    ProgressFunc
	done  int64
	total int64
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.done += int64(n)
		p.fn(p.done, p.total)
	}
	return n, err
}
