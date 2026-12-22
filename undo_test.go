package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func cleanWithUndo(t *testing.T, files ...string) string {
	t.Helper()
	u := newUndoWriter(time.Now())
	defer u.close()
	for _, p := range files {
		if n, err := CleanFile(ScanFile(p), CleanOptions{Overwrite: true, Undo: u}); n == 0 || err != nil {
			t.Fatal(p, n, err)
		}
	}
	return u.path
}

// Whatever the encoding: after undo the file is byte for byte what it was.
func TestUndoGivesTheOriginalBack(t *testing.T) {
	withRulesDir(t)
	dir := t.TempDir()
	want := map[string]string{}
	var files []string
	for name, b := range map[string][]byte{
		"a.srt": []byte(promoSRT), "utf16.srt": encode16(promoSRT, false, true), "utf16be.srt": encode16(promoSRT, true, false),
		"tr.srt":               []byte("1\r\n00:00:01,000 --> 00:00:02,000\r\n\xc7eviren: Mehmet Kaya\r\n\r\n2\r\n00:00:03,000 --> 00:00:04,000\r\n\xddyi\r\n"),
		"İçerik ve boşluk.srt": []byte(promoSRT),
	} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, b, 0o644)
		want[p] = string(b)
		files = append(files, p)
	}
	log := cleanWithUndo(t, files...)
	es, err := readUndo(log)
	if err != nil || len(es) != len(files) || !reflect.DeepEqual(listUndo(), []string{log}) {
		t.Fatal(len(es), err, listUndo())
	}
	for _, e := range es {
		if readAll(t, e.Path) == want[e.Path] {
			t.Error("setup: not cleaned", e.Path)
		}
		if len(e.Lines) == 0 {
			t.Error("no removed lines listed")
		}
		if err := e.restore(); err != nil {
			t.Error(e.Path, err)
		}
		if readAll(t, e.Path) != want[e.Path] {
			t.Errorf("%s is not what it was", e.Path)
		}
		if err := e.restore(); !errors.Is(err, errUndoNothing) {
			t.Errorf("second undo: %v", err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*srtclean*")); len(left) != 0 {
		t.Error("left over:", left)
	}
}

func TestUndoNeverReplacesANewerFile(t *testing.T) {
	withRulesDir(t)
	p := filepath.Join(t.TempDir(), "a.srt")
	os.WriteFile(p, []byte(promoSRT), 0o644)
	es, _ := readUndo(cleanWithUndo(t, p))
	os.WriteFile(p, []byte("my new version"), 0o644)
	if err := es[0].restore(); !errors.Is(err, errUndoChanged) || readAll(t, p) != "my new version" {
		t.Errorf("%v, file %q", err, readAll(t, p))
	}
	os.Remove(p)
	if err := es[0].restore(); err == nil {
		t.Error("restored a deleted file")
	}
	os.WriteFile(p, nil, 0o644)
	if err := es[0].restore(); !errors.Is(err, errUndoChanged) {
		t.Error(err)
	}
}

func TestUndoRespectsReadOnlyAndLateEdits(t *testing.T) {
	withRulesDir(t)
	p := filepath.Join(t.TempDir(), "a.srt")
	os.WriteFile(p, []byte(promoSRT), 0o644)
	es, _ := readUndo(cleanWithUndo(t, p))
	os.Chmod(p, 0o444)
	if err := es[0].restore(); !errors.Is(err, errReadOnly) {
		t.Error(err)
	}
	os.Chmod(p, 0o644)
	testHook = func(s string) error {
		if s == "written" {
			os.WriteFile(p, []byte("edited meanwhile"), 0o644)
		}
		return nil
	}
	defer func() { testHook = nil }()
	if err := es[0].restore(); !errors.Is(err, errFileChanged) || readAll(t, p) != "edited meanwhile" {
		t.Error(err, readAll(t, p))
	}
}

// No undo copy, no change: a full disk or a missing folder must stop the save.
func TestNoUndoCopyMeansNoChange(t *testing.T) {
	withRulesDir(t)
	os.WriteFile(undoDir(), []byte("a file where the folder should be"), 0o644)
	p := filepath.Join(t.TempDir(), "a.srt")
	os.WriteFile(p, []byte(promoSRT), 0o644)
	_, err := CleanFile(ScanFile(p), CleanOptions{Overwrite: true, Undo: newUndoWriter(time.Now())})
	if err == nil || finalErr(err) || readAll(t, p) != promoSRT {
		t.Errorf("err %v (must be one to retry), changed: %v", err, readAll(t, p) != promoSRT)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(p), "*srtclean*")); len(left) != 0 {
		t.Error("left over:", left)
	}
}

// The undo copy is on disk before the subtitle is replaced.
func TestUndoCopyComesFirst(t *testing.T) {
	withRulesDir(t)
	p := filepath.Join(t.TempDir(), "a.srt")
	os.WriteFile(p, []byte(promoSRT), 0o644)
	u := newUndoWriter(time.Now())
	defer u.close()
	seen := false
	testHook = func(s string) error {
		if s == "replace" {
			es, _ := readUndo(u.path)
			b, err := []byte(nil), error(nil)
			if len(es) == 1 {
				b, err = es[0].original()
			}
			seen = err == nil && string(b) == promoSRT
		}
		return nil
	}
	defer func() { testHook = nil }()
	if _, err := CleanFile(ScanFile(p), CleanOptions{Overwrite: true, Undo: u}); err != nil {
		t.Fatal(err)
	}
	if !seen {
		t.Error("no undo copy at the moment of the swap")
	}
}

// A crash or a damaged disk may cost the last entry, not the others.
func TestDamagedUndoFile(t *testing.T) {
	withRulesDir(t)
	dir := t.TempDir()
	var files []string
	for i := 0; i < 3; i++ {
		p := filepath.Join(dir, fmt.Sprintf("%d.srt", i))
		os.WriteFile(p, []byte(promoSRT), 0o644)
		files = append(files, p)
	}
	log := cleanWithUndo(t, files...)
	whole, _ := os.ReadFile(log)
	all, _ := readUndo(log)
	for cut := 0; cut <= len(whole); cut += 7 {
		os.WriteFile(log, whole[:cut], 0o644)
		es, err := readUndo(log)
		if err != nil {
			t.Fatal(err)
		}
		for i, e := range es {
			if b, err := e.original(); err != nil || string(b) != promoSRT || e.Path != all[i].Path {
				t.Fatalf("cut at %d: entry %d: %v", cut, i, err)
			}
		}
	}
	bad := append([]byte{}, whole...)
	bad[all[0].offset+20] ^= 0xff
	os.WriteFile(log, bad, 0o644)
	es, _ := readUndo(log)
	cleaned := readAll(t, files[0])
	if err := es[0].restore(); err == nil || readAll(t, files[0]) != cleaned {
		t.Error("a damaged copy was put back")
	}
	if err := es[1].restore(); err != nil {
		t.Error("the entry after a damaged one:", err)
	}
}

func TestPruneUndoKeepsTheNewest(t *testing.T) {
	withRulesDir(t)
	os.MkdirAll(undoDir(), 0o755)
	for i := 1; i <= 5; i++ {
		os.WriteFile(filepath.Join(undoDir(), fmt.Sprintf("2026-01-0%d_00-00-00.undo", i)), make([]byte, 100), 0o644)
	}
	os.WriteFile(filepath.Join(undoDir(), "notes.txt"), nil, 0o644)
	names := func() string {
		var s []string
		for _, p := range listUndo() {
			s = append(s, filepath.Base(p)[8:10])
		}
		return strings.Join(s, " ")
	}
	pruneUndo(4, 1000)
	if got := names(); got != "05 04 03 02" {
		t.Error(got)
	}
	pruneUndo(4, 250)
	if got := names(); got != "05 04" {
		t.Error(got)
	}
	pruneUndo(0, 0)
	if got := names(); got != "05" {
		t.Error(got)
	}
	if _, err := os.Stat(filepath.Join(undoDir(), "notes.txt")); err != nil {
		t.Error("deleted a file of yours")
	}
}

func TestTwoCleansInOneSecond(t *testing.T) {
	withRulesDir(t)
	now := time.Now()
	for i := 0; i < 3; i++ {
		u := newUndoWriter(now)
		if err := u.add("x", []byte("a"), []byte("b"), nil); err != nil {
			t.Fatal(err)
		}
		u.close()
	}
	if l := listUndo(); len(l) != 3 || !strings.HasSuffix(l[0], "-3.undo") {
		t.Error(l)
	}
}

func TestSkipFolders(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"films/a.srt", "backup-cold/b.srt", "films/Backup-Cold/c.srt", "misc/ebooks/d.srt", "misc/e.srt", "films/not-backup-cold/f.srt"} {
		p := filepath.Join(root, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	list := func(roots []string, skip ...string) string {
		prog := &listProgress{}
		files, _, _ := collect(roots, true, nil, prog, nil, newSkipList(skip))
		var s []string
		for _, f := range files {
			s = append(s, strings.TrimSuffix(filepath.Base(f), ".srt"))
		}
		return fmt.Sprintf("%s (%d)", strings.Join(s, ""), len(prog.skippedDirs()))
	}
	r := []string{root}
	for _, c := range []struct{ got, want string }{
		{list(r), "bcafde (0)"},
		{list(r, "BACKUP-cold"), "afde (2)"},
		{list(r, filepath.Join(root, "misc", "ebooks")+string(filepath.Separator)), "bcafe (1)"},
		{list(r, strings.ToUpper(filepath.Join(root, "backup-cold"))), "cafde (1)"},
		{list([]string{filepath.Join(root, "backup-cold")}, "backup-cold"), "b (0)"}, // added by hand
		{list(r, "", " ", "*", `\`, "."), "bcafde (0)"},
	} {
		if sorted(c.got) != sorted(c.want) {
			t.Errorf("got %s, want %s", c.got, c.want)
		}
	}
	if got := cleanSkipEntries([]string{` "C:\a\" `, `c:\A`, "x", "X/", "", `C:\`}); !reflect.DeepEqual(got, []string{`C:\a`, "x", `C:\`}) {
		t.Errorf("%q", got)
	}
}

func TestUnmatchedSkipEntries(t *testing.T) {
	skipped := []string{`\\nas\media\Backup-Cold`, `\\nas\media\misc\ebooks`}
	got := unmatched([]string{"backup-cold", `\\NAS\media\misc\ebooks\`, "ebook", `Z:\misc\ebooks`}, skipped)
	if !reflect.DeepEqual(got, []string{"ebook", `Z:\misc\ebooks`}) {
		t.Errorf("%q", got)
	}
}

func sorted(s string) string {
	name, rest, _ := strings.Cut(s, " ")
	b := []byte(name)
	for i := range b {
		for j := i + 1; j < len(b); j++ {
			if b[j] < b[i] {
				b[i], b[j] = b[j], b[i]
			}
		}
	}
	return string(b) + rest
}

func TestDamagedSettingsAreKept(t *testing.T) {
	withRulesDir(t)
	os.WriteFile(settingsPath(), []byte(`{"roots": ["\\nas\films",]}`), 0o644)
	if s := loadSettings(); len(s.Roots) != 0 {
		t.Error(s.Roots)
	}
	if !strings.Contains(readAll(t, settingsPath()+".damaged"), "films") {
		t.Error("lost")
	}
}

func TestUndoOddFileName(t *testing.T) {
	withRulesDir(t)
	name := "bad\xff\xed\xa0\x80name.srt" // not valid Unicode; JSON alone would change it
	u := newUndoWriter(time.Now())
	if err := u.add(name, []byte("a"), []byte("b"), nil); err != nil {
		t.Fatal(err)
	}
	u.close()
	es, err := readUndo(u.path)
	if err != nil || len(es) != 1 || es[0].Path != name {
		t.Errorf("%v %q", err, es)
	}
}

func TestUndoMessages(t *testing.T) {
	for _, c := range []struct {
		r    restoreResult
		want string
	}{
		{restoreResult{Done: 2, Todo: 2, Restored: 2}, "Undo done: 2 file(s) restored."},
		{restoreResult{Done: 3, Todo: 5, Restored: 1, Same: 1, Failed: 1, Stopped: true}, "Undo stopped after 3 of 5 files: 1 file(s) restored, 1 already as before the clean, 1 NOT restored (reasons in the Log tab)."},
	} {
		if got := restoreMessage(c.r); got != c.want {
			t.Error(got)
		}
	}
	if got := undoName(`x/2026-12-22_04-39-12-2.undo`); got != "22 December 2026, 04:39:12 no. 2" {
		t.Error(got)
	}
}

// Whatever is in an undo file: no crash, no endless loop, and never a wrong original.
func FuzzReadUndo(f *testing.F) {
	f.Add([]byte("{\"packed\":9223372036854775807}\n"))
	f.Add([]byte("{\"path\":\"a\",\"packed\":3}\nabc{\"packed\":-1}\n"))
	f.Add([]byte{0, '\n'})
	f.Fuzz(func(t *testing.T, b []byte) {
		p := filepath.Join(t.TempDir(), "x.undo")
		os.WriteFile(p, b, 0o644)
		es, _ := readUndo(p)
		end := int64(0)
		for _, e := range es {
			if e.offset <= end || e.offset+e.Packed > int64(len(b)) {
				t.Fatalf("entry outside the file: %+v", e)
			}
			end = e.offset + e.Packed
			if got, err := e.original(); err == nil && hashOf(got) != e.Before {
				t.Fatal("wrong original")
			}
		}
	})
}

// The disk with the app is full: the subtitle on the NAS stays as it is, and
// the entries that were saved before can still be used.
func TestUndoDiskFull(t *testing.T) {
	small := os.Getenv("RX_SMALLFS")
	if small == "" {
		t.Skip("set RX_SMALLFS")
	}
	withRulesDir(t)
	dataDirPath = small
	defer os.RemoveAll(undoDir())
	u := newUndoWriter(time.Now())
	defer u.close()
	noise := make([]byte, 20000)
	seed := uint32(1)
	for i := range noise {
		seed = seed*1664525 + 1013904223
		noise[i] = byte(seed >> 24)
	}
	saved, full := 0, 0
	for i := 0; i < 8; i++ {
		noise[0] = byte(i)
		if err := u.add(fmt.Sprint(i), noise, nil, nil); err == nil {
			saved++
		} else if full++; finalErr(err) {
			t.Error("a full disk must be an error that can be retried")
		}
	}
	es, err := readUndo(u.path)
	if saved == 0 || full == 0 || err != nil || len(es) != saved {
		t.Fatalf("saved %d, full %d, readable %d, %v", saved, full, len(es), err)
	}
	for _, e := range es {
		if _, err := e.original(); err != nil {
			t.Error(err)
		}
	}
}

// A copy that unpacks fine but is not the original must not be put back.
func TestUndoChecksTheCopy(t *testing.T) {
	withRulesDir(t)
	p := filepath.Join(t.TempDir(), "a.srt")
	os.WriteFile(p, []byte(promoSRT), 0o644)
	es, _ := readUndo(cleanWithUndo(t, p))
	cleaned := readAll(t, p)
	es[0].Before = hashOf([]byte("something else"))
	if err := es[0].restore(); err == nil || readAll(t, p) != cleaned {
		t.Error("put back a copy that is not the original")
	}
}
