package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestHoldout scores an independently written holdout corpus, if one is given
// in SRTCLEAN_HOLDOUT (label<TAB>start|mid|end<TAB>lang<TAB>text). Report only:
// the rules must not be tuned against it. Skipped when not set.
func TestHoldout(t *testing.T) {
	path := os.Getenv("SRTCLEAN_HOLDOUT")
	if path == "" {
		t.Skip("set SRTCLEAN_HOLDOUT")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	at := map[string]int{"start": 3, "mid": 100, "end": 198}
	type cell struct{ removed, check, kept int }
	res := map[string]*cell{}
	var lines []string
	for _, l := range strings.Split(string(b), "\n") {
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.SplitN(l, "\t", 4)
		if len(f) != 4 || at[f[1]] == 0 {
			t.Fatalf("bad line %q", l)
		}
		text := strings.ReplaceAll(f[3], `\n`, "\n")
		v := verdictAt(t, text, at[f[1]])
		key := f[0] + "/" + f[1]
		if res[key] == nil {
			res[key] = &cell{}
		}
		c := res[key]
		why := ""
		fr := scanText(t, film(200, at[f[1]], text))
		for _, h := range fr.Hits {
			if h.Cue.Index == at[f[1]]-1 {
				why = h.Reason
			}
		}
		switch v {
		case Promo:
			c.removed++
			if f[0] == "clean" {
				lines = append(lines, fmt.Sprintf("FALSE POSITIVE [%s %s] %q -- %s", f[1], f[2], f[3], why))
			}
		case Suspect:
			c.check++
			if f[0] == "clean" {
				lines = append(lines, fmt.Sprintf("clean line shown as check row [%s %s] %q -- %s", f[1], f[2], f[3], why))
			}
			if f[0] == "promo" {
				lines = append(lines, fmt.Sprintf("missed, check row [%s %s] %q -- %s", f[1], f[2], f[3], why))
			}
		default:
			c.kept++
			if f[0] == "promo" {
				lines = append(lines, fmt.Sprintf("missed, kept [%s %s] %q", f[1], f[2], f[3]))
			}
		}
	}
	var tp, fn, fp, tn int
	for _, lab := range []string{"promo", "clean"} {
		for _, pos := range []string{"start", "mid", "end"} {
			c := res[lab+"/"+pos]
			if c == nil {
				continue
			}
			t.Logf("%-5s %-5s removed=%3d check-row=%3d kept=%3d", lab, pos, c.removed, c.check, c.kept)
			if lab == "promo" {
				tp += c.removed
				fn += c.check + c.kept
			} else {
				fp += c.removed
				tn += c.check + c.kept
			}
		}
	}
	t.Logf("confusion (removal): TP=%d FN=%d FP=%d TN=%d  precision=%.3f recall=%.3f", tp, fn, fp, tn,
		float64(tp)/float64(max(1, tp+fp)), float64(tp)/float64(max(1, tp+fn)))
	for _, l := range lines {
		t.Log(l)
	}
}
