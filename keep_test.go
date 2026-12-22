package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readAll(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// "Keep a .bak backup" must leave a backup of the file as it is now, also when
// an older .bak is there; the older one stays.
func TestBackupOfTheCurrentFile(t *testing.T) {
	p, fr := scanned(t, "a.srt", promoSRT)
	for i, old := range []string{"older original", "another"} {
		os.WriteFile(p+[]string{".bak", ".2.bak"}[i], []byte(old), 0o644)
	}
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true, Backup: true}); err != nil {
		t.Fatal(err)
	}
	if readAll(t, p+".bak") != "older original" || readAll(t, p+".2.bak") != "another" || readAll(t, p+".3.bak") != promoSRT {
		t.Error("older backups must stay and the current file must be backed up")
	}
	// the same content again needs no further backup
	os.WriteFile(p, []byte(promoSRT), 0o644)
	if _, err := CleanFile(rescan(p), CleanOptions{Overwrite: true, Backup: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + ".4.bak"); err == nil {
		t.Error("a second backup of the same content")
	}
}

func rescan(p string) *FileReport { return ScanFile(p) }

// A cleaned copy you edited is never replaced: the new copy gets a number.
func TestEditedCleanCopyStays(t *testing.T) {
	p, fr := scanned(t, "a.srt", promoSRT)
	dir := filepath.Dir(p)
	c1, c2, c3 := filepath.Join(dir, "a.clean.srt"), filepath.Join(dir, "a.clean-2.srt"), filepath.Join(dir, "a.clean-3.srt")
	if _, err := CleanFile(fr, CleanOptions{}); err != nil || fr.SavedAs != c1 {
		t.Fatal(err, fr.SavedAs)
	}
	cleaned := readAll(t, c1)
	// same result again: nothing new
	if _, err := CleanFile(rescan(p), CleanOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(c2); err == nil {
		t.Error("a second copy with the same content")
	}
	os.WriteFile(c1, []byte("my own edits"), 0o644)
	fr = rescan(p)
	if _, err := CleanFile(fr, CleanOptions{}); err != nil || fr.SavedAs != c2 {
		t.Fatal(err, fr.SavedAs)
	}
	if readAll(t, c1) != "my own edits" || readAll(t, c2) != cleaned {
		t.Error("the edited copy was replaced")
	}
	if _, err := os.Stat(c3); err == nil {
		t.Error("too many copies")
	}
	files, _, _ := Collect([]string{dir}, true, nil)
	if len(files) != 1 || !strings.HasSuffix(files[0], "a.srt") {
		t.Errorf("copies are scanned: %v", files)
	}
	for _, name := range []string{"Mr.Clean.2.srt", "Mr.Clean-Up.srt", "clean-2.srt"} {
		if !isSubtitle(name) {
			t.Errorf("%s is a film, not a copy", name)
		}
	}
}
