package main

// Regression tests written by the independent reviewer of 15 Dec 2026
// (review of baseline-0.4.1..audit-0.4.1). Each reproduced a confirmed defect
// and fails if it comes back. Adapted only where the fix deliberately behaves
// differently from the reviewer's first expectation (noted inline).

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func rxBuild(t *testing.T, name, in string, drop ...int) string {
	t.Helper()
	d, err := Parse(name, []byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if !d.reproduces([]byte(in)) {
		t.Fatal("does not reproduce")
	}
	m := map[int]bool{}
	for _, i := range drop {
		m[i] = true
	}
	out := d.Build(m)
	if err := verifyRebuild(d, m, out, name); err != nil {
		t.Logf("verifyRebuild refused: %v", err)
	}
	return string(out)
}

// R1: dropping the second of two glued cues deletes the blank line that
// separated it from the next kept cue: kept cues end up glued together.
func TestReview_BugGluedDropLosesBlankLine(t *testing.T) {
	in := "1\n00:00:01,000 --> 00:00:02,000\nHello\n2\n00:00:03,000 --> 00:00:04,000\nPROMO\n\n3\n00:00:05,000 --> 00:00:06,000\nBye\n"
	want := "1\n00:00:01,000 --> 00:00:02,000\nHello\n\n2\n00:00:05,000 --> 00:00:06,000\nBye\n"
	got := rxBuild(t, "a.srt", in, 1)
	if got != want {
		t.Errorf("glued drop:\n got %q\nwant %q", got, want)
	}
}

// R2: same defect from a realistic input: double UTF-8 BOM makes the first
// index line "\uFEFF1" a separate non-cue part glued to cue 1.
func TestReview_BugDoubleBOMOrphanIndex(t *testing.T) {
	in := "\xEF\xBB\xBF" + "\uFEFF" + "1\r\n00:00:01,000 --> 00:00:02,000\r\nDownloaded from YTS.MX\r\n\r\n2\r\n00:00:03,000 --> 00:00:04,000\r\nHello\r\n\r\n3\r\n00:00:05,000 --> 00:00:06,000\r\nBye\r\n"
	got := rxBuild(t, "b.srt", in, 0)
	t.Logf("got %q", got)
	if strings.Contains(got, "\uFEFF1\r\n1\r\n") {
		t.Errorf("orphan index line left glued to next cue: %q", got)
	}
}

// R3: VTT header glued to first cue; dropping that cue glues header to cue 2.
func TestReview_BugVTTHeaderGlued(t *testing.T) {
	in := "WEBVTT\n00:00:01.000 --> 00:00:02.000\nPROMO\n\n00:00:03.000 --> 00:00:04.000\nHello\n"
	got := rxBuild(t, "c.vtt", in, 0)
	want := "WEBVTT\n\n00:00:03.000 --> 00:00:04.000\nHello\n"
	if got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

// R4: a following cue with a malformed timing arrow is merged into the promo
// cue before it and dropped with it.
func TestReview_MalformedNextCueMergedIntoPromo(t *testing.T) {
	in := "1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX\n\n2\n00:00:03,000 -> 00:00:04,000\nI love you, Mary.\n\n3\n00:00:05,000 --> 00:00:06,000\nBye\n"
	p, fr := scanned(t, "d.srt", in)
	for _, h := range fr.Hits {
		t.Logf("hit idx=%d verdict=%v remove=%v text=%q", h.Cue.Index, h.Verdict, h.Remove, h.Cue.Text)
	}
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	t.Logf("after: %q", b)
	if !strings.Contains(string(b), "I love you, Mary.") {
		t.Errorf("dialogue of malformed cue removed together with promo")
	}
	for _, h := range fr.Hits {
		if strings.Contains(h.Cue.Text, "Mary") && h.Remove {
			t.Errorf("cue holding dialogue was ticked: %q", h.Cue.Text)
		}
	}
}

// R5: "-->" inside dialogue creates a phantom cue; renumbering then shifts
// the index of later cues although nothing before them was removed.
func TestReview_BugPhantomCueShiftsNumbers(t *testing.T) {
	in := "1\n00:00:01,000 --> 00:00:02,000\nGo -->\nthere\n\n2\n00:00:03,000 --> 00:00:04,000\nHi\n\n3\n00:00:05,000 --> 00:00:06,000\nPROMO\n"
	d, _ := Parse("e.srt", []byte(in))
	t.Logf("cues: %d", len(d.Cues))
	got := rxBuild(t, "e.srt", in, len(d.Cues)-1)
	if !strings.Contains(got, "\n\n2\n00:00:03") {
		t.Errorf("index of untouched cue changed: %q", got)
	}
}

// R6: copy mode silently replaces an existing name.clean.srt.
func TestReview_CopyModeOverwritesExistingCleanFile(t *testing.T) {
	p, fr := scanned(t, "f.srt", promoSRT)
	clean := strings.TrimSuffix(p, ".srt") + ".clean.srt"
	os.WriteFile(clean, []byte("USER FILE"), 0o444)
	_, err := CleanFile(fr, CleanOptions{})
	b, _ := os.ReadFile(clean)
	t.Logf("err=%v clean=%q", err, b)
	if string(b) != "USER FILE" {
		t.Errorf("existing (read-only) .clean.srt overwritten")
	}
	ents, _ := os.ReadDir(filepath.Dir(p))
	for _, e := range ents {
		t.Logf("dir: %s", e.Name())
	}
}

// R7: a dangling symlink at name.bak is followed: the backup is written to
// the link target, outside the subtitle's folder.
func TestReview_BackupFollowsDanglingSymlink(t *testing.T) {
	p, fr := scanned(t, "g.srt", promoSRT)
	elsewhere := filepath.Join(t.TempDir(), "elsewhere.txt")
	if err := os.Symlink(elsewhere, p+".bak"); err != nil {
		t.Skip(err)
	}
	// fixed behaviour: a .bak that is not a plain file stops the save
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true, Backup: true}); err == nil {
		t.Error("save went ahead with a link at the backup path")
	}
	if _, err := os.Stat(elsewhere); err == nil {
		t.Errorf("backup written through dangling symlink to %s", elsewhere)
	}
}

// R8: original file mode is not kept (tmp is created 0644 & umask).
func TestReview_ModeNotPreserved(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix mode bits on Windows")
	}
	p, fr := scanned(t, "h.srt", promoSRT)
	os.Chmod(p, 0o660)
	st, _ := os.Stat(p)
	fr.ModTime = st.ModTime()
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	st, _ = os.Stat(p)
	if st.Mode().Perm() != 0o660 {
		t.Errorf("mode changed 0660 -> %o", st.Mode().Perm())
	}
}

// R9: invariant checks on every single-cue drop: kept output must be a
// byte-subsequence of the input (renumber off) and must not glue two kept
// parts that were separated by a blank line in the original.
func rxCheck(t *testing.T, name string, in []byte) {
	d, err := Parse(name, in)
	if err != nil || !d.reproduces(in) {
		return
	}
	if len(d.Cues) > 60 {
		return
	}
	for i := range d.Cues {
		drop := map[int]bool{i: true}
		out := d.build(drop, false)
		if err := verifyRebuild(d, drop, d.Build(drop), name); err != nil {
			continue // refused: safe
		}
		if !isSubseq(out, in) {
			t.Fatalf("drop %d: output not a subsequence\n in %q\nout %q", i, in, out)
		}
		if len(out) > len(in) {
			t.Fatalf("drop %d grew file", i)
		}
		// every non-cue part's bytes must survive
		for _, p := range d.parts {
			if p.cue < 0 && !bytes.Contains(out, []byte(strings.TrimRight(d.src[p.start:p.end], "\r\n"))) && d.Encoding != "utf-16le" && d.Encoding != "utf-16be" {
				t.Fatalf("drop %d lost non-cue part %q\n in %q\nout %q", i, d.src[p.start:p.end], in, out)
			}
		}
		// glue: count blank-line separated blocks; dropping one cue must not
		// reduce kept-part separators
		glued := false
		for k := 1; k < len(d.parts); k++ {
			if strings.Count(d.src[d.parts[k-1].end:d.parts[k].start], "\n") < 2 {
				glued = true
			}
		}
		if (d.Format == "srt" || d.Format == "vtt") && !glued {
			sepIn := gaps(d)
			d2, err := Parse(name, out)
			sepOut := 0
			if err != nil {
				continue
			}
			sepOut = gaps(d2)
			if sepOut < sepIn-1 && !strings.Contains(d.Cues[i].Text, "\n\n") {
				t.Fatalf("drop %d removed more than one blank-line separator (%d -> %d)\n in %q\nout %q", i, sepIn, sepOut, in, out)
			}
		}
	}
}

func isSubseq(a, b []byte) bool {
	j := 0
	for i := 0; i < len(b) && j < len(a); i++ {
		if a[j] == b[i] {
			j++
		}
	}
	return j == len(a)
}

func FuzzReviewBuild(f *testing.F) {
	f.Add([]byte("1\n00:00:01,000 --> 00:00:02,000\nA\n2\n00:00:03,000 --> 00:00:04,000\nB\n\n3\n00:00:05,000 --> 00:00:06,000\nC\n"), uint8(0))
	f.Add([]byte(promoSRT), uint8(1))
	f.Add([]byte("WEBVTT\n\nNOTE x\n\n00:00:01.000 --> 00:00:02.000\nA\n\nSTYLE\n::cue{}\n\n00:00:03.000 --> 00:00:04.000\nB\n"), uint8(2))
	f.Add([]byte("[Events]\nDialogue: 0,0:00:01.00,0:00:02.00,D,,0,0,0,,A\nDialogue: 0,0:00:03.00,0:00:04.00,D,,0,0,0,,B"), uint8(3))
	f.Fuzz(func(t *testing.T, b []byte, k uint8) {
		names := []string{"x.srt", "x.vtt", "x.vtt", "x.ass", "x.sub"}
		name := names[int(k)%len(names)]
		rxCheck(t, name, b)
		if k&0x80 != 0 { // also as UTF-16
			d, _, _ := decode(b)
			_ = d
			rxCheck(t, name, encode16(string(b), k&0x40 != 0, k&0x20 != 0))
		}
	})
}

func TestReview_Samples(t *testing.T) {
	dir := os.Getenv("SRTCLEAN_SAMPLES")
	if dir == "" {
		t.Skip()
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		d, err := Parse(e.Name(), b)
		if err != nil {
			t.Logf("%s: %v", e.Name(), err)
			continue
		}
		if !d.reproduces(b) {
			t.Logf("%s: refused (not reproducible) enc=%s", e.Name(), d.Encoding)
			continue
		}
		// UTF-16 conversions of the sample must also reproduce
		for _, be := range []bool{false, true} {
			for _, bom := range []bool{false, true} {
				if d.Encoding == "8-bit" {
					continue
				}
				u := encode16(d.src, be, bom)
				d2, err := Parse(e.Name(), u)
				if err != nil || !d2.reproduces(u) || len(d2.Cues) != len(d.Cues) {
					t.Errorf("%s utf16 be=%v bom=%v: err=%v", e.Name(), be, bom, err)
				}
			}
		}
		rxCheck(t, e.Name(), b)
	}
}

func gaps(d *Doc) int {
	n := 0
	for k := 1; k < len(d.parts); k++ {
		if strings.Count(d.src[d.parts[k-1].end:d.parts[k].start], "\n") >= 2 {
			n++
		}
	}
	return n
}

// R10: attachToLastCue copies the cue's whole line slice and text for every
// loose block: quadratic time/memory on a file with one cue and many
// blank-separated text blocks (scan of a 20 MB-limit file).
func TestReview_AttachQuadratic(t *testing.T) {
	for _, n := range []int{5000, 10000, 20000} {
		var sb strings.Builder
		sb.WriteString("1\n00:00:01,000 --> 00:00:02,000\nA\n")
		for i := 0; i < n; i++ {
			sb.WriteString("\nxx\n")
		}
		in := []byte(sb.String())
		st := time.Now()
		Parse("q.srt", in)
		el := time.Since(st)
		t.Logf("blocks=%d bytes=%d parse=%v", n, len(in), el)
		if el > 2*time.Second {
			t.Errorf("parse too slow (quadratic?): %v", el)
		}
	}
}

// R11: a backup write that fails part-way (disk full) leaves a truncated
// .bak; the error is retryable, and the retry trusts the existing .bak and
// replaces the original. Needs RX_SMALLFS = a 64 KiB tmpfs (remounted to 1 MiB).
func TestReview_TruncatedBackupTrustedOnRetry(t *testing.T) {
	dir := os.Getenv("RX_SMALLFS")
	if dir == "" {
		t.Skip("set RX_SMALLFS")
	}
	var sb strings.Builder
	sb.WriteString("1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX\n\n")
	for i := 2; sb.Len() < 36000; i++ {
		sb.WriteString(strconv.Itoa(i) + "\n00:01:01,000 --> 00:01:02,000\nSome ordinary dialogue line here.\n\n")
	}
	orig := sb.String()
	p := filepath.Join(dir, "big.srt")
	if err := os.WriteFile(p, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // leave the small disk as it was for the next test
		os.Remove(p)
		os.Remove(p + ".bak")
		exec.Command("mount", "-o", "remount,size=64k", dir).Run()
	})
	fr := ScanFile(p)
	_, err := CleanFile(fr, CleanOptions{Overwrite: true, Backup: true})
	bak, _ := os.ReadFile(p + ".bak")
	t.Logf("first: err=%v final=%v bak=%d of %d bytes", err, finalErr(err), len(bak), len(orig))
	if out, e := exec.Command("mount", "-o", "remount,size=1m", dir).CombinedOutput(); e != nil {
		t.Fatalf("remount: %v %s", e, out)
	}
	_, err = CleanFile(fr, CleanOptions{Overwrite: true, Backup: true})
	bak, _ = os.ReadFile(p + ".bak")
	now, _ := os.ReadFile(p)
	t.Logf("retry: err=%v bak=%d orig=%d now=%d", err, len(bak), len(orig), len(now))
	if err == nil && string(bak) != orig {
		t.Errorf("original replaced while the only backup is truncated (%d of %d bytes)", len(bak), len(orig))
	}
}

// R12: in glued cues a dialogue line that is just a number is taken as the
// next cue's index and is dropped with it.
func TestReview_GluedNumberLineDropped(t *testing.T) {
	in := "1\n00:00:01,000 --> 00:00:02,000\nHow many?\n42\n00:00:03,000 --> 00:00:04,000\nPROMO\n"
	got := rxBuild(t, "n.srt", in, 1)
	if !strings.Contains(got, "42") {
		t.Errorf("dialogue line \"42\" removed: %q", got)
	}
}

// Re-verification findings of the same reviewer (N3-N5).

// N3: two loose blocks after a promo cue, the first promo-like, the second
// dialogue: the dialogue must not be removed.
func TestReview_ExtraWithPromoAndDialogue(t *testing.T) {
	in := "1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX\n\nVisit www.yts.mx\n\nI love you, Mary.\n\n2\n00:00:05,000 --> 00:00:06,000\nBye\n"
	p, fr := scanned(t, "x.srt", in)
	for _, h := range fr.Hits {
		if h.Remove {
			t.Errorf("ticked: %q (%s)", h.Cue.Text, h.Reason)
		}
	}
	CleanFile(fr, CleanOptions{Overwrite: true})
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), "Mary") {
		t.Errorf("dialogue removed: %q", b)
	}
}

// N4: a no-break space around the arrow is still a timing line.
func TestReview_NBSPArrow(t *testing.T) {
	in := "1\n00:00:01,000 --> 00:00:02,000\nHello\n\n2\n00:00:03,000 --> 00:00:04,000\nDownloaded from YTS.MX\n\n3\n00:00:05,000 --> 00:00:06,000\nBye\n"
	d, err := Parse("s.srt", []byte(in))
	if err != nil || len(d.Cues) != 3 || d.Cues[0].Text != "Hello" {
		t.Fatalf("cues: %v %+v", err, d.Cues)
	}
}

// N5: a leftover temp file of an interrupted backup does not stop the next one.
func TestReview_LeftoverBackupTempIsReplaced(t *testing.T) {
	p, fr := scanned(t, "b.srt", promoSRT)
	os.WriteFile(p+".bak.srtclean-tmp", []byte("x"), 0o644)
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true, Backup: true}); err != nil {
		t.Fatal(err)
	}
	if readAll(t, p+".bak") != promoSRT {
		t.Error("backup is not the original")
	}
	if _, err := os.Stat(p + ".bak.srtclean-tmp"); err == nil {
		t.Error("leftover still there")
	}
}

// N2: a number said in dialogue inside glued cues, when the first cue has no
// index line, stays with its cue.
func TestReview_GluedNoIndexNumber(t *testing.T) {
	in := "00:00:01,000 --> 00:00:02,000\nHow many?\n42\n00:00:03,000 --> 00:00:04,000\nPROMO\n"
	if got := rxBuild(t, "n.srt", in, 1); !strings.Contains(got, "42") {
		t.Errorf("dialogue '42' removed: %q", got)
	}
}
