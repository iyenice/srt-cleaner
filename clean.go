package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Hit is a cue the preview shows: promo (ticked) or suspect (unticked).
type Hit struct {
	File    *FileReport
	Cue     Cue
	Verdict Verdict
	Reason  string
	rule    string // Reason before guardRunawayRules added its note
	Remove  bool   // what the user decided in the preview
	State   string // after cleaning: removed / kept / error
}

// FileReport is the scan result for one file. Parsed docs are not kept in
// memory (big NAS libraries); the file is re-read when cleaning.
type FileReport struct {
	Path     string
	Format   string
	Encoding string
	Size     int64
	ModTime  time.Time
	Cues     int    // cues in the file
	SavedAs  string // where CleanFile wrote the result
	Hits     []*Hit
	Err      error
	Skipped  string
	Result   string // filled in after cleaning
	LastErr  string // last failed save that is worth retrying (network, lock, disk full)
}

// Errors that a retry cannot fix: the rows are locked until the next scan.
var (
	errFileChanged = errors.New("file changed since the scan, scan again")
	errReadOnly    = errors.New("file is read-only, not changed (clear Read-only in its Properties to allow cleaning)")
	errUnsafe      = errors.New("safety check failed, file not changed")
	errStranded    = errors.New("could not put the cleaned file in place")
)

// finalErr: true for errors where retrying without a new scan is pointless.
func finalErr(err error) bool {
	return errors.Is(err, errFileChanged) || errors.Is(err, errReadOnly) || errors.Is(err, errUnsafe) || errors.Is(err, errStranded)
}

// skipDir: Synology / Windows housekeeping folders that never hold real subtitles.
func skipDir(name string) bool {
	n := strings.ToLower(name)
	return n == "@eadir" || n == "#recycle" || n == "#snapshot" || n == "$recycle.bin" ||
		n == "system volume information" || n == ".git" || strings.HasPrefix(n, "@")
}

func isSubtitle(path string) bool {
	low := strings.ToLower(filepath.Base(path))
	if !supportedExts[filepath.Ext(low)] {
		return false
	}
	// our own outputs (name.clean.srt, name.clean-2.srt), but not e.g. "Mr.Clean.Movie.srt"
	return !ownCopy.MatchString(strings.TrimSuffix(low, filepath.Ext(low)))
}

// ScanFile classifies every cue in one file.
func ScanFile(path string) *FileReport {
	fr := &FileReport{Path: path}
	st, err := os.Stat(path)
	if err != nil {
		fr.Err = err
		return fr
	}
	fr.Size, fr.ModTime = st.Size(), st.ModTime()
	if st.Size() > 20<<20 {
		fr.Skipped = "larger than 20 MB, not a text subtitle"
		return fr
	}
	b, err := readSubtitle(path)
	if err == errVobSub {
		fr.Skipped = err.Error()
		return fr
	}
	if err != nil {
		fr.Err = err
		return fr
	}
	d, err := Parse(path, b)
	if err != nil {
		fr.Skipped = err.Error()
		return fr
	}
	fr.Format, fr.Encoding = d.Format, d.Encoding
	n := len(d.Cues)
	fr.Cues = n
	for _, c := range d.Cues {
		c = readableCue(d.Encoding, c)
		v, why := Classify(c.Text)
		v, why = safeVerdict(v, why, c, n)
		if v != Keep {
			// copy the text: c.Text points into the whole file, which a
			// preview row would otherwise keep in memory
			c.Text, c.Time = strings.Clone(c.Text), strings.Clone(c.Time)
			for i, x := range c.extra {
				c.extra[i] = strings.Clone(x)
			}
			fr.Hits = append(fr.Hits, &Hit{File: fr, Cue: c, Verdict: v, Reason: why, rule: why, Remove: v == Promo})
		}
	}
	guardRunawayRules(fr)
	return fr
}

var errVobSub = errors.New("picture subtitle (VobSub), there is no text in it")

// readSubtitle reads a file. A .sub file can also hold pictures, often many
// megabytes: its first bytes tell, and the rest is not fetched from the NAS.
func readSubtitle(path string) ([]byte, error) {
	if !strings.EqualFold(filepath.Ext(path), ".sub") {
		return os.ReadFile(path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	head := make([]byte, 4)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	if bytes.Equal(head[:n], []byte{0, 0, 1, 0xBA}) { // MPEG pack header
		return nil, errVobSub
	}
	return io.ReadAll(io.MultiReader(bytes.NewReader(head[:n]), f))
}

// readableCue is the cue as it is judged and shown, see readable.
func readableCue(encoding string, c Cue) Cue {
	if !needsReading(encoding) {
		return c
	}
	c.Text = readable(encoding, c.Text)
	extra := make([]string, len(c.extra))
	for i, x := range c.extra {
		extra[i] = readable(encoding, x)
	}
	c.extra = extra
	return c
}

// safeVerdict lowers "promo" to "check" where removing the whole cue could
// take dialogue along. Everything that ticks a row goes through it: the scan
// and a rule added from the preview. cues is the number of cues in the file.
func safeVerdict(v Verdict, why string, c Cue, cues int) (Verdict, string) {
	if v != Promo {
		return v, why
	}
	// "Subtitles: X" style labels are only promo at the very start or end;
	// in the middle of a film they are usually on-screen text or dialogue
	if positional[why] && c.Index >= 10 && c.Index < cues-max(15, cues/10) {
		return Suspect, why + " (mid-film)"
	}
	// Classify only reads the start of a very long cue
	if len(c.Text) > maxJudged {
		return Suspect, why + " (very long cue: may contain dialogue)"
	}
	// a damaged file can glue the next cue (or loose dialogue) to a promo
	// cue: then show it, never tick it
	if timingInText.MatchString(c.Text) {
		return Suspect, why + " (also holds a timing line: may contain another cue)"
	}
	// in a file written in capitals every word looks like a name
	if t := plainText(c.Text); nameReasons[why] && len(strings.Fields(t)) > 3 && t == strings.ToUpper(t) {
		return Suspect, why + " (all in capitals: may be dialogue)"
	}
	// your own rules and the help cards of streaming services ("If you are
	// struggling. More information at …") are meant for the whole cue
	if !strings.HasPrefix(why, userRulePrefix) && why != moreInfoReason && why != infoCardReason && holdsDialogue(c.Text) {
		return Suspect, why + " (also holds a line that looks like dialogue)"
	}
	// every block after a blank line must be promo on its own
	for _, x := range c.extra {
		if v2, _ := Classify(x); v2 != Promo {
			return Suspect, why + " (text after a blank line is not promo)"
		}
	}
	return v, why
}

// holdsDialogue: a cue of several lines where one line is no advert by itself
// and reads like speech: it starts with a dash, ends like a sentence, or
// follows a complete credit. Lines of an advert ("to remove all ads from …")
// do not.
func holdsDialogue(text string) bool {
	var lines []string
	for _, l := range strings.FieldsFunc(lineBreaks.Replace(text), func(r rune) bool { return r == '\n' }) {
		if plainText(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) < 2 {
		return false
	}
	afterCredit := false // the line before is a credit with its name
	nameNext := false    // the line before ends with "by" or ":"
	for _, l := range lines {
		wasNameNext := nameNext
		nameNext = false
		v, why := Classify(l)
		if v == Keep {
			p := plainText(l)
			if aboutSubtitles.MatchString(p) {
				continue // "Do you want subtitles for any video?" above a site name
			}
			if dialogueDash.MatchString(p) || !wasNameNext && (afterCredit && !strings.Contains(p, "@") || sentenceEnd.MatchString(p)) {
				return true
			}
		}
		if namesNobody.MatchString(plainText(l)) || strings.Contains(l, "@") {
			afterCredit, nameNext = false, namesNobody.MatchString(plainText(l))
			continue
		}
		afterCredit = v == Promo && (why == creditLabel || why == foreignCreditReason || why == weakCreditReason || why == "credit line")
	}
	return false
}

var (
	lineBreaks   = strings.NewReplacer(`\N`, "\n", `\n`, "\n", "|", "\n", "\r", "\n")
	dialogueDash = regexp.MustCompile(`^[-–—]\s*[\p{L}¿¡]`)
	// adverts talk about subtitles; people in films hardly ever do
	aboutSubtitles = regexp.MustCompile(`(?i)\bsubtitles?\b|altyaz|\bvip\s+member|(iyi|İyi)\s+seyirler\b|\benjoy\s+(the|your)\s+(movie|film|show|episode)\b`)
	namesNobody    = regexp.MustCompile(`(?i)(\bby|[:：])$`)
	sentenceEnd    = regexp.MustCompile(`[.?!…]["'”»]?$`)
)

// guardRunawayRules: one of your own "remove" rules that hits many lines of a
// single file is probably too broad (a common word). Those rows are shown but
// not ticked, so nothing is removed without you looking.
func guardRunawayRules(fr *FileReport) {
	count := map[string]int{}
	for _, h := range fr.Hits {
		if strings.HasPrefix(h.rule, userRulePrefix) {
			count[h.rule]++
		}
	}
	limit := max(5, fr.Cues/20)
	for _, h := range fr.Hits {
		// rows that are cleaned, or already marked, stay as they are
		if n := count[h.rule]; n > limit && h.State == "" && h.Reason == h.rule {
			h.Verdict, h.Remove = Suspect, false
			h.Reason += fmt.Sprintf(" (matched %d lines in this file, not ticked)", n)
		}
	}
}

// ownCopy: the name (without extension) of a cleaned copy.
var ownCopy = regexp.MustCompile(`[^/\\]\.clean(-[0-9]+)?$`)

// CleanOptions mirrors the two save modes of the old app.
type CleanOptions struct {
	Overwrite bool        // false = write name.clean.ext next to the original
	Backup    bool        // with Overwrite: keep name.ext.bak (an older one stays, see writeBackup)
	Undo      *undoWriter // with Overwrite: keeps the originals so the clean can be undone
}

// CleanFile removes the ticked cues. Returns how many were removed.
func CleanFile(fr *FileReport, o CleanOptions) (int, error) {
	drop := map[int]bool{}
	for _, h := range fr.Hits {
		if h.Remove {
			drop[h.Cue.Index] = true
		}
	}
	if len(drop) == 0 {
		return 0, nil
	}
	st, err := os.Stat(fr.Path)
	if err != nil {
		return 0, err
	}
	if st.Size() != fr.Size || !st.ModTime().Equal(fr.ModTime) {
		return 0, errFileChanged
	}
	// overwrite mode never clears Read-only: that protection is yours
	if o.Overwrite && st.Mode().Perm()&0o200 == 0 {
		return 0, errReadOnly
	}
	b, err := os.ReadFile(fr.Path)
	if err != nil {
		return 0, err
	}
	d, err := Parse(fr.Path, b)
	if err != nil {
		// it parsed at the scan, so it has changed since
		return 0, fmt.Errorf("%w (%v)", errFileChanged, err)
	}
	// everything but the removed cues must come back byte-for-byte: encoding,
	// byte-order mark, line endings, blank lines. If this file cannot, leave it.
	if !d.reproduces(b) {
		return 0, fmt.Errorf("%w: its %s text cannot be written back exactly (invalid or damaged characters?)", errUnsafe, d.Encoding)
	}
	// safety: the cue at each index must still be the one the user saw
	for i := range drop {
		if i >= len(d.Cues) {
			return 0, errFileChanged
		}
	}
	for _, h := range fr.Hits {
		if h.Remove && readable(d.Encoding, d.Cues[h.Cue.Index].Text) != h.Cue.Text {
			return 0, errFileChanged
		}
	}
	out := d.Build(drop)
	// read the result back before it replaces anything: it must hold exactly
	// the cues that were not ticked, with the same timing and text
	if err := verify(d, drop, out, fr.Path); err != nil {
		return 0, fmt.Errorf("%w: %v", errUnsafe, err)
	}

	target := fr.Path
	if !o.Overwrite {
		ext := filepath.Ext(fr.Path)
		target = strings.TrimSuffix(fr.Path, ext) + ".clean" + ext
		// a copy with other content may hold your own edits: keep it and use
		// the next free number
		for n := 2; ; n++ {
			tst, err := os.Lstat(target)
			if err != nil || !tst.Mode().IsRegular() || tst.Mode().Perm()&0o200 == 0 {
				break // free, or refused below
			}
			if old, err := os.ReadFile(target); err != nil {
				return 0, fmt.Errorf("cannot read %s: %w", filepath.Base(target), err)
			} else if bytes.Equal(old, out) {
				fr.SavedAs = target
				return len(drop), nil // this very copy is there already
			}
			target = fmt.Sprintf("%s.clean-%d%s", strings.TrimSuffix(fr.Path, ext), n, ext)
		}
	} else if o.Backup {
		if err := writeBackup(fr.Path, b); err != nil {
			return 0, err
		}
	}
	// never replace a read-only .clean copy, or anything that is not a plain file
	if !o.Overwrite {
		if tst, err := os.Lstat(target); err == nil {
			if !tst.Mode().IsRegular() {
				return 0, fmt.Errorf("%w: %s exists and is not a plain file", errUnsafe, filepath.Base(target))
			}
			if tst.Mode().Perm()&0o200 == 0 {
				return 0, fmt.Errorf("%w: %s", errReadOnly, filepath.Base(target))
			}
		}
	}
	var before func() error
	if o.Overwrite && o.Undo != nil {
		before = func() error {
			var lines []string
			for _, h := range fr.Hits {
				if h.Remove {
					lines = append(lines, short(h.Cue.Text, 120))
				}
			}
			if err := o.Undo.add(fr.Path, b, out, lines); err != nil {
				return fmt.Errorf("could not save the undo copy, file not changed: %w", err)
			}
			return nil
		}
	}
	nst, err := swapIn(fr.Path, target, b, out, st, before)
	if err != nil {
		return 0, err
	}
	if o.Overwrite && nst != nil {
		fr.Size, fr.ModTime = nst.Size(), nst.ModTime()
	}
	fr.SavedAs = target
	return len(drop), nil
}

// swapIn writes out next to target and puts it in place. source is the file
// that was read (the same as target when overwriting); it must still hold
// exactly was, with the size and time of st, right before the swap. before
// runs when everything else is ready. After an error target is unchanged, or
// kept aside as .srtclean-old (errStranded).
func swapIn(source, target string, was, out []byte, st os.FileInfo, before func() error) (os.FileInfo, error) {
	tmp, old := sideNames(target)
	// an -old file from an interrupted save may hold the only copy of an
	// original: never overwrite or delete it, let the user look first
	if _, err := os.Lstat(old); err == nil {
		return nil, fmt.Errorf("%w: %s is left over from an interrupted save; check it, then delete it", errUnsafe, filepath.Base(old))
	}
	done, err := writeTemp(tmp, out, st.Mode().Perm())
	if err != nil {
		return nil, err
	}
	defer done()
	fail := func(err error) (os.FileInfo, error) {
		os.Remove(tmp)
		return nil, err
	}
	if err := hook("written"); err != nil {
		return fail(err)
	}
	if before != nil {
		if err := before(); err != nil {
			return fail(err)
		}
	}
	// last look: someone may have saved the file while it was being cleaned.
	// Compare the bytes too: some shares keep modified times only to 2 seconds.
	nst, err := os.Stat(source)
	if err != nil {
		return fail(err)
	}
	if nst.Size() != st.Size() || !nst.ModTime().Equal(st.ModTime()) {
		return fail(errFileChanged)
	}
	if now, err := os.ReadFile(source); err != nil {
		return fail(err)
	} else if !bytes.Equal(now, was) {
		return fail(errFileChanged)
	}
	if err := replaceFile(tmp, target); err != nil {
		if _, serr := os.Stat(target); serr == nil {
			os.Remove(tmp) // original is still in place; the temp copy is not needed
		}
		return nil, err
	}
	nst, err = os.Stat(target)
	if err != nil {
		return nil, nil // the swap itself is done
	}
	return nst, nil
}

// maxPlainName: NAS systems allow 255 bytes for a file name, 143 in an
// encrypted Synology folder. Longer names get shorter ones for the temp files.
const maxPlainName = 120

// sideNames returns the names used while target is being replaced: the new
// content, and the original if it has to be moved aside. They always stand
// next to target and show its name, or the start of it.
func sideNames(target string) (tmp, old string) {
	dir, name := filepath.Split(target)
	if len(name) > maxPlainName {
		cut := 60
		for !utf8.RuneStart(name[cut]) {
			cut--
		}
		name = strings.TrimRight(name[:cut], " .") + "~" + hashOf([]byte(name))[:12]
	}
	return dir + name + ".srtclean-tmp", dir + name + ".srtclean-old"
}

// ownTemps are the temp files of the saves that are running now. The same file
// can be in the list twice (as Z:\… and as \\server\…), so a temp file that is
// found is compared by what it is, not by its path.
var ownTemps = struct {
	sync.Mutex
	files map[string]os.FileInfo
}{files: map[string]os.FileInfo{}}

// writeTemp creates tmp, fills it and flushes it to disk. The returned func is
// called when the save is over. An unfinished copy that a crash left behind is
// replaced: writeTemp is only used while the file that was read is in place and
// no -old file exists, so such a copy is worth nothing.
func writeTemp(tmp string, b []byte, perm os.FileMode) (done func(), err error) {
	f, err := createTemp(tmp, perm)
	if err != nil {
		return nil, err
	}
	done = func() {
		ownTemps.Lock()
		delete(ownTemps.files, tmp)
		ownTemps.Unlock()
	}
	if err := fillSynced(f, b, perm); err != nil {
		os.Remove(tmp)
		done()
		return nil, err
	}
	return done, nil
}

func createTemp(tmp string, perm os.FileMode) (*os.File, error) {
	// one at a time: between looking and creating, no other save may come in
	ownTemps.Lock()
	defer ownTemps.Unlock()
	if st, err := os.Lstat(tmp); err == nil {
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: %s exists and is not a plain file", errUnsafe, filepath.Base(tmp))
		}
		for _, own := range ownTemps.files {
			if os.SameFile(own, st) {
				return nil, fmt.Errorf("this file is being saved already (is its folder in the list twice?): %s", filepath.Base(tmp))
			}
		}
		if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("cannot remove %s, left over from an interrupted save: %w", filepath.Base(tmp), err)
		}
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm|0o200)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		os.Remove(tmp)
		return nil, err
	}
	ownTemps.files[tmp] = st
	return f, nil
}

// verify is verifyRebuild; a variable so a test can prove that a save really
// depends on it.
var verify = verifyRebuild

// verifyRebuild parses the rebuilt file and checks that it holds exactly the
// kept cues of d, in order, with unchanged timing and text.
func verifyRebuild(d *Doc, drop map[int]bool, out []byte, name string) error {
	var want []Cue
	for _, c := range d.Cues {
		if !drop[c.Index] {
			want = append(want, c)
		}
	}
	text, err := decodeAs(out, d.Encoding, d.bom)
	if err != nil {
		return fmt.Errorf("cleaned file is not valid %s: %v", d.Encoding, err)
	}
	d2, err := parseText(name, text, d.Encoding, d.bom)
	if err != nil {
		if len(want) == 0 && errors.Is(err, errNoCues) {
			return nil // every cue was removed
		}
		return fmt.Errorf("cleaned file does not parse: %v", err)
	}
	if !d2.reproduces(out) {
		return fmt.Errorf("cleaned file cannot be read back as %s without changes", d.Encoding)
	}
	if len(d2.Cues) != len(want) {
		return fmt.Errorf("cleaned file has %d cues, expected %d", len(d2.Cues), len(want))
	}
	for i, c := range want {
		if d2.Cues[i].Text != c.Text || d2.Cues[i].Time != c.Time {
			return fmt.Errorf("cue %d would change", c.Index+1)
		}
	}
	return nil
}

// writeBackup keeps the original as name.ext.bak. An existing backup with
// other content (an older original) is never replaced: then the new one is
// name.ext.2.bak and so on. It is written to a temp file and renamed,
// so a backup that failed half-way (full disk) can never be taken for a good one.
func writeBackup(path string, b []byte) error {
	bak := path + ".bak"
	for n := 2; ; n++ {
		st, err := os.Lstat(bak)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return fmt.Errorf("cannot check backup, file not changed: %v", err)
		}
		if !st.Mode().IsRegular() {
			return fmt.Errorf("%w: %s exists and is not a plain file", errUnsafe, filepath.Base(bak))
		}
		old, err := os.ReadFile(bak)
		if err != nil {
			return fmt.Errorf("cannot check backup, file not changed: %v", err)
		}
		if bytes.Equal(old, b) {
			return nil // backed up already
		}
		bak = fmt.Sprintf("%s.%d.bak", path, n)
	}
	tmp, _ := sideNames(bak)
	done, err := writeTemp(tmp, b, 0o644)
	if err != nil {
		return fmt.Errorf("backup failed, file not changed: %w", err)
	}
	defer done()
	if err := os.Rename(tmp, bak); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("backup failed, file not changed: %v", err)
	}
	return nil
}

// writeAtomic replaces p (settings, your rules) so that a crash or power cut
// leaves either the old or the new content, never an empty file.
func writeAtomic(p string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	os.Remove(tmp) // our own leftover: these files can always be written again
	err := writeSynced(tmp, b, 0o644)
	if err == nil {
		err = os.Rename(tmp, p)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// writeSynced creates p (it must not exist yet) and flushes it to disk.
func writeSynced(p string, b []byte, perm os.FileMode) error {
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm|0o200)
	if err != nil {
		return err
	}
	return fillSynced(f, b, perm)
}

// fillSynced writes b to a new file, flushes it to disk and closes it, before
// it is swapped in, so a power cut cannot leave an empty file in place of the
// subtitle. perm is the original's permission bits.
func fillSynced(f *os.File, b []byte, perm os.FileMode) error {
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	// keep the original's permission bits (not narrowed by the umask)
	return os.Chmod(f.Name(), perm|0o200)
}

// replaceFile swaps the cleaned temp file in. Some SMB shares refuse
// rename-over-existing; the fallback moves the original aside first and puts
// it back if anything fails, so a file is never lost.
func replaceFile(tmp, target string) error {
	if err := hook("replace"); err == nil {
		if err := os.Rename(tmp, target); err == nil {
			return nil
		}
	}
	_, old := sideNames(target)
	if _, err := os.Lstat(old); err == nil {
		return fmt.Errorf("%w: %s appeared during the save", errUnsafe, filepath.Base(old))
	}
	if err := os.Rename(target, old); err != nil {
		if os.IsNotExist(err) {
			return os.Rename(tmp, target)
		}
		return err
	}
	if err := hook("aside"); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		if rerr := os.Rename(old, target); rerr != nil {
			return fmt.Errorf("%w; original kept as %s and cleaned copy as %s: %v", errStranded, filepath.Base(old), filepath.Base(tmp), err)
		}
		return err
	}
	// the cleaned file is in place; the original copy may be briefly held by a
	// virus scanner or player. If it stays, the next scan lists it.
	for i := 0; i < 3 && os.Remove(old) != nil; i++ {
		time.Sleep(200 * time.Millisecond)
	}
	return nil
}

// timingInText: a timestamp like 00:00:03,000 or 0:01:02.50 inside cue text.
var timingInText = regexp.MustCompile(`\d:\d\d[:.,]\d\d`)

// testHook lets the Windows qualification tests stop a save at a given stage
// (written, replace, aside), as a crash or a failing rename would. It is
// always nil in the app.
var testHook func(stage string) error

func hook(stage string) error {
	if testHook == nil {
		return nil
	}
	return testHook(stage)
}

// nameReasons: reasons that rest on recognising a name by its capital letters.
var nameReasons = map[string]bool{creditLabel: true, weakCreditReason: true, foreignCreditReason: true}

// positional: reasons that only count as promo near the start or end of a file.
var positional = map[string]bool{creditLabel: true, moreInfoReason: true, weakCreditReason: true, promoCodeReason: true, foreignCreditReason: true}
