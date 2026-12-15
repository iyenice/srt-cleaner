package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Hit is a cue the preview shows: promo (ticked) or suspect (unticked).
type Hit struct {
	File    *FileReport
	Cue     Cue
	Verdict Verdict
	Reason  string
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
	Hits     []*Hit
	Err      error
	Skipped  string
	Result   string // filled in after cleaning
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
	// our own outputs (name.clean.srt), but not e.g. "Mr.Clean.Movie.srt"
	return !strings.HasSuffix(low, ".clean"+filepath.Ext(low))
}

// Collect lists subtitle files under the given folders/files.
// Hidden/system files and folders, and macOS "._name" leftovers, are not
// scanned (Explorer doesn't show them either); they are returned in hidden.
func Collect(roots []string, recursive bool, cancel func() bool) (files, hidden []string, errs []error) {
	seen := map[string]bool{}
	add := func(p string) {
		k := strings.ToLower(filepath.Clean(p))
		if !seen[k] {
			seen[k] = true
			files = append(files, p)
		}
	}
	for _, root := range roots {
		st, err := os.Stat(root)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %v", root, err))
			continue
		}
		if !st.IsDir() {
			if isSubtitle(root) {
				add(root)
			}
			continue
		}
		filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
			if cancel != nil && cancel() {
				return filepath.SkipAll
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %v", p, err))
				if de != nil && de.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if de.IsDir() {
				if p != root && (!recursive || skipDir(de.Name()) || isHidden(de)) {
					return filepath.SkipDir
				}
				return nil
			}
			if isSubtitle(p) {
				if strings.HasPrefix(de.Name(), "._") || isHidden(de) {
					hidden = append(hidden, p)
					return nil
				}
				add(p)
			}
			return nil
		})
	}
	sort.Strings(files)
	sort.Strings(hidden)
	return files, hidden, errs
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
	b, err := os.ReadFile(path)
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
	tail := max(15, n/10)
	for _, c := range d.Cues {
		v, why := Classify(c.Text)
		// "Subtitles: X" style labels are only promo at the very start or end;
		// in the middle of a film they are usually on-screen text or dialogue
		if v == Promo && positional[why] && c.Index >= 10 && c.Index < n-tail {
			v, why = Suspect, why+" (mid-film)"
		}
		if v != Keep {
			// copy the text: c.Text points into the whole file, which a
			// preview row would otherwise keep in memory
			c.Text, c.Time = strings.Clone(c.Text), strings.Clone(c.Time)
			fr.Hits = append(fr.Hits, &Hit{File: fr, Cue: c, Verdict: v, Reason: why, Remove: v == Promo})
		}
	}
	return fr
}

// CleanOptions mirrors the two save modes of the old app.
type CleanOptions struct {
	Overwrite bool // false = write name.clean.ext next to the original
	Backup    bool // with Overwrite: keep name.ext.bak (never replaced once made)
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
		return 0, fmt.Errorf("file changed since the scan, scan again")
	}
	b, err := os.ReadFile(fr.Path)
	if err != nil {
		return 0, err
	}
	d, err := Parse(fr.Path, b)
	if err != nil {
		return 0, err
	}
	// safety: the cue at each index must still be the one the user saw
	for i := range drop {
		if i >= len(d.Cues) {
			return 0, fmt.Errorf("file changed since the scan, scan again")
		}
	}
	for _, h := range fr.Hits {
		if h.Remove && d.Cues[h.Cue.Index].Text != h.Cue.Text {
			return 0, fmt.Errorf("file changed since the scan, scan again")
		}
	}
	out := d.Build(drop)

	target := fr.Path
	if !o.Overwrite {
		ext := filepath.Ext(fr.Path)
		target = strings.TrimSuffix(fr.Path, ext) + ".clean" + ext
	} else if o.Backup {
		bak := fr.Path + ".bak"
		if _, err := os.Stat(bak); os.IsNotExist(err) {
			if err := os.WriteFile(bak, b, 0o644); err != nil {
				return 0, fmt.Errorf("backup failed, file not changed: %v", err)
			}
		} else if err != nil {
			return 0, fmt.Errorf("cannot check backup, file not changed: %v", err)
		}
	}
	tmp := target + ".srtclean-tmp"
	if err := os.WriteFile(tmp, out, 0o644); err != nil {
		os.Remove(tmp)
		return 0, err
	}
	if err := replaceFile(tmp, target); err != nil {
		if _, serr := os.Stat(target); serr == nil {
			os.Remove(tmp) // original is still in place; the temp copy is not needed
		}
		return 0, err
	}
	if o.Overwrite {
		if nst, err := os.Stat(target); err == nil {
			fr.Size, fr.ModTime = nst.Size(), nst.ModTime()
		}
	}
	return len(drop), nil
}

// replaceFile swaps the cleaned temp file in. Some SMB shares refuse
// rename-over-existing; the fallback moves the original aside first and puts
// it back if anything fails, so a file is never lost.
func replaceFile(tmp, target string) error {
	if err := os.Rename(tmp, target); err == nil {
		return nil
	}
	old := target + ".srtclean-old"
	if err := os.Rename(target, old); err != nil {
		if os.IsNotExist(err) {
			return os.Rename(tmp, target)
		}
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		if rerr := os.Rename(old, target); rerr != nil {
			return fmt.Errorf("could not replace the file; original kept as %s and cleaned copy as %s: %v", filepath.Base(old), filepath.Base(tmp), err)
		}
		return err
	}
	os.Remove(old)
	return nil
}

// positional: reasons that only count as promo near the start or end of a file.
var positional = map[string]bool{creditLabel: true, moreInfoReason: true, weakCreditReason: true, promoCodeReason: true}
