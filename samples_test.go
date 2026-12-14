package main

import "os"

// samplesDir: real subtitle files used by the sample tests. They are not part
// of the repository (copyrighted text); put your own in testdata/samples or
// point SRTCLEAN_SAMPLES at a folder. The tests skip when there are none.
func samplesDir() string {
	if d := os.Getenv("SRTCLEAN_SAMPLES"); d != "" {
		return d
	}
	return "testdata/samples"
}
