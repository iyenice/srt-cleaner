package main

import (
	"strings"
	"testing"
)

func TestScanMessage(t *testing.T) {
	full := scanMessage(scanResult{Scanned: 10000, Total: 10000, Promo: 8568, PromoFiles: 4284})
	if want := "Scanned 10000 files: 8568 promo cue(s) in 4284 file(s) ticked. Untick what you want to keep, then press Clean."; full != want {
		t.Errorf("got %q", full)
	}
	stopped := scanMessage(scanResult{Scanned: 1388, Total: 10000, Promo: 1188, PromoFiles: 594, Stopped: true})
	if !strings.Contains(stopped, "STOPPED after 1388 of 10000 files") || !strings.Contains(stopped, "not scanned") {
		t.Errorf("a stopped scan must say so: %q", stopped)
	}
	none := scanMessage(scanResult{Scanned: 5, Total: 5})
	if none != "Scanned 5 files: nothing to remove." {
		t.Errorf("got %q", none)
	}
	sk := scanMessage(scanResult{Scanned: 9, Total: 9, Promo: 6, PromoFiles: 3, Skipped: 1, SkipNote: "empty.srt: no subtitle cues recognised", Problems: 2})
	for _, w := range []string{"1 skipped (empty.srt", "2 problem(s)", "press Clean"} {
		if !strings.Contains(sk, w) {
			t.Errorf("%q missing %q", sk, w)
		}
	}
	if strings.Contains(sk, "0 ") {
		t.Errorf("zero counts should be left out: %q", sk)
	}
}

func TestCleanMessage(t *testing.T) {
	if got := cleanMessage(cleanResult{Done: 3, Todo: 3, Fixed: 3, Cues: 6}); got != "Done: cleaned 3 file(s) (6 promo cues)." {
		t.Errorf("got %q", got)
	}
	got := cleanMessage(cleanResult{Done: 546, Todo: 4284, Fixed: 546, Cues: 1092, Stopped: true})
	if !strings.Contains(got, "STOPPED") || !strings.Contains(got, "other 3738 untouched") {
		t.Errorf("a stopped clean must say so: %q", got)
	}
	if got := cleanMessage(cleanResult{Done: 2, Todo: 2, Fixed: 1, Cues: 2, Errors: 1, Unticked: 1}); !strings.Contains(got, "1 error(s)") || !strings.Contains(got, "1 cue(s) left unticked") {
		t.Errorf("got %q", got)
	}
}

// Stop pressed while the folders were still being listed.
func TestStoppedWhileListing(t *testing.T) {
	for _, total := range []int{0, 37} {
		m := scanMessage(scanResult{Total: total, Stopped: true})
		if !strings.Contains(m, "STOPPED before any file") || strings.Contains(m, "nothing to remove") || strings.Contains(m, "37") {
			t.Errorf("got %q", m)
		}
		if n := stoppedScanNote(0, total); strings.Contains(n, "37") {
			t.Errorf("got %q", n)
		}
	}
	if m := scanMessage(scanResult{Scanned: 3, Total: 9, Stopped: true}); !strings.Contains(m, "nothing to remove so far") {
		t.Errorf("got %q", m)
	}
}
