package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// Real files must rebuild byte-for-byte when nothing is dropped.
func TestSamplesByteExact(t *testing.T) {
	fs, _ := filepath.Glob(filepath.Join(samplesDir(), "*.srt"))
	if len(fs) == 0 {
		t.Skip("no samples")
	}
	for _, f := range fs {
		b, _ := os.ReadFile(f)
		d, err := Parse(f, b)
		if err != nil || !bytes.Equal(d.Build(nil), b) {
			t.Errorf("not byte-exact: %s", filepath.Base(f))
		}
	}
}

// The quick checks for ordinary index and timing lines agree with the regexes.
func FuzzLineFastPaths(f *testing.F) {
	for _, s := range []string{"12", " 12 ", "\ufeff1", "", "1a", "00:00:01,000 --> 00:00:02,000", "00:00:01.000 --> 0", "00:00:01,000 --> x",
		"00:00:01,000  --> 00:00:02,000", "0:00:01,000 --> 00:00:02,000", "00:00:01,000 --> 00:00:02,000 X1:1", "00-00:01,000 --> 0"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, l string) {
		if isIndexLine(l) != indexLineRegex(l) {
			t.Errorf("isIndexLine(%q)", l)
		}
		if left, ok := plainTiming(l); ok {
			m := srtTimeLeft.FindStringSubmatch(l)
			if !timingArrow.MatchString(l) || m == nil || m[1] != left {
				t.Errorf("plainTiming(%q) = %q, regex %v", l, left, m)
			}
		}
	})
}
