package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"time"
)

// scanWorkers: how many files are read at the same time. On a NAS most of the
// time goes into waiting for the network, on an SSD into the CPU. At most 8,
// so a disk station is not flooded with requests.
func scanWorkers() int { return min(max(runtime.NumCPU(), 4), 8) }

// scanFiles runs scan on several files at once and hands the results to emit
// one by one, in the order of files, on the calling goroutine. When cancel
// reports true no further file is started and results not yet handed over are
// dropped, so emit always gets the first n files. It returns n.
func scanFiles(files []string, workers int, scan func(string) *FileReport, cancel func() bool, emit func(i int, fr *FileReport)) int {
	type result struct {
		fr   *FileReport
		fail string // a panic in scan, passed on to the caller's recover
	}
	type job struct {
		path string
		out  chan result
	}
	workers = max(1, min(workers, len(files)))
	ahead := 2 * workers // files started or waiting beyond the next result: bounds memory
	jobs := make(chan job, ahead)
	var stop atomic.Bool
	defer func() { stop.Store(true); close(jobs) }()
	one := func(j job) {
		defer func() {
			if e := recover(); e != nil {
				j.out <- result{fail: fmt.Sprintf("%s: %v\n%s", j.path, e, debug.Stack())}
			}
		}()
		j.out <- result{fr: scan(j.path)}
	}
	for w := 0; w < workers; w++ {
		go func() {
			for j := range jobs {
				if !stop.Load() {
					one(j)
				}
			}
		}()
	}
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	var pending []chan result
	next := 0
	for done := range files {
		for next < len(files) && len(pending) < ahead {
			out := make(chan result, 1)
			jobs <- job{files[next], out} // never blocks: at most ahead jobs are open
			pending = append(pending, out)
			next++
		}
		if cancel != nil && cancel() {
			return done
		}
		var r result
		for got := false; !got; {
			select {
			case r = <-pending[0]:
				got = true
			case <-tick.C: // a share that does not answer must not hold up Stop
				if cancel != nil && cancel() {
					return done
				}
			}
		}
		pending = pending[1:]
		if r.fail != "" {
			panic(r.fail)
		}
		if cancel != nil && cancel() {
			return done
		}
		emit(done, r.fr)
	}
	return len(files)
}
