package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"
)

// Listing several folders at once finds exactly what a plain walk finds.
func TestCollectMatchesPlainWalk(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 400; i++ {
		d := filepath.Join(root, fmt.Sprintf("Show %02d", i%20), fmt.Sprintf("Season %d", i%7), fmt.Sprintf("d%d", i%3))
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, fmt.Sprintf("e%03d%s", i, []string{".srt", ".mkv", ".ASS", ".clean.srt", ".vtt"}[i%5])), []byte("x"), 0o644)
	}
	for _, d := range []string{"@eaDir", "#recycle", "Show 01/@eaDir"} {
		os.MkdirAll(filepath.Join(root, d), 0o755)
		os.WriteFile(filepath.Join(root, d, "no.srt"), []byte("x"), 0o644)
	}
	os.WriteFile(filepath.Join(root, "._x.srt"), []byte("x"), 0o644)
	var want []string
	folders := 0
	filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if de.IsDir() {
			if p != root && skipDir(de.Name()) {
				return filepath.SkipDir
			}
			folders++
		} else if isSubtitle(p) && de.Name()[0] != '.' {
			want = append(want, p)
		}
		return nil
	})
	sort.Strings(want)
	prog := &listProgress{}
	files, hidden, errs := collect([]string{root, filepath.Join(root, "Show 02")}, true, nil, prog, nil, nil)
	if !reflect.DeepEqual(files, want) {
		t.Errorf("found %d files, want %d", len(files), len(want))
	}
	if len(hidden) != 1 || len(errs) != 0 {
		t.Errorf("hidden %v errs %v", hidden, errs)
	}
	if n, f, cur := prog.get(); n < folders || f < len(want) || cur == "" {
		t.Errorf("progress: %d folders, %d files, %q; want at least %d, %d", n, f, cur, folders, len(want))
	}
}

func TestListingMessage(t *testing.T) {
	if got := listMessage(1240, 312, "/nas/Movies/X", 35*time.Second); got != "Looking for subtitles: 312 found in 1240 folders · 0:35 · /nas/Movies/X" {
		t.Errorf("got %q", got)
	}
	if got := listMessage(0, 0, "/nas", 61*time.Second); got != "Looking for subtitles: 0 found in 0 folders · 1:01 · /nas" {
		t.Errorf("got %q", got)
	}
}

// Collect is collect without its extras.
func Collect(roots []string, recursive bool, cancel func() bool) (files, hidden []string, errs []error) {
	return collect(roots, recursive, cancel, nil, nil, nil)
}
