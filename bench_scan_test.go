package main

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestScanLibraryBench: scan (and optionally clean) a library folder and print
// timings and peak memory. Skipped unless SRTCLEAN_BENCH points at a folder.
// SRTCLEAN_BENCH_CLEAN=1 also cleans it in place: use a throwaway copy.
func TestScanLibraryBench(t *testing.T) {
	roots := os.Getenv("SRTCLEAN_BENCH")
	if roots == "" {
		t.Skip("set SRTCLEAN_BENCH to a library folder (several: separate with ;)")
	}
	for _, root := range strings.Split(roots, ";") {
		benchOne(t, root)
	}
}

func benchOne(t *testing.T, root string) {
	var ms0, ms1 runtime.MemStats
	runtime.ReadMemStats(&ms0)
	t0 := time.Now()
	files, _, _ := Collect([]string{root}, true, nil)
	t1 := time.Now()
	var reports []*FileReport
	var bytes int64
	hits := 0
	workers := scanWorkers()
	if n, err := strconv.Atoi(os.Getenv("SRTCLEAN_WORKERS")); err == nil {
		workers = n
	}
	scanFiles(files, workers, ScanFile, nil, func(_ int, fr *FileReport) {
		bytes += fr.Size
		hits += len(fr.Hits)
		reports = append(reports, fr)
	})
	t2 := time.Now()
	cleaned := 0
	if os.Getenv("SRTCLEAN_BENCH_CLEAN") == "1" {
		for _, fr := range reports {
			if n, err := CleanFile(fr, CleanOptions{Overwrite: true}); err == nil && n > 0 {
				cleaned++
			}
		}
	}
	t3 := time.Now()
	runtime.ReadMemStats(&ms1)
	hwm := peakMemory()
	scan := t2.Sub(t1)
	t.Logf("workers=%d root=%s files=%d MB=%.1f hits=%d | list=%v scan=%v (%.0f files/s, %.1f MB/s) clean=%v (%d files) | alloc=%.0f MB peakRSS=%s",
		workers, root, len(files), float64(bytes)/1e6, hits, t1.Sub(t0).Round(time.Millisecond), scan.Round(time.Millisecond),
		float64(len(files))/scan.Seconds(), float64(bytes)/1e6/scan.Seconds(), t3.Sub(t2).Round(time.Millisecond), cleaned,
		float64(ms1.TotalAlloc-ms0.TotalAlloc)/1e6, hwm)
}
