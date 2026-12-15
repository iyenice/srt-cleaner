package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// FuzzParse: any bytes, any extension — must never panic, and rebuilding
// without drops must give a file that parses back to the same cues.
func FuzzParse(f *testing.F) {
	seeds := []string{
		"1\n00:00:01,000 --> 00:00:02,000\nHi\n",
		"\xef\xbb\xbf1\r\n00:00:01,000 --> 00:00:02,000\r\nDownloaded from YTS.MX\r\n\r\n",
		"WEBVTT\n\nNOTE x\n\n00:01.000 --> 00:02.000\nHello\n",
		"[Events]\nDialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,Hi\n",
		"{1}{2}Hi|there\n{3}{}x\n",
		"-->", "\n\n\n", "", "\xff\xfe", "\xfe\xff\x00a", "1\n-->\n\n2\n-->\n",
		"1\r00:00:01,000 --> 00:00:02,000\rMac line endings\r\r",
	}
	for _, s := range seeds {
		f.Add([]byte(s), uint8(0))
	}
	exts := []string{".srt", ".vtt", ".ass", ".ssa", ".sub"}
	f.Fuzz(func(t *testing.T, b []byte, e uint8) {
		name := "x" + exts[int(e)%len(exts)]
		start := time.Now()
		defer func() {
			if el := time.Since(start); el > 2*time.Second {
				t.Fatalf("slow input (%v, %d bytes): %q", el, len(b), b[:min(len(b), 200)])
			}
		}()
		d, err := Parse(name, b)
		if err != nil {
			return
		}
		for _, c := range d.Cues {
			Classify(c.Text)
		}
		out := d.Build(nil)
		d2, err := Parse(name, out)
		if err != nil {
			t.Fatalf("rebuilt file no longer parses: %v\nin=%q\nout=%q", err, b, out)
		}
		if len(d2.Cues) != len(d.Cues) {
			t.Fatalf("cue count %d -> %d\nin=%q\nout=%q", len(d.Cues), len(d2.Cues), b, out)
		}
		all := map[int]bool{}
		for i := range d.Cues {
			all[i] = true
		}
		// UTF-8 and 8-bit text always writes back byte for byte
		if !strings.HasPrefix(d.Encoding, "utf-16") && !d.reproduces(b) {
			t.Fatalf("%s %s does not reproduce: %q", name, d.Encoding, b)
		}
		if err := verifyRebuild(d, all, d.Build(all), name); err != nil {
			t.Fatalf("dropping every cue fails the safety check: %v\nin=%q", err, b)
		}
		one := map[int]bool{0: true}
		if err := verifyRebuild(d, one, d.Build(one), name); err != nil {
			t.Fatalf("dropping cue 1 fails the safety check: %v\nin=%q", err, b)
		}
	})
}

func TestEdgeCases(t *testing.T) {
	dir := t.TempDir()
	write := func(name, s string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(s), 0o644)
		return p
	}

	// empty, BOM-only, junk: skipped, not crashed
	for name, s := range map[string]string{"empty.srt": "", "bom.srt": "\xef\xbb\xbf", "junk.srt": "hello world", "bin.sub": "\x00\x01\x02\xff"} {
		fr := ScanFile(write(name, s))
		if fr.Skipped == "" || fr.Err != nil || len(fr.Hits) != 0 {
			t.Errorf("%s: %+v", name, fr)
		}
	}

	// no trailing newline, cue without index number, promo in last cue
	p := write("noeol.srt", "1\n00:00:01,000 --> 00:00:02,000\nHello\n\n00:00:03,000 --> 00:00:04,000\nDownloaded from YTS.MX")
	fr := ScanFile(p)
	if len(fr.Hits) != 1 {
		t.Fatalf("noeol hits %d", len(fr.Hits))
	}
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	// the file had no line ending at the end, and still has none
	if got, _ := os.ReadFile(p); string(got) != "1\n00:00:01,000 --> 00:00:02,000\nHello" {
		t.Fatalf("noeol: %q", got)
	}

	// every cue is promo: file becomes empty but valid, not deleted
	p = write("allpromo.srt", "1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX\n\n2\n00:00:03,000 --> 00:00:04,000\nOfficial YIFY movies site: YTS.MX\n")
	fr = ScanFile(p)
	if n, err := CleanFile(fr, CleanOptions{Overwrite: true}); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if st, err := os.Stat(p); err != nil || st.Size() > 2 {
		t.Fatalf("allpromo: %v %v", st, err)
	}

	// UTF-16 BE with BOM
	s := "1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX\n\n2\n00:00:03,000 --> 00:00:04,000\nÇok güzel\n"
	be := []byte{0xFE, 0xFF}
	for _, r := range s {
		be = append(be, byte(r>>8), byte(r))
	}
	p = filepath.Join(dir, "be.srt")
	os.WriteFile(p, be, 0o644)
	fr = ScanFile(p)
	if fr.Encoding != "utf-16be" || len(fr.Hits) != 1 {
		t.Fatalf("be: %+v", fr)
	}
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	// stays UTF-16BE with its BOM (approved 15 Dec 2026: preserve encoding)
	wantBE := []byte{0xFE, 0xFF}
	for _, r := range "1\n00:00:03,000 --> 00:00:04,000\nÇok güzel\n" {
		wantBE = append(wantBE, byte(r>>8), byte(r))
	}
	if got, _ := os.ReadFile(p); !bytes.Equal(got, wantBE) {
		t.Fatalf("be out: %q", got)
	}

	// changed after scan: refuse, leave file alone
	p = write("changed.srt", "1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX\n\n2\n00:00:03,000 --> 00:00:04,000\nHi\n")
	fr = ScanFile(p)
	os.WriteFile(p, []byte("1\n00:00:01,000 --> 00:00:02,000\nSomething else entirely\n"), 0o644)
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); err == nil {
		t.Fatal("changed file should be refused")
	}
	if got, _ := os.ReadFile(p); !strings.Contains(string(got), "Something else") {
		t.Fatal("changed file was modified")
	}

	// nothing ticked: file untouched, no temp files
	p = write("unticked.srt", "1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX\n")
	fr = ScanFile(p)
	fr.Hits[0].Remove = false
	if n, _ := CleanFile(fr, CleanOptions{Overwrite: true}); n != 0 {
		t.Fatal("unticked removed")
	}

	// .bak is made once and never overwritten by a second clean
	orig := "1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX\n\n2\n00:00:03,000 --> 00:00:04,000\nHi\n"
	p = write("bak.srt", orig)
	fr = ScanFile(p)
	CleanFile(fr, CleanOptions{Overwrite: true, Backup: true})
	os.WriteFile(p, []byte(orig), 0o644) // pretend promo came back
	fr = ScanFile(p)
	CleanFile(fr, CleanOptions{Overwrite: true, Backup: true})
	if got, _ := os.ReadFile(p + ".bak"); string(got) != orig {
		t.Fatal("bak changed")
	}

	// read-only file: error, no crash, original intact (not meaningful as root on Linux)
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		ro := filepath.Join(dir, "ro")
		os.Mkdir(ro, 0o755)
		p = filepath.Join(ro, "ro.srt")
		os.WriteFile(p, []byte(orig), 0o644)
		fr = ScanFile(p)
		os.Chmod(ro, 0o555)
		if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); err == nil {
			t.Fatal("read-only should fail")
		}
		os.Chmod(ro, 0o755)
	}

	// no temp files left anywhere
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if strings.HasSuffix(p, ".srtclean-tmp") {
			t.Errorf("temp left: %s", p)
		}
		return nil
	})

	// VTT: header, NOTE and STYLE blocks kept; cue ids kept
	vtt := "WEBVTT\n\nSTYLE\n::cue { color: lime }\n\nNOTE made by x\n\nintro\n00:00:01.000 --> 00:00:02.000\nDownloaded from YTS.MX\n\nc2\n00:00:03.000 --> 00:00:04.000\nHello\n"
	p = write("a.vtt", vtt)
	fr = ScanFile(p)
	CleanFile(fr, CleanOptions{Overwrite: true})
	got, _ := os.ReadFile(p)
	if string(got) != "WEBVTT\n\nSTYLE\n::cue { color: lime }\n\nNOTE made by x\n\nc2\n00:00:03.000 --> 00:00:04.000\nHello\n" {
		t.Fatalf("vtt: %q", got)
	}

	// ASS: Comment lines and styles untouched; dialogue text with commas
	ass := "[V4+ Styles]\nStyle: Default,Arial,20\n\n[Events]\nComment: 0,0:00:00.00,0:00:01.00,Default,,0,0,0,,Downloaded from YTS.MX\nDialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,{\\i1}Downloaded from{\\i0}\\NYTS.MX\nDialogue: 0,0:00:03.00,0:00:04.00,Default,,0,0,0,,Well, well, well.\n"
	p = write("b.ass", ass)
	fr = ScanFile(p)
	if len(fr.Hits) != 1 {
		t.Fatalf("ass hits %d", len(fr.Hits))
	}
	CleanFile(fr, CleanOptions{Overwrite: true})
	got, _ = os.ReadFile(p)
	if strings.Count(string(got), "Dialogue:") != 1 || !strings.Contains(string(got), "Comment:") || !strings.Contains(string(got), "Well, well, well.") {
		t.Fatalf("ass: %s", got)
	}

	// Collect: .clean copies, .bak, @eaDir, #recycle and non-recursive mode
	root := filepath.Join(dir, "lib")
	for _, f := range []string{"m/a.srt", "m/Subs/b.srt", "m/a.clean.srt", "m/a.srt.bak", "@eaDir/c.srt", "#recycle/d.srt", "m/notes.txt", "m/E.SRT"} {
		os.MkdirAll(filepath.Dir(filepath.Join(root, f)), 0o755)
		os.WriteFile(filepath.Join(root, f), []byte("x"), 0o644)
	}
	files, _, _ := Collect([]string{root, filepath.Join(root, "m")}, true, nil) // overlapping roots
	if len(files) != 3 {
		t.Fatalf("collect: %v", files)
	}
	files, _, _ = Collect([]string{filepath.Join(root, "m")}, false, nil)
	if len(files) != 2 {
		t.Fatalf("non-recursive: %v", files)
	}
	_, _, errs := Collect([]string{filepath.Join(dir, "does-not-exist")}, true, nil)
	if len(errs) != 1 {
		t.Fatal("missing root should give one error")
	}
	// cancel stops immediately
	files, _, _ = Collect([]string{root}, true, func() bool { return true })
	if len(files) != 0 {
		t.Fatal("cancel")
	}
}

func TestMergedCuesAndNUL(t *testing.T) {
	dir := t.TempDir()
	// no blank lines between cues: dropping the promo must keep the dialogue
	p := filepath.Join(dir, "merged.srt")
	os.WriteFile(p, []byte("1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX\n2\n00:00:03,000 --> 00:00:04,000\nHello there\n3\n00:00:05,000 --> 00:00:06,000\nBye\n"), 0o644)
	fr := ScanFile(p)
	if len(fr.Hits) != 1 {
		t.Fatalf("merged hits %d", len(fr.Hits))
	}
	CleanFile(fr, CleanOptions{Overwrite: true})
	got, _ := os.ReadFile(p)
	// the cues had no blank lines between them, and still have none
	if string(got) != "1\n00:00:03,000 --> 00:00:04,000\nHello there\n2\n00:00:05,000 --> 00:00:06,000\nBye\n" {
		t.Fatalf("merged: %q", got)
	}
	// VTT header glued to the first cue: header survives
	p = filepath.Join(dir, "glued.vtt")
	os.WriteFile(p, []byte("WEBVTT\n00:01.000 --> 00:02.000\nDownloaded from YTS.MX\n\n00:03.000 --> 00:04.000\nHi\n"), 0o644)
	fr = ScanFile(p)
	CleanFile(fr, CleanOptions{Overwrite: true})
	got, _ = os.ReadFile(p)
	// header survives, followed by the blank line WebVTT needs (the gap after the removed cue)
	if string(got) != "WEBVTT\n\n00:03.000 --> 00:04.000\nHi\n" {
		t.Fatalf("glued: %q", got)
	}
	// zero-padded (interrupted copy): padding trimmed, file still cleaned
	p = filepath.Join(dir, "padded.srt")
	os.WriteFile(p, append([]byte("1\n00:00:01,000 --> 00:00:02,000\nHi\n\n2\n00:00:03,000 --> 00:00:04,000\nDownloaded from YTS.MX\n"), make([]byte, 500)...), 0o644)
	fr = ScanFile(p)
	if len(fr.Hits) != 1 || fr.Skipped != "" {
		t.Fatalf("padded: %+v", fr)
	}
	// the padding is written back as it was: only the promo cue goes
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); !bytes.Equal(got, append([]byte("1\n00:00:01,000 --> 00:00:02,000\nHi\n"), make([]byte, 500)...)) {
		t.Fatalf("padded out: %q", got)
	}
	// NUL in the middle: binary, skipped
	p = filepath.Join(dir, "bin.srt")
	os.WriteFile(p, []byte("1\n00:00:01,000 --> 00:00:02,000\nH\x00i\n"), 0o644)
	if fr = ScanFile(p); fr.Skipped == "" {
		t.Fatal("NUL file not skipped")
	}
	// names that merely contain ".clean." are real subtitles
	if !isSubtitle(`D:\Mr.Clean.Movie.srt`) || isSubtitle(`D:\a.clean.srt`) {
		t.Fatal("isSubtitle .clean.")
	}
}

func TestReplaceFileFallback(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "a.srt")
	os.WriteFile(target, []byte("old"), 0o644)
	tmp := target + ".srtclean-tmp"
	os.WriteFile(tmp, []byte("new"), 0o644)
	if err := replaceFile(tmp, target); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "new" {
		t.Fatal(string(got))
	}
	// tmp missing: original must survive
	os.WriteFile(target, []byte("keep"), 0o644)
	if err := replaceFile(filepath.Join(dir, "missing"), target); err == nil {
		t.Fatal("expected error")
	}
	if got, _ := os.ReadFile(target); string(got) != "keep" {
		t.Fatalf("original lost: %q", got)
	}
}

func TestRelName(t *testing.T) {
	roots := []string{`\\NAS\share\downloads`, `\\NAS\share\downloads\Movie`}
	if r := relName(roots, `\\NAS\share\downloads\Movie\Subs\a.srt`); r != `Subs\a.srt` {
		t.Fatal(r)
	}
	if r := relName(roots, `\\NAS\share\downloads2\a.srt`); r != `\\NAS\share\downloads2\a.srt` {
		t.Fatal(r)
	}
	if r := relName([]string{`D:\`}, `D:\a.srt`); r != `a.srt` {
		t.Fatal(r)
	}
}
