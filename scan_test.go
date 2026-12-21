package main

import (
	"fmt"
	"math/rand"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func names(n int) (f []string) {
	for i := 0; i < n; i++ {
		f = append(f, fmt.Sprint(i))
	}
	return f
}

func TestScanFilesKeepsOrder(t *testing.T) {
	for _, n := range []int{0, 1, 3, 200} {
		files := names(n)
		next := 0
		got := scanFiles(files, 8, func(p string) *FileReport {
			time.Sleep(time.Duration(rand.Intn(300)) * time.Microsecond)
			return &FileReport{Path: p}
		}, nil, func(i int, fr *FileReport) {
			if i != next || fr.Path != files[i] {
				t.Fatalf("result %d is file %s", next, fr.Path)
			}
			next++
		})
		if got != n || next != n {
			t.Errorf("n=%d: returned %d, emitted %d", n, got, next)
		}
	}
}

func TestScanFilesStop(t *testing.T) {
	var stop atomic.Bool
	var started atomic.Int32
	emitted := 0
	n := scanFiles(names(1000), 4, func(p string) *FileReport {
		started.Add(1)
		return &FileReport{Path: p}
	}, stop.Load, func(i int, fr *FileReport) {
		emitted++
		if i == 9 {
			stop.Store(true)
		}
	})
	if n != 10 || emitted != 10 {
		t.Errorf("stopped after file 10: returned %d, emitted %d", n, emitted)
	}
	if s := started.Load(); s > 10+8 {
		t.Errorf("read %d files after Stop", s-10)
	}
	if n := scanFiles(names(5), 4, ScanFile, func() bool { return true }, func(int, *FileReport) { t.Error("emitted") }); n != 0 {
		t.Errorf("already stopped: %d", n)
	}
}

// A crash while reading one file must reach the caller's recover (the app
// shows a message), not end the program from a background goroutine.
func TestScanFilesPanicReachesCaller(t *testing.T) {
	defer func() {
		if e := recover(); e == nil || !strings.Contains(fmt.Sprint(e), "boom") {
			t.Errorf("recovered %v", e)
		}
	}()
	scanFiles(names(50), 4, func(p string) *FileReport {
		if p == "20" {
			panic("boom")
		}
		return &FileReport{}
	}, nil, func(int, *FileReport) {})
	t.Error("no panic")
}

// Waiting for a slow share is where reading several files at once helps.
func TestScanFilesRunsAtTheSameTime(t *testing.T) {
	t0 := time.Now()
	scanFiles(names(80), 8, func(string) *FileReport { time.Sleep(20 * time.Millisecond); return &FileReport{} }, nil, func(int, *FileReport) {})
	if d := time.Since(t0); d > 800*time.Millisecond { // one by one: 1.6 s
		t.Errorf("80 files of 20 ms took %v", d)
	}
}

// Stop does not wait for a file on a share that has stopped answering.
func TestScanFilesStopsWhileAReadHangs(t *testing.T) {
	hang := make(chan struct{})
	defer close(hang)
	var stop atomic.Bool
	time.AfterFunc(100*time.Millisecond, func() { stop.Store(true) })
	t0 := time.Now()
	n := scanFiles(names(20), 4, func(p string) *FileReport {
		if p == "3" {
			<-hang
		}
		return &FileReport{Path: p}
	}, stop.Load, func(int, *FileReport) {})
	if d := time.Since(t0); n != 3 || d > 2*time.Second {
		t.Errorf("returned %d after %v", n, d)
	}
}
