package hub

import "sync"

// uploadProgress sums what a provider reports of one SendFiles. Retries and
// the overhead of a request body may report more than the files hold: done
// stops at total. Telegram uploads parts in parallel, so add may be called
// from several goroutines.
type uploadProgress struct {
	mu     sync.Mutex
	done   int64
	total  int64
	report func(done, total int64)
}

func (u *uploadProgress) add(n int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.done >= u.total {
		return
	}
	u.done = min(u.done+n, u.total)
	u.report(u.done, u.total)
}

// finish reports the files as all sent, for a provider that reports less
// (or nothing).
func (u *uploadProgress) finish() {
	if u == nil {
		return
	}
	u.add(u.total)
}
