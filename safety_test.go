package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// File-safety behaviour added in the 15 Dec audit.

const promoSRT = "1\r\n00:00:02,000 --> 00:00:07,000\r\nDownloaded from YTS.BZ\r\n\r\n2\r\n00:00:08,000 --> 00:00:09,000\r\nHello there.\r\n"

func scanned(t *testing.T, name, body string) (string, *FileReport) {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p, ScanFile(p)
}

func TestReadOnlyIsRefused(t *testing.T) {
	p, fr := scanned(t, "ro.srt", promoSRT)
	os.Chmod(p, 0o444)
	defer os.Chmod(p, 0o644)
	_, err := CleanFile(fr, CleanOptions{Overwrite: true})
	if !errors.Is(err, errReadOnly) || !finalErr(err) {
		t.Fatalf("want errReadOnly, got %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != promoSRT {
		t.Error("read-only file was changed")
	}
	if st, _ := os.Stat(p); st.Mode().Perm()&0o200 != 0 {
		t.Error("read-only flag was cleared")
	}
	// writing a .clean copy next to it is fine
	if n, err := CleanFile(fr, CleanOptions{Overwrite: false}); err != nil || n != 1 {
		t.Fatalf("copy mode: %d %v", n, err)
	}
}

func TestChangedFileIsRefused(t *testing.T) {
	p, fr := scanned(t, "c.srt", promoSRT)
	changed := strings.Replace(promoSRT, "Hello", "HELLO", 1)
	os.WriteFile(p, []byte(changed), 0o644)
	os.Chtimes(p, time.Now().Add(time.Minute), time.Now().Add(time.Minute))
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); !errors.Is(err, errFileChanged) || !finalErr(err) {
		t.Fatalf("want errFileChanged, got %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != changed {
		t.Error("changed file was overwritten")
	}
}

func TestTransientErrorKeepsOriginalAndCanRetry(t *testing.T) {
	p, fr := scanned(t, "t.srt", promoSRT)
	// a directory where the temp file must go makes the write fail, like a full disk or a dropped share
	os.Mkdir(p+".srtclean-tmp", 0o755)
	_, err := CleanFile(fr, CleanOptions{Overwrite: true})
	if err == nil || finalErr(err) {
		t.Fatalf("want a retryable error, got %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != promoSRT {
		t.Fatal("original changed after a failed save")
	}
	os.Remove(p + ".srtclean-tmp")
	if n, err := CleanFile(fr, CleanOptions{Overwrite: true}); err != nil || n != 1 {
		t.Fatalf("retry: %d %v", n, err)
	}
}

func TestSafetyCheckCatchesBadOutput(t *testing.T) {
	d, _ := Parse("x.srt", []byte(promoSRT))
	drop := map[int]bool{0: true}
	good := d.Build(drop)
	if err := verifyRebuild(d, drop, good, "x.srt"); err != nil {
		t.Fatalf("good output rejected: %v", err)
	}
	for _, bad := range []string{
		strings.Replace(string(good), "Hello there.", "Hello", 1),        // text changed
		strings.Replace(string(good), "00:00:08,000", "00:00:18,000", 1), // timing changed
		"", // emptied
		string(good) + "\r\n3\r\n00:00:10,000 --> 00:00:11,000\r\nExtra\r\n", // cue added
	} {
		if err := verifyRebuild(d, drop, []byte(bad), "x.srt"); err == nil {
			t.Errorf("bad output accepted: %q", bad)
		}
	}
}

func TestCleanIsIdempotentAndCleanFilesUntouched(t *testing.T) {
	p, fr := scanned(t, "i.srt", promoSRT)
	if n, err := CleanFile(fr, CleanOptions{Overwrite: true}); err != nil || n != 1 {
		t.Fatalf("clean: %d %v", n, err)
	}
	after, _ := os.ReadFile(p)
	st1, _ := os.Stat(p)
	fr2 := ScanFile(p)
	if len(fr2.Hits) != 0 {
		t.Fatalf("cleaned file still has hits: %+v", fr2.Hits[0])
	}
	if n, err := CleanFile(fr2, CleanOptions{Overwrite: true}); err != nil || n != 0 {
		t.Fatalf("second clean: %d %v", n, err)
	}
	st2, _ := os.Stat(p)
	if b, _ := os.ReadFile(p); string(b) != string(after) || !st2.ModTime().Equal(st1.ModTime()) {
		t.Error("a file with nothing to remove was rewritten")
	}
}

func TestLeftoversAndLinksAreNotScanned(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.srt"), []byte(promoSRT), 0o644)
	os.WriteFile(filepath.Join(dir, "b.srt.srtclean-old"), []byte(promoSRT), 0o644)
	os.WriteFile(filepath.Join(dir, "c.srt.srtclean-tmp"), []byte("x"), 0o644)
	if err := os.Symlink(filepath.Join(dir, "a.srt"), filepath.Join(dir, "link.srt")); err != nil {
		t.Skip("no symlinks here")
	}
	files, hidden, errs := Collect([]string{dir}, true, nil)
	if len(files) != 1 || filepath.Base(files[0]) != "a.srt" {
		t.Errorf("files: %v", files)
	}
	if len(hidden) != 1 || filepath.Base(hidden[0]) != "link.srt" {
		t.Errorf("link not set aside: %v", hidden)
	}
	if len(errs) != 2 {
		t.Errorf("leftovers not reported: %v", errs)
	}
}

func TestRunawayCustomRuleIsNotTicked(t *testing.T) {
	withRulesDir(t)
	customRules.Store(parseUserRules("remove: dialogue\n"))
	fr := scanText(t, film(200, 0, ""))
	if len(fr.Hits) == 0 {
		t.Fatal("rule matched nothing")
	}
	for _, h := range fr.Hits {
		if h.Remove || h.Verdict != Promo && h.Verdict != Suspect {
			t.Fatalf("runaway rule row ticked: %+v", h)
		}
	}
	if !strings.Contains(fr.Hits[0].Reason, "not ticked") {
		t.Errorf("reason does not explain: %q", fr.Hits[0].Reason)
	}
	// a narrow rule that hits one line is still ticked
	customRules.Store(parseUserRules("remove: acme subs\n"))
	fr = scanText(t, film(200, 50, "Acme Subs presents"))
	if len(fr.Hits) != 1 || !fr.Hits[0].Remove {
		t.Errorf("narrow rule not ticked: %+v", fr.Hits)
	}
}
