package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// scanOnce does what the window does and returns the files that were read.
func scanOnce(t *testing.T, root string) (read []string) {
	t.Helper()
	stamps := map[string]stamp{}
	files, _, errs := collect([]string{root}, true, nil, nil, stamps, nil)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	c := loadChecked(judgeID(customRules.Load()))
	c.prune([]string{root}, stamps)
	for _, f := range files {
		if c.unchanged(f, stamps[f]) {
			continue
		}
		read = append(read, filepath.Base(f))
		c.note(ScanFile(f), stamps[f])
	}
	if err := c.save(); err != nil {
		t.Fatal(err)
	}
	return read
}

func TestUnchangedFilesAreSkipped(t *testing.T) {
	withRulesDir(t)
	withRules(t, "")
	root := t.TempDir()
	const clean = "1\n00:00:01,000 --> 00:00:02,000\nHello there.\n"
	write := func(name, s string) { os.WriteFile(filepath.Join(root, name), []byte(s), 0o644) }
	write("clean.srt", clean)
	write("promo.srt", promoSRT)
	write("broken.srt", "no cues here")
	expect := func(step, want string) {
		t.Helper()
		if got := strings.Join(scanOnce(t, root), " "); got != want {
			t.Errorf("%s: read %q, want %q", step, got, want)
		}
	}
	expect("first scan", "broken.srt clean.srt promo.srt")
	expect("nothing changed", "broken.srt promo.srt") // rows to act on must always come back
	// same size, new date
	later := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(root, "clean.srt"), later, later)
	expect("new date", "broken.srt clean.srt promo.srt")
	// new size, same date
	write("clean.srt", clean+"\n2\n00:00:03,000 --> 00:00:04,000\nDownloaded from YTS.BZ\n")
	os.Chtimes(filepath.Join(root, "clean.srt"), later, later)
	expect("new content", "broken.srt clean.srt promo.srt")
	// once cleaned it is read one more time, then skipped
	fr := ScanFile(filepath.Join(root, "clean.srt"))
	if n, err := CleanFile(fr, CleanOptions{Overwrite: true}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	expect("after cleaning", "broken.srt clean.srt promo.srt")
	expect("cleaned and unchanged", "broken.srt promo.srt")
	// other rules: everything is checked again
	withRules(t, "remove: hello there")
	expect("new rule", "broken.srt clean.srt promo.srt")
	withRules(t, "")
	expect("rule removed", "broken.srt clean.srt promo.srt")
	// a file that is gone is forgotten
	os.Remove(filepath.Join(root, "clean.srt"))
	scanOnce(t, root)
	if c := loadChecked(judgeID(customRules.Load())); len(c.seen) != 0 {
		t.Errorf("still remembered: %v", c.seen)
	}
	// a damaged list is no list
	os.WriteFile(checkedPath(), []byte("srtclean-checked\t"+judgeID(customRules.Load())+"\nx\ty\n5\t"), 0o644)
	if c := loadChecked(judgeID(customRules.Load())); len(c.seen) != 0 {
		t.Errorf("read from a damaged list: %v", c.seen)
	}
}

// A file that changes between listing and reading is not remembered.
func TestFileChangedWhileScanningIsNotRemembered(t *testing.T) {
	c := &checkedFiles{seen: map[string]stamp{}}
	now := time.Now()
	c.note(&FileReport{Path: "a.srt", Size: 10, ModTime: now}, stamp{9, now.UnixNano()})
	if len(c.seen) != 0 {
		t.Error("remembered")
	}
	c.note(&FileReport{Path: "a.srt", Size: 10, ModTime: now}, stamp{10, now.UnixNano()})
	if len(c.seen) != 1 {
		t.Error("not remembered")
	}
}

func TestUnchangedMessages(t *testing.T) {
	if m := scanMessage(scanResult{Unchanged: 1988}); m != "Nothing new: all 1988 files were checked before and have not changed." {
		t.Errorf("got %q", m)
	}
	if m := scanMessage(scanResult{Scanned: 12, Total: 12, Unchanged: 1988}); m != "Scanned 12 files: nothing to remove, 1988 unchanged file(s) skipped." {
		t.Errorf("got %q", m)
	}
	if m := scanMessage(scanResult{Scanned: 0, Total: 5, Unchanged: 3, Stopped: true}); !strings.Contains(m, "STOPPED") {
		t.Errorf("got %q", m)
	}
}
