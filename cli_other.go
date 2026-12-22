//go:build !windows

package main

import (
	"flag"
	"fmt"
	"os"
)

// Non-Windows builds get a small command-line version (handy for testing on a NAS).
func main() {
	apply := flag.Bool("apply", false, "actually remove promo cues (default: preview only)")
	copies := flag.Bool("copies", false, "write name.clean.ext instead of overwriting")
	backup := flag.Bool("bak", false, "with -apply: keep name.ext.bak backups")
	flag.Parse()
	roots := flag.Args()
	if len(roots) == 0 {
		fmt.Println("usage: srtclean [-apply] [-copies] [-bak] folder-or-file ...")
		os.Exit(2)
	}
	ur, err := readUserRules()
	if err != nil {
		fmt.Println("cannot read your rules:", err)
		os.Exit(1)
	}
	customRules.Store(ur)
	files, hidden, errs := collect(roots, true, nil, nil, nil, nil)
	for _, h := range hidden {
		fmt.Println("  HIDDEN ", h)
	}
	for _, e := range errs {
		fmt.Println("  ERROR ", e)
	}
	o := CleanOptions{Overwrite: !*copies, Backup: *backup}
	for _, f := range files {
		fr := ScanFile(f)
		for _, h := range fr.Hits {
			tag := "PROMO"
			if h.Verdict == Suspect {
				tag = "CHECK"
			}
			fmt.Printf("  %s  %s  #%d  %s  (%s)\n", tag, relName(roots, f), h.Cue.Index+1, short(h.Cue.Text, 70), h.Reason)
		}
		if *apply {
			if n, err := CleanFile(fr, o); err != nil {
				fmt.Printf("  ERROR  %s: %v\n", f, err)
			} else if n > 0 {
				fmt.Printf("  FIXED  %s  [%d promo cue(s) removed]\n", relName(roots, f), n)
			}
		}
	}
}
