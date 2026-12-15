package main

import (
	"strings"
	"testing"
	"time"
)

func TestWorstCasePerf(t *testing.T) {
	cases := map[string]string{
		"many tiny cues":  strings.Repeat("1\n00:00:01,000 --> 00:00:02,000\nx\n\n", 200000),
		"arrows only":     strings.Repeat("-->\n\n", 500000),
		"one huge cue":    "1\n00:00:01,000 --> 00:00:02,000\n" + strings.Repeat("a.b.c.d www. com. ", 300000),
		"newlines":        strings.Repeat("\n", 5000000),
		"dots":            "-->\n" + strings.Repeat(".", 5000000),
		"blank-ish lines": "-->\n" + strings.Repeat(" \t\r\n", 1000000),
		"want more fun":   "-->\n" + strings.Repeat("want more fun like ", 200000),
	}
	limit := 8 * time.Second
	if raceEnabled {
		limit *= 10
	}
	for name, s := range cases {
		for _, ext := range []string{".srt", ".ass", ".sub"} {
			start := time.Now()
			d, err := Parse("x"+ext, []byte(s))
			if err == nil {
				for _, c := range d.Cues {
					Classify(c.Text)
				}
				d.Build(map[int]bool{0: true})
			}
			if el := time.Since(start); el > limit {
				t.Errorf("%s%s took %v", name, ext, el)
			} else {
				t.Logf("%-16s %s %v", name, ext, el)
			}
		}
	}
}
