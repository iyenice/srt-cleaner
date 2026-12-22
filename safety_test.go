package main

import (
	"errors"
	"fmt"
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
	// the save fails after the temp file is written, like a full disk or a dropped share
	testHook = func(stage string) error {
		if stage == "written" {
			return errors.New("simulated: the network name is no longer available")
		}
		return nil
	}
	_, err := CleanFile(fr, CleanOptions{Overwrite: true})
	testHook = nil
	if err == nil || finalErr(err) {
		t.Fatalf("want a retryable error, got %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != promoSRT {
		t.Fatal("original changed after a failed save")
	}
	if _, err := os.Stat(p + ".srtclean-tmp"); err == nil {
		t.Fatal("temp file left behind")
	}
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

// Only an -old file can hold an original. (An unfinished -tmp copy is removed,
// see TestUnfinishedCopyIsReplaced.)
func TestLeftoverFromEarlierSaveIsNeverOverwritten(t *testing.T) {
	for _, suffix := range []string{".srtclean-old"} {
		p, fr := scanned(t, "l.srt", promoSRT)
		os.WriteFile(p+suffix, []byte("ORIGINAL FROM A CRASH"), 0o644)
		_, err := CleanFile(fr, CleanOptions{Overwrite: true})
		if !errors.Is(err, errUnsafe) {
			t.Fatalf("%s: want refusal, got %v", suffix, err)
		}
		if b, _ := os.ReadFile(p + suffix); string(b) != "ORIGINAL FROM A CRASH" {
			t.Fatalf("%s: leftover was changed", suffix)
		}
		if b, _ := os.ReadFile(p); string(b) != promoSRT {
			t.Fatalf("%s: file changed", suffix)
		}
	}
}

func TestChangeDuringSaveIsRefused(t *testing.T) {
	p, fr := scanned(t, "r.srt", promoSRT)
	edited := strings.Replace(promoSRT, "Hello there.", "Edited elsewhere!", 1)
	testHook = func(stage string) error {
		if stage == "written" { // another computer saves the file right now
			os.WriteFile(p, []byte(edited), 0o644)
			os.Chtimes(p, time.Now().Add(time.Hour), time.Now().Add(time.Hour))
		}
		return nil
	}
	_, err := CleanFile(fr, CleanOptions{Overwrite: true})
	testHook = nil
	if !errors.Is(err, errFileChanged) {
		t.Fatalf("want errFileChanged, got %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != edited {
		t.Fatal("the other computer's edit was overwritten")
	}
	if _, err := os.Stat(p + ".srtclean-tmp"); err == nil {
		t.Fatal("temp file left behind")
	}
}

// TestDiskFullKeepsOriginal: a real full filesystem (RX_SMALLFS = a small
// tmpfs, Linux/root only). The temp file cannot be written: nothing changes.
func TestDiskFullKeepsOriginal(t *testing.T) {
	dir := os.Getenv("RX_SMALLFS")
	if dir == "" {
		t.Skip("set RX_SMALLFS to a small tmpfs")
	}
	var sb strings.Builder
	sb.WriteString("1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX\n\n")
	for i := 2; sb.Len() < 40000; i++ {
		fmt.Fprintf(&sb, "%d\n00:01:01,000 --> 00:01:02,000\nSome ordinary dialogue line here.\n\n", i)
	}
	p := filepath.Join(dir, "full.srt")
	if err := os.WriteFile(p, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	fr := ScanFile(p)
	_, err := CleanFile(fr, CleanOptions{Overwrite: true})
	t.Logf("err=%v final=%v", err, finalErr(err))
	if err == nil || finalErr(err) {
		t.Fatal("want a retryable error")
	}
	if b, _ := os.ReadFile(p); string(b) != sb.String() {
		t.Fatal("original changed on a full disk")
	}
	if _, err := os.Stat(p + ".srtclean-tmp"); err == nil {
		t.Fatal("temp file left behind")
	}
	os.Remove(p)
}
