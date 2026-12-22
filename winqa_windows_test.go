//go:build windows

package main

// Windows qualification of the save path on a real NTFS disk. Runs only when
// SRTCLEAN_WINQA names a scratch folder; every case logs SHA-256 hashes so the
// result does not rely on the app's own messages.

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain: when winqa.txt sits next to the test program (started from
// Explorer), read its settings, run everything verbosely and write the output
// to winqa-results.txt beside it. Otherwise run normally.
func TestMain(m *testing.M) {
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	cfg, err := os.Open(filepath.Join(dir, "winqa.txt"))
	if err != nil || os.Getenv("WINQA_CHILD_FILE") != "" { // crash child: never touch the parent's results file
		if cfg != nil {
			cfg.Close()
		}
		os.Exit(m.Run())
	}
	sc := bufio.NewScanner(cfg)
	for sc.Scan() {
		if k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "="); ok && !strings.HasPrefix(k, "#") {
			if !filepath.IsAbs(v) && v != "" && k != "SRTCLEAN_PREP" && k != "SRTCLEAN_PREP_SECONDS" {
				v = filepath.Join(dir, v)
			}
			os.Setenv(k, v)
		}
	}
	cfg.Close()
	out, err := os.Create(filepath.Join(dir, "winqa-results.txt"))
	if err != nil {
		os.Exit(m.Run())
	}
	os.Stdout, os.Stderr = out, out
	if prep := os.Getenv("SRTCLEAN_PREP"); prep == "1" {
		os.Exit(winqaPrep(out))
	}
	flag.Set("test.v", "true")
	flag.Set("test.count", "1")
	start := time.Now()
	code := m.Run()
	fmt.Fprintf(out, "\nWINQA DONE exit=%d elapsed=%s\n", code, time.Since(start).Round(time.Millisecond))
	out.Close()
	os.Exit(code)
}

func winqaDir(t *testing.T) string {
	root := os.Getenv("SRTCLEAN_WINQA")
	if root == "" {
		t.Skip("set SRTCLEAN_WINQA to a scratch folder")
	}
	d := filepath.Join(root, strings.ReplaceAll(t.Name(), "/", "_"))
	os.RemoveAll(d)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func sum(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return "missing (" + err.Error() + ")"
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

var cleanedSRT = "1\r\n00:00:08,000 --> 00:00:09,000\r\nHello there.\r\n"

func setup(t *testing.T, dir, name string) (string, *FileReport, string) {
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(promoSRT), 0o644); err != nil {
		t.Fatal(err)
	}
	fr := ScanFile(p)
	if len(fr.Hits) != 1 {
		t.Fatalf("setup hits: %+v", fr.Hits)
	}
	return p, fr, sum(t, p)
}

func noLeftovers(t *testing.T, p string) {
	for _, s := range []string{".srtclean-tmp", ".srtclean-old"} {
		if _, err := os.Stat(p + s); err == nil {
			t.Errorf("left behind: %s", filepath.Base(p+s))
		}
	}
}

func lockFile(t *testing.T, p string, share uint32) syscall.Handle {
	name, _ := syscall.UTF16PtrFromString(p)
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, share, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestWinLockedExclusive(t *testing.T) {
	p, fr, before := setup(t, winqaDir(t), "locked.srt")
	h := lockFile(t, p, 0) // no sharing: like a player or editor holding it open
	_, err := CleanFile(fr, CleanOptions{Overwrite: true})
	syscall.CloseHandle(h)
	t.Logf("err=%v final=%v sha before=%s after=%s", err, finalErr(err), before, sum(t, p))
	if err == nil || finalErr(err) || sum(t, p) != before {
		t.Fatal("want a retryable error and an unchanged file")
	}
	noLeftovers(t, p)
	if n, err := CleanFile(fr, CleanOptions{Overwrite: true}); err != nil || n != 1 || sum(t, p) != sha(cleanedSRT) {
		t.Fatalf("retry after unlock: %d %v", n, err)
	}
}

func TestWinLockedReadShared(t *testing.T) {
	p, fr, before := setup(t, winqaDir(t), "shared.srt")
	h := lockFile(t, p, syscall.FILE_SHARE_READ) // readers allowed, rename/delete not
	_, err := CleanFile(fr, CleanOptions{Overwrite: true})
	syscall.CloseHandle(h)
	t.Logf("err=%v final=%v sha before=%s after=%s", err, finalErr(err), before, sum(t, p))
	if err == nil || finalErr(err) || sum(t, p) != before {
		t.Fatal("want a retryable error and an unchanged file")
	}
	noLeftovers(t, p)
}

func TestWinReadOnlyAttribute(t *testing.T) {
	p, fr, before := setup(t, winqaDir(t), "readonly.srt")
	name, _ := syscall.UTF16PtrFromString(p)
	syscall.SetFileAttributes(name, syscall.FILE_ATTRIBUTE_READONLY)
	_, err := CleanFile(fr, CleanOptions{Overwrite: true})
	attr, _ := syscall.GetFileAttributes(name)
	t.Logf("err=%v attrs=%#x sha before=%s after=%s", err, attr, before, sum(t, p))
	syscall.SetFileAttributes(name, syscall.FILE_ATTRIBUTE_NORMAL)
	if !errors.Is(err, errReadOnly) || attr&syscall.FILE_ATTRIBUTE_READONLY == 0 || sum(t, p) != before {
		t.Fatal("read-only file must be refused and keep its attribute")
	}
	noLeftovers(t, p)
}

func TestWinFolderWriteDenied(t *testing.T) {
	dir := filepath.Join(winqaDir(t), "denied")
	os.MkdirAll(dir, 0o755)
	p, fr, before := setup(t, dir, "denied.srt")
	user, _ := exec.Command("whoami").Output()
	u := strings.TrimSpace(string(user))
	// deny creating files in the folder (the temp file), for this user only
	out, err := exec.Command("icacls", dir, "/deny", u+":(WD,AD)").CombinedOutput()
	if err != nil {
		t.Fatalf("icacls: %v %s", err, out)
	}
	_, cerr := CleanFile(fr, CleanOptions{Overwrite: true})
	exec.Command("icacls", dir, "/remove:d", u).Run()
	t.Logf("err=%v final=%v sha before=%s after=%s", cerr, finalErr(cerr), before, sum(t, p))
	if cerr == nil || sum(t, p) != before {
		t.Fatal("want an error and an unchanged file")
	}
	noLeftovers(t, p)
}

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// TestWinChild is the crashing child process for the crash tests.
func TestWinChild(t *testing.T) {
	p, stage := os.Getenv("WINQA_CHILD_FILE"), os.Getenv("WINQA_CHILD_STAGE")
	if p == "" {
		t.Skip("child only")
	}
	fr := ScanFile(p)
	testHook = func(s string) error {
		if s == "replace" && stage == "aside" {
			return errors.New("force the fallback path")
		}
		if s == stage {
			os.Exit(3) // the app dies here, no cleanup
		}
		return nil
	}
	CleanFile(fr, CleanOptions{Overwrite: true})
}

func crashAt(t *testing.T, stage string) (string, string) {
	p, _, before := setup(t, winqaDir(t), "crash-"+stage+".srt")
	cmd := exec.Command(os.Args[0], "-test.run", "^TestWinChild$")
	cmd.Env = append(os.Environ(), "WINQA_CHILD_FILE="+p, "WINQA_CHILD_STAGE="+stage)
	err := cmd.Run()
	t.Logf("child exit: %v", err)
	return p, before
}

func TestWinCrashBeforeReplace(t *testing.T) {
	p, before := crashAt(t, "written")
	t.Logf("original sha before=%s after=%s; temp file sha=%s", before, sum(t, p), sum(t, p+".srtclean-tmp"))
	if sum(t, p) != before {
		t.Fatal("original changed by a crash before the swap")
	}
	_, _, errs := Collect([]string{filepath.Dir(p)}, true, nil)
	t.Logf("next scan reports: %v", errs)
	if len(errs) == 0 {
		t.Error("leftover not reported by the next scan")
	}
	// the original is in place, so the unfinished copy is worth nothing: the
	// next clean replaces it
	if n, err := CleanFile(ScanFile(p), CleanOptions{Overwrite: true}); n != 1 || err != nil {
		t.Errorf("clean after the crash: %d %v", n, err)
	}
	if sum(t, p) != sha(cleanedSRT) {
		t.Error("not cleaned as expected")
	}
	noLeftovers(t, p)
}

func TestWinCrashDuringReplace(t *testing.T) {
	p, before := crashAt(t, "aside")
	old, tmp := p+".srtclean-old", p+".srtclean-tmp"
	t.Logf("target=%s old=%s tmp=%s", sum(t, p), sum(t, old), sum(t, tmp))
	// the original must survive, byte for byte, as the -old file
	if sum(t, old) != before {
		t.Fatal("original lost in a crash during the swap")
	}
	if sum(t, tmp) != sha(cleanedSRT) {
		t.Error("cleaned copy not intact")
	}
	_, _, errs := Collect([]string{filepath.Dir(p)}, true, nil)
	t.Logf("next scan reports: %v", errs)
	if len(errs) != 2 {
		t.Error("both leftovers must be reported")
	}
}

func TestWinChangedDuringSave(t *testing.T) {
	p, fr, _ := setup(t, winqaDir(t), "edited.srt")
	edited := strings.Replace(promoSRT, "Hello there.", "Edited elsewhere!", 1)
	testHook = func(s string) error {
		if s == "written" {
			os.WriteFile(p, []byte(edited), 0o644)
			os.Chtimes(p, time.Now().Add(time.Hour), time.Now().Add(time.Hour))
		}
		return nil
	}
	_, err := CleanFile(fr, CleanOptions{Overwrite: true})
	testHook = nil
	t.Logf("err=%v sha=%s want %s", err, sum(t, p), sha(edited))
	if !errors.Is(err, errFileChanged) || sum(t, p) != sha(edited) {
		t.Fatal("an edit made during the save must survive")
	}
	noLeftovers(t, p)
}

func TestWinLongUnicodePath(t *testing.T) {
	dir := winqaDir(t)
	for i := 0; len(dir) < 300; i++ {
		dir = filepath.Join(dir, "Çok Uzun Klasör İsmi ışık 日本 "+string(rune('A'+i)))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p, fr, before := setup(t, dir, "Film İ ı 😀 [YTS.BZ].srt")
	n, err := CleanFile(fr, CleanOptions{Overwrite: true})
	t.Logf("path length %d, err=%v, sha before=%s after=%s", len(p), err, before, sum(t, p))
	if err != nil || n != 1 || sum(t, p) != sha(cleanedSRT) {
		t.Fatal("long Unicode path not cleaned correctly")
	}
	noLeftovers(t, p)
}

func TestWinUnreachableShare(t *testing.T) {
	winqaDir(t)
	fr := &FileReport{Path: `\\srtclean-no-such-host\share\movie.srt`, Hits: []*Hit{{Remove: true}}}
	_, err := CleanFile(fr, CleanOptions{Overwrite: true})
	t.Logf("err=%v final=%v", err, finalErr(err))
	if err == nil || finalErr(err) {
		t.Fatal("an unreachable share must give a retryable error")
	}
}

// TestWinEnumerate accounts for every file under SRTCLEAN_ENUM (read-only:
// names and attributes only) and compares the app's count with plain counts.
func TestWinEnumerate(t *testing.T) {
	root := os.Getenv("SRTCLEAN_ENUM")
	if root == "" {
		t.Skip("set SRTCLEAN_ENUM to a folder to account for")
	}
	cat := map[string]int{}
	allSRT, allSub := 0, 0 // what a plain recursive count sees (any attribute, any folder)
	var errs []string
	seen := map[string]bool{}
	start := time.Now()
	filepath.WalkDir(root, func(p string, de os.DirEntry, err error) error {
		if err != nil {
			cat["error: cannot read"]++
			if len(errs) < 20 {
				errs = append(errs, err.Error())
			}
			return nil
		}
		if p == root {
			return nil
		}
		name := de.Name()
		if strings.ContainsAny(name, "<>:\"|?*") || strings.HasSuffix(name, " ") || strings.HasSuffix(name, ".") {
			cat["invalid Windows name"]++
		}
		info, ierr := de.Info()
		var attrs uint32
		if ierr == nil {
			if a, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
				attrs = a.FileAttributes
			}
		}
		hidden := attrs&(syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_SYSTEM) != 0
		reparse := attrs&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
		if de.IsDir() {
			switch {
			case skipDir(name):
				cat["folder skipped by name (@*, #recycle, #snapshot, $RECYCLE.BIN, System Volume Information, .git)"]++
			case hidden:
				cat["hidden/system folder (skipped)"]++
			case reparse:
				cat["junction/link folder (not followed)"]++
			}
			return nil // keep walking everything, to count what is inside skipped folders too
		}
		low := strings.ToLower(name)
		sub := isSupportedExt(low)
		if strings.HasSuffix(low, ".srt") {
			allSRT++
		}
		if sub {
			allSub++
		}
		inSkipped := false
		for _, part := range strings.Split(strings.TrimPrefix(p, root), string(filepath.Separator)) {
			if part != "" && part != name && skipDir(part) {
				inSkipped = true
			}
		}
		key := strings.ToLower(p)
		switch {
		case !sub:
			cat["unsupported extension"]++
		case seen[key]:
			cat["duplicate path"]++
		case inSkipped:
			cat["subtitle inside a skipped folder"]++
		case strings.HasPrefix(name, "._"):
			cat["subtitle: macOS ._ file"]++
		case hidden:
			cat["subtitle: hidden/system file"]++
		case reparse || de.Type()&os.ModeSymlink != 0:
			cat["subtitle: link"]++
		case !isSubtitle(p):
			cat["subtitle: own .clean copy"]++
		default:
			cat["subtitle: scanned"]++
		}
		seen[key] = true
		return nil
	})
	files, hidden, cerrs := Collect([]string{root}, true, nil)
	t.Logf("root %s, walked in %v", root, time.Since(start).Round(time.Millisecond))
	t.Logf("plain count, every attribute and folder: %d .srt files, %d files with a supported extension", allSRT, allSub)
	for k, v := range cat {
		t.Logf("  %6d  %s", v, k)
	}
	byExt := map[string]int{}
	for _, f := range files {
		byExt[strings.ToLower(filepath.Ext(f))]++
	}
	t.Logf("the app (Collect, subfolders on): %d files %v, %d hidden/links set aside, %d errors", len(files), byExt, len(hidden), len(cerrs))
	for _, e := range errs {
		t.Logf("  read error: %s", e)
	}
	if len(files) != cat["subtitle: scanned"] {
		t.Errorf("accounting does not match the app: %d vs %d", len(files), cat["subtitle: scanned"])
	}
}

func isSupportedExt(low string) bool {
	return supportedExts[strings.ToLower(filepath.Ext(low))]
}

// winqaPrep (SRTCLEAN_PREP=1): only prepares files for the GUI checks and
// exits. SRTCLEAN_PREP_READONLY: files (";") to mark Read-only.
// SRTCLEAN_PREP_LOCK: a file to hold open with no sharing for
// SRTCLEAN_PREP_SECONDS (default 300), like a player keeping it open.
func winqaPrep(out *os.File) int {
	for _, p := range strings.Split(os.Getenv("SRTCLEAN_PREP_READONLY"), ";") {
		if p == "" {
			continue
		}
		name, _ := syscall.UTF16PtrFromString(p)
		a, err := syscall.GetFileAttributes(name)
		if err == nil {
			err = syscall.SetFileAttributes(name, a|syscall.FILE_ATTRIBUTE_READONLY)
		}
		fmt.Fprintf(out, "readonly %s: %v\n", p, err)
	}
	if p := os.Getenv("SRTCLEAN_PREP_LOCK"); p != "" {
		secs := 300
		fmt.Sscan(os.Getenv("SRTCLEAN_PREP_SECONDS"), &secs)
		name, _ := syscall.UTF16PtrFromString(p)
		h, err := syscall.CreateFile(name, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		fmt.Fprintf(out, "lock %s for %ds: %v\n", p, secs, err)
		out.Sync()
		if err == nil {
			time.Sleep(time.Duration(secs) * time.Second)
			syscall.CloseHandle(h)
			fmt.Fprintf(out, "lock released\n")
		}
	}
	fmt.Fprintf(out, "PREP DONE\n")
	return 0
}
