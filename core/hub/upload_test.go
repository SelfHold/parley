package hub

import (
	"sync"
	"testing"
)

func TestUploadProgress(t *testing.T) {
	var got [][2]int64
	var mu sync.Mutex
	u := &uploadProgress{total: 100, report: func(d, total int64) {
		mu.Lock()
		got = append(got, [2]int64{d, total})
		mu.Unlock()
	}}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { u.add(20) })
	}
	wg.Wait()
	u.add(50) // more than is left: stops at total
	u.add(1)  // nothing after the end
	u.finish()
	if len(got) != 5 || got[3] != [2]int64{80, 100} || got[4] != [2]int64{100, 100} {
		t.Fatalf("reports: %v", got)
	}
	for i := 1; i < len(got); i++ {
		if got[i][0] < got[i-1][0] {
			t.Fatalf("went back: %v", got)
		}
	}
	// A provider that reports nothing: finish tells it all went.
	got = nil
	u = &uploadProgress{total: 7, report: u.report}
	u.finish()
	if len(got) != 1 || got[0] != [2]int64{7, 7} {
		t.Fatalf("finish: %v", got)
	}
	var none *uploadProgress
	none.finish() // no progress wanted
}
