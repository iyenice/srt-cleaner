package main

import (
	"fmt"
	"strings"
	"time"
)

// Status-line texts. They are kept short (zero counts are left out) so the
// line still fits a small window; the full detail is in the Log tab and the
// status bar's tooltip.

type scanResult struct {
	Scanned, Total    int // files scanned, files found
	Promo, PromoFiles int
	Check             int
	Skipped           int
	SkipNote          string // first skip reasons, already shortened
	Hidden, Problems  int
	Stopped           bool
	Unchanged         int // not read again: checked before and not changed since
}

func scanMessage(r scanResult) string {
	var b strings.Builder
	if r.Stopped && r.Scanned == 0 {
		// also when Stop came while the folders were still being listed: then
		// the number of files is not known
		return "Scan STOPPED before any file was checked. Press Scan to start again."
	}
	if r.Unchanged > 0 && r.Scanned == 0 {
		s := fmt.Sprintf("Nothing new: all %d files were checked before and have not changed.", r.Unchanged)
		if r.Problems > 0 {
			s += fmt.Sprintf(" %d problem(s) in the Log tab.", r.Problems)
		}
		return s
	}
	if r.Stopped {
		fmt.Fprintf(&b, "Scan STOPPED after %d of %d files (the rest were not scanned): ", r.Scanned, r.Total)
	} else {
		fmt.Fprintf(&b, "Scanned %d files: ", r.Scanned)
	}
	var parts []string
	if r.Promo+r.Check == 0 {
		if r.Stopped {
			parts = append(parts, "nothing to remove so far")
		} else {
			parts = append(parts, "nothing to remove")
		}
	} else {
		parts = append(parts, fmt.Sprintf("%d promo cue(s) in %d file(s) ticked", r.Promo, r.PromoFiles))
		if r.Check > 0 {
			parts = append(parts, fmt.Sprintf("%d to check (unticked)", r.Check))
		}
	}
	if r.Skipped > 0 {
		s := fmt.Sprintf("%d skipped", r.Skipped)
		if r.SkipNote != "" {
			s += " (" + r.SkipNote + ")"
		}
		parts = append(parts, s)
	}
	if r.Unchanged > 0 && r.Scanned > 0 {
		parts = append(parts, fmt.Sprintf("%d unchanged file(s) skipped", r.Unchanged))
	}
	if r.Hidden > 0 {
		parts = append(parts, fmt.Sprintf("%d hidden not scanned", r.Hidden))
	}
	b.WriteString(strings.Join(parts, ", "))
	b.WriteString(".")
	if r.Problems > 0 {
		fmt.Fprintf(&b, " %d problem(s) in the Log tab.", r.Problems)
	}
	if r.Promo+r.Check > 0 {
		b.WriteString(" Untick what you want to keep, then press Clean.")
	}
	return b.String()
}

type cleanResult struct {
	Done, Todo  int // files attempted, files ticked for cleaning
	Fixed, Cues int
	Errors      int
	Unticked    int
	Stopped     bool
}

func cleanMessage(r cleanResult) string {
	var b strings.Builder
	if r.Stopped {
		fmt.Fprintf(&b, "Clean STOPPED: %d of %d file(s) handled, the other %d untouched. Cleaned %d file(s) (%d promo cues)", r.Done, r.Todo, r.Todo-r.Done, r.Fixed, r.Cues)
	} else {
		fmt.Fprintf(&b, "Done: cleaned %d file(s) (%d promo cues)", r.Fixed, r.Cues)
	}
	if r.Errors > 0 {
		fmt.Fprintf(&b, ", %d error(s) (red rows)", r.Errors)
	}
	if r.Unticked > 0 {
		fmt.Fprintf(&b, ", %d cue(s) left unticked", r.Unticked)
	}
	b.WriteString(".")
	return b.String()
}

// stoppedScanNote is the bold line above the preview after a stopped scan.
func stoppedScanNote(scanned, total int) string {
	if scanned == 0 {
		return "Scan stopped before any file was checked"
	}
	return fmt.Sprintf("Scan stopped after %d of %d files", scanned, total)
}

// clock shows elapsed time as 0:35 or 1:02:03.
func clock(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// listMessage is shown while folders are listed. The running clock shows that
// the app is alive even when one folder of a slow share takes long.
func listMessage(folders, files int, current string, d time.Duration) string {
	return fmt.Sprintf("Looking for subtitles: %d found in %d folders · %s · %s", files, folders, clock(d), current)
}

// workMessage is shown while files are scanned or cleaned.
func workMessage(verb string, done, total int, current string, d time.Duration) string {
	return fmt.Sprintf("%s %d of %d files (%d%%) · %s · %s", verb, done, total, 100*done/max(1, total), clock(d), current)
}

// shortNote trims a skip reason for the status line.
func shortNote(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// restoreResult is what an undo did.
type restoreResult struct {
	Done, Todo, Restored, Same, Failed int
	Stopped                            bool
}

func restoreMessage(r restoreResult) string {
	s := "Undo done"
	if r.Stopped {
		s = fmt.Sprintf("Undo stopped after %d of %d files", r.Done, r.Todo)
	}
	s += fmt.Sprintf(": %d file(s) restored", r.Restored)
	if r.Same > 0 {
		s += fmt.Sprintf(", %d already as before the clean", r.Same)
	}
	if r.Failed > 0 {
		s += fmt.Sprintf(", %d NOT restored (reasons in the Log tab)", r.Failed)
	}
	return s + "."
}
