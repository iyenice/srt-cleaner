//go:build race

package main

// raceEnabled: the race detector slows code down about 10x, so timing
// limits in tests are relaxed.
const raceEnabled = true
