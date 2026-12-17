package provider

import (
	"context"
	"io"
)

// Upload progress: the hub puts a reporter into the context of
// FileSender.SendFiles, and a provider tells it how many bytes of the
// files it has sent, through Uploaded or a reader from UploadReader. The
// reporter sums them over all the files. Without one both do nothing.

type uploadKey struct{}

// WithUploadProgress returns ctx with fn told every number of bytes of
// files sent as it goes (each step, not the total so far). fn may be
// called from several goroutines; it must be quick.
func WithUploadProgress(ctx context.Context, fn func(n int64)) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, uploadKey{}, fn)
}

// UploadWatched tells whether ctx has a reporter: someone waits to see how
// far the upload is.
func UploadWatched(ctx context.Context) bool {
	_, ok := ctx.Value(uploadKey{}).(func(int64))
	return ok
}

// Uploaded tells ctx's reporter that n more bytes of the files went out.
func Uploaded(ctx context.Context, n int64) {
	if fn, ok := ctx.Value(uploadKey{}).(func(int64)); ok && n > 0 {
		fn(n)
	}
}

// UploadReader is r reporting every read to ctx's reporter: the body of an
// upload request. An http.Request with it needs its ContentLength set.
func UploadReader(ctx context.Context, r io.Reader) io.Reader {
	if _, ok := ctx.Value(uploadKey{}).(func(int64)); !ok {
		return r
	}
	return &uploadReader{ctx: ctx, r: r}
}

type uploadReader struct {
	ctx context.Context
	r   io.Reader
}

func (u *uploadReader) Read(b []byte) (int, error) {
	n, err := u.r.Read(b)
	Uploaded(u.ctx, int64(n))
	return n, err
}
