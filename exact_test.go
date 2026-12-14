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
