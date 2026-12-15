package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

type labelled struct {
	promo      bool
	lang, text string
}

func loadCorpus(t *testing.T, path string) []labelled {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []labelled
	for _, l := range strings.Split(string(b), "\n") {
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.SplitN(l, "\t", 3)
		if len(f) != 3 {
			t.Fatalf("bad corpus line %q", l)
		}
		out = append(out, labelled{f[0] == "promo", f[1], strings.ReplaceAll(f[2], `\n`, "\n")})
	}
	return out
}

// verdictAt scans a 200-cue film with text as cue number at+1.
func verdictAt(t *testing.T, text string, at int) Verdict {
	fr := scanText(t, film(200, at, text))
	for _, h := range fr.Hits {
		if h.Cue.Index == at-1 {
			return h.Verdict
		}
	}
	return Keep
}

// TestDetectionAccuracy scores the built-in rules on the labelled corpus.
// Removal = Promo verdict. A clean line must never be removed, at the end of a
// film or in the middle; promo lines are scored at the end, where they occur.
// SRTCLEAN_CORPUS adds a private corpus file in the same format.
func TestDetectionAccuracy(t *testing.T) {
	c := loadCorpus(t, "testdata/corpus.tsv")
	if p := os.Getenv("SRTCLEAN_CORPUS"); p != "" {
		c = append(c, loadCorpus(t, p)...)
	}
	var tp, fp, fn, tn, checked int
	var fps, fns []string
	for _, e := range c {
		end, mid := verdictAt(t, e.text, 199), verdictAt(t, e.text, 100)
		switch {
		case e.promo && end == Promo:
			tp++
		case e.promo:
			fn++
			fns = append(fns, fmt.Sprintf("[%s] %q (%s at end)", e.lang, e.text, map[Verdict]string{Keep: "kept", Suspect: "check row"}[end]))
		case end == Promo || mid == Promo:
			fp++
			fps = append(fps, fmt.Sprintf("[%s] %q (end=%d mid=%d)", e.lang, e.text, end, mid))
		default:
			tn++
			if end == Suspect || mid == Suspect {
				checked++
			}
		}
	}
	prec, rec := 1.0, 0.0
	if tp+fp > 0 {
		prec = float64(tp) / float64(tp+fp)
	}
	if tp+fn > 0 {
		rec = float64(tp) / float64(tp+fn)
	}
	t.Logf("corpus %d lines: TP=%d FP=%d FN=%d TN=%d (of which %d shown as check rows)  precision=%.3f recall=%.3f", len(c), tp, fp, fn, tn, checked, prec, rec)
	for _, s := range fps {
		t.Logf("FALSE POSITIVE %s", s)
	}
	for _, s := range fns {
		t.Logf("missed %s", s)
	}
	if fp > 0 && os.Getenv("SRTCLEAN_ACCURACY_REPORT") == "" {
		t.Errorf("%d legitimate line(s) would be removed", fp)
	}
}
