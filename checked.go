package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Files where a scan found nothing are remembered with their size and modified
// time in checked.tsv next to the exe, so the next scan can skip them as long
// as both are the same. Files with something to remove or check are never
// remembered: they are listed again every time.

const checkedFileName = "checked.tsv"

// stamp is what tells a changed file from an unchanged one.
type stamp struct{ size, mtime int64 }

type checkedFiles struct {
	judge string // the rules the files were judged with
	seen  map[string]stamp
}

// judgeVersion is the app version that last changed how cues are judged. Raise
// it with every change to the detection, so all files are checked again.
const judgeVersion = "1.2.1"

// judgeID changes with judgeVersion and with rules.txt: then every file is
// checked again.
func judgeID(ur *UserRules) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n", judgeVersion)
	if ur != nil {
		fmt.Fprintf(h, "%q\n%q\n", ur.Remove, ur.Keep)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func checkedPath() string { return filepath.Join(dataDir(), checkedFileName) }

// loadChecked reads the list. A missing or damaged file, or one made with
// other rules, is an empty list.
func loadChecked(judge string) *checkedFiles {
	c := &checkedFiles{judge: judge, seen: map[string]stamp{}}
	f, err := os.Open(checkedPath())
	if err != nil {
		return c
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	if !sc.Scan() || sc.Text() != "srtclean-checked\t"+judge {
		return c
	}
	for sc.Scan() {
		p := strings.SplitN(sc.Text(), "\t", 3)
		if len(p) != 3 {
			continue
		}
		size, err1 := strconv.ParseInt(p[0], 10, 64)
		mtime, err2 := strconv.ParseInt(p[1], 10, 64)
		if err1 == nil && err2 == nil {
			c.seen[p[2]] = stamp{size, mtime}
		}
	}
	return c
}

// unchanged reports whether this file was checked before and looks the same.
func (c *checkedFiles) unchanged(path string, now stamp) bool {
	old, ok := c.seen[path]
	return ok && old == now
}

// note records the result of a scan. listed is the stamp from the folder
// listing: if the file changed between listing and reading, it is not recorded.
func (c *checkedFiles) note(fr *FileReport, listed stamp) {
	if fr.Err == nil && fr.Skipped == "" && len(fr.Hits) == 0 &&
		listed == (stamp{fr.Size, fr.ModTime.UnixNano()}) && !strings.ContainsAny(fr.Path, "\t\r\n") {
		c.seen[fr.Path] = listed
	} else {
		delete(c.seen, fr.Path)
	}
}

// prune forgets files that are gone from a completely listed folder.
func (c *checkedFiles) prune(roots []string, listed map[string]stamp) {
	for p := range c.seen {
		if _, ok := listed[p]; !ok && relName(roots, p) != p {
			delete(c.seen, p)
		}
	}
}

// save writes the list through a temp file. It is only a shortcut: when it
// cannot be written, the next scan simply checks everything.
func (c *checkedFiles) save() error {
	p := checkedPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	fmt.Fprintf(w, "srtclean-checked\t%s\n", c.judge)
	for path, s := range c.seen {
		fmt.Fprintf(w, "%d\t%d\t%s\n", s.size, s.mtime, path)
	}
	err = w.Flush()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, p)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
