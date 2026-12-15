package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestScanLibraryBench: scan (and optionally clean) a library folder and print
// timings and peak memory. Skipped unless SRTCLEAN_BENCH points at a folder.
// SRTCLEAN_BENCH_CLEAN=1 also cleans it in place: use a throwaway copy.
func TestScanLibraryBench(t *testing.T) {
	root := os.Getenv("SRTCLEAN_BENCH")
	if root == "" {
		t.Skip("set SRTCLEAN_BENCH to a library folder")
	}
	var ms0, ms1 runtime.MemStats
	runtime.ReadMemStats(&ms0)
	t0 := time.Now()
	files, _, _ := Collect([]string{root}, true, nil)
	t1 := time.Now()
	var reports []*FileReport
	var bytes int64
	hits := 0
	for _, f := range files {
		fr := ScanFile(f)
		bytes += fr.Size
		hits += len(fr.Hits)
		reports = append(reports, fr)
	}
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
	hwm := ""
	if b, err := os.ReadFile("/proc/self/status"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "VmHWM") {
				hwm = strings.Join(strings.Fields(l)[1:], " ")
			}
		}
	}
	scan := t2.Sub(t1)
	t.Logf("files=%d MB=%.1f hits=%d | list=%v scan=%v (%.0f files/s, %.1f MB/s) clean=%v (%d files) | alloc=%.0f MB peakRSS=%s",
		len(files), float64(bytes)/1e6, hits, t1.Sub(t0).Round(time.Millisecond), scan.Round(time.Millisecond),
		float64(len(files))/scan.Seconds(), float64(bytes)/1e6/scan.Seconds(), t3.Sub(t2).Round(time.Millisecond), cleaned,
		float64(ms1.TotalAlloc-ms0.TotalAlloc)/1e6, hwm)
}
