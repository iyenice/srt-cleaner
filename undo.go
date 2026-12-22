package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Undo: before a clean replaces a file, the original goes into one undo file
// for that clean (undo\2026-12-22_04-39-12.undo next to the exe). The file only
// grows: a line of JSON, then the original, compressed. Each entry is on disk
// before its subtitle is replaced, and an entry cut short by a crash is the
// last one, so all others can still be read.

const (
	undoExt      = ".undo"
	undoKeepRuns = 20        // cleans that can be undone
	undoKeepSize = 300 << 20 // and at most this many bytes; the newest always stays
)

// undoEntry is one cleaned file.
type undoEntry struct {
	Path    string   `json:"path"`
	RawPath []byte   `json:"raw_path,omitempty"` // when the name is not valid Unicode, which JSON would change
	Lines   []string `json:"lines"`              // the removed cues, shortened, to show what was removed
	Before  string   `json:"before"`             // SHA-256 of the original
	After   string   `json:"after"`              // SHA-256 of the cleaned file
	Packed  int64    `json:"packed"`             // bytes that follow
	offset  int64    // where they start
	undoLog string   // the undo file
}

func undoDir() string { return filepath.Join(dataDir(), "undo") }

func hashOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// undoWriter writes the undo file of one clean. The file is made with the
// first entry, so a clean that changes nothing leaves none.
type undoWriter struct {
	mu   sync.Mutex // several files are cleaned at a time
	path string
	f    *os.File
	size int64 // end of the last complete entry
}

func newUndoWriter(now time.Time) *undoWriter {
	return &undoWriter{path: filepath.Join(undoDir(), now.Format("2006-01-02_15-04-05")+undoExt)}
}

func (u *undoWriter) add(path string, before, after []byte, lines []string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.f == nil {
		if err := os.MkdirAll(undoDir(), 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(u.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		for n := 2; errors.Is(err, os.ErrExist) && n < 100; n++ { // two cleans in one second
			u.path = strings.TrimSuffix(u.path, undoExt)
			if n > 2 {
				u.path = u.path[:strings.LastIndex(u.path, "-")]
			}
			u.path += fmt.Sprintf("-%d%s", n, undoExt)
			f, err = os.OpenFile(u.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		}
		if err != nil {
			return err
		}
		u.f = f
	}
	var packed bytes.Buffer
	z, _ := gzip.NewWriterLevel(&packed, gzip.BestSpeed)
	z.Write(before)
	if err := z.Close(); err != nil {
		return err
	}
	e := undoEntry{Path: path, Lines: lines, Before: hashOf(before), After: hashOf(after), Packed: int64(packed.Len())}
	if !utf8.ValidString(path) {
		e.RawPath = []byte(path)
	}
	head, err := json.Marshal(e)
	if err != nil {
		return err
	}
	rec := append(append(head, '\n'), packed.Bytes()...)
	_, err = u.f.WriteAt(rec, u.size)
	if err == nil {
		err = u.f.Sync()
	}
	if err != nil {
		u.f.Truncate(u.size) // a half entry must not hide the ones after it
		return err
	}
	u.size += int64(len(rec))
	return nil
}

func (u *undoWriter) close() {
	if u != nil && u.f != nil {
		u.f.Close()
		u.f = nil
	}
}

// listUndo returns the undo files, newest first.
func listUndo() []string {
	ents, _ := os.ReadDir(undoDir())
	var out []string
	for _, e := range ents {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), undoExt) {
			out = append(out, filepath.Join(undoDir(), e.Name()))
		}
	}
	sort.Slice(out, func(i, j int) bool { return undoLess(out[j], out[i]) })
	return out
}

// undoLess: older first; "…-12.undo" is older than "…-12-2.undo".
func undoLess(a, b string) bool {
	a, b = strings.TrimSuffix(filepath.Base(a), undoExt), strings.TrimSuffix(filepath.Base(b), undoExt)
	return a < b
}

// undoName is the date of a clean, as shown to the user.
func undoName(p string) string {
	n := strings.TrimSuffix(filepath.Base(p), undoExt)
	if len(n) >= 19 {
		if t, err := time.Parse("2006-01-02_15-04-05", n[:19]); err == nil {
			return t.Format("2 January 2006, 15:04:05") + strings.Replace(n[19:], "-", " no. ", 1)
		}
	}
	return n
}

// pruneUndo deletes the oldest undo files beyond the limits.
func pruneUndo(keepRuns int, keepSize int64) {
	var total int64
	for i, p := range listUndo() {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		total += st.Size()
		if i > 0 && (i >= keepRuns || total > keepSize) {
			os.Remove(p)
		}
	}
}

// readUndo lists the entries of an undo file. An entry that is cut short ends
// the list without an error.
func readUndo(p string) ([]undoEntry, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	var out []undoEntry
	var off int64
	for off < st.Size() {
		r := bufio.NewReader(io.NewSectionReader(f, off, st.Size()-off))
		head, err := r.ReadBytes('\n')
		if err != nil {
			break
		}
		e := undoEntry{undoLog: p, offset: off + int64(len(head))}
		if json.Unmarshal(head, &e) != nil || e.Packed <= 0 || e.Packed > st.Size()-e.offset {
			break
		}
		if e.RawPath != nil {
			e.Path = string(e.RawPath)
		}
		out = append(out, e)
		off = e.offset + e.Packed
	}
	return out, nil
}

// original unpacks the saved file and checks it.
func (e undoEntry) original() ([]byte, error) {
	f, err := os.Open(e.undoLog)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(io.NewSectionReader(f, e.offset, e.Packed))
	if err != nil {
		return nil, fmt.Errorf("the undo file is damaged: %v", err)
	}
	b, err := io.ReadAll(z)
	if err != nil || hashOf(b) != e.Before {
		return nil, errors.New("the undo file is damaged for this subtitle")
	}
	return b, nil
}

var (
	errUndoNothing = errors.New("already as it was before the clean")
	errUndoChanged = errors.New("changed after this clean (edited, replaced or cleaned again), not restored")
)

// restore puts the original back, but only over the very file the clean made.
func (e undoEntry) restore() error {
	st, err := os.Lstat(e.Path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("%w: not a plain file", errUnsafe)
	}
	now, err := os.ReadFile(e.Path)
	if err != nil {
		return err
	}
	switch hashOf(now) {
	case e.Before:
		return errUndoNothing
	case e.After:
	default:
		return errUndoChanged
	}
	if st.Mode().Perm()&0o200 == 0 {
		return errReadOnly
	}
	b, err := e.original()
	if err != nil {
		return err
	}
	_, err = swapIn(e.Path, e.Path, now, b, st, nil)
	return err
}
