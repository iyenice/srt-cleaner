package main

import (
	"fmt"
	"runtime/debug"
	"sync"
)

// cleanWorkers: how many files are saved at the same time. A save is mostly
// waiting for the NAS to confirm that the file is on its disk. More than four
// gain little and make it harder for the disks.
const cleanWorkers = 4

// cleaned is the result of one file.
type cleaned struct {
	n   int
	err error
}

// cleanFiles runs clean on several files at once and hands the results to emit
// one by one, in the order of files, on the calling goroutine. When cancel
// reports true no further file is started; the ones being saved are finished
// and handed over. It returns how many were handled: always the first ones.
// A panic in clean is passed on when the other files are finished.
func cleanFiles(files []*FileReport, workers int, clean func(*FileReport) (int, error), cancel func() bool, emit func(i int, r cleaned)) int {
	workers = max(1, min(workers, len(files)))
	results := make([]chan cleaned, len(files))
	for i := range results {
		results[i] = make(chan cleaned, 1)
	}
	var (
		mu    sync.Mutex
		next  int
		crash string
	)
	// take hands out the files in order, so the handled ones have no gaps
	take := func() (int, bool) {
		mu.Lock()
		defer mu.Unlock()
		if next == len(files) || crash != "" || cancel != nil && cancel() {
			return 0, false
		}
		next++
		return next - 1, true
	}
	one := func(i int) {
		var r cleaned
		defer func() {
			if e := recover(); e != nil {
				mu.Lock()
				if crash == "" {
					crash = fmt.Sprintf("%s: %v\n%s", files[i].Path, e, debug.Stack())
				}
				mu.Unlock()
				r = cleaned{err: fmt.Errorf("%w: unexpected error: %v", errUnsafe, e)}
			}
			results[i] <- r
		}()
		r.n, r.err = clean(files[i])
	}
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i, ok := take()
				if !ok {
					return
				}
				one(i)
			}
		}()
	}
	allDone := make(chan struct{})
	go func() { wg.Wait(); close(allDone) }()
	handled := 0
	for handled < len(files) {
		select {
		case r := <-results[handled]:
			emit(handled, r)
			handled++
			continue
		case <-allDone:
		}
		// no worker is left: what is ready was started before the stop
		select {
		case r := <-results[handled]:
			emit(handled, r)
			handled++
			continue
		default:
		}
		break
	}
	if crash != "" {
		panic(crash)
	}
	return handled
}
