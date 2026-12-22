package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ---------- leftovers ----------

func TestUnfinishedCopyIsReplaced(t *testing.T) {
	for _, o := range []CleanOptions{{Overwrite: true}, {}} {
		p, fr := scanned(t, "l.srt", promoSRT)
		target := p
		if !o.Overwrite {
			target = strings.TrimSuffix(p, ".srt") + ".clean.srt"
		}
		tmp, _ := sideNames(target)
		os.WriteFile(tmp, []byte("half a fi"), 0o644)
		if n, err := CleanFile(fr, o); n == 0 || err != nil {
			t.Fatal(n, err)
		}
		if s := readAll(t, target); strings.Contains(s, "YTS") || !strings.Contains(s, "Hello") {
			t.Errorf("%q", s)
		}
		if _, err := os.Stat(tmp); err == nil {
			t.Error("still there")
		}
	}
}

// With an -old file next to it nothing is certain: neither may be touched.
func TestTempNextToOldStays(t *testing.T) {
	p, fr := scanned(t, "l.srt", promoSRT)
	tmp, old := sideNames(p)
	os.WriteFile(tmp, []byte("T"), 0o644)
	os.WriteFile(old, []byte("O"), 0o644)
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); !errors.Is(err, errUnsafe) {
		t.Fatal(err)
	}
	if readAll(t, tmp) != "T" || readAll(t, old) != "O" || readAll(t, p) != promoSRT {
		t.Error("something changed")
	}
}

func TestTempOfARunningSaveStays(t *testing.T) {
	p, fr := scanned(t, "l.srt", promoSRT)
	tmp, _ := sideNames(p)
	done, err := writeTemp(tmp, []byte("T"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); err == nil || finalErr(err) {
		t.Errorf("want an error to retry, got %v", err)
	}
	if readAll(t, tmp) != "T" || readAll(t, p) != promoSRT {
		t.Error("something changed")
	}
	done()
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); err != nil {
		t.Error(err)
	}
	if len(ownTemps.files) != 0 {
		t.Error("left:", ownTemps.files)
	}
}

// After a crash: many folders with a subtitle of the same name ("English.srt"),
// each with an unfinished copy, saved at the same time.
func TestSameNameInManyFoldersAfterACrash(t *testing.T) {
	dir := t.TempDir()
	var files []*FileReport
	for i := 0; i < 40; i++ {
		sub := filepath.Join(dir, fmt.Sprint(i), "Subs")
		os.MkdirAll(sub, 0o755)
		p := filepath.Join(sub, "English.srt")
		os.WriteFile(p, []byte(promoSRT), 0o644)
		tmp, _ := sideNames(p)
		os.WriteFile(tmp, []byte("half"), 0o644)
		tmp, _ = sideNames(p + ".bak")
		os.WriteFile(tmp, []byte("half"), 0o644)
		files = append(files, ScanFile(p))
	}
	cleanFiles(files, 4, func(fr *FileReport) (int, error) {
		return CleanFile(fr, CleanOptions{Overwrite: true, Backup: true})
	}, nil, func(i int, r cleaned) {
		if r.err != nil {
			t.Error(i, r.err)
		} else if readAll(t, files[i].Path+".bak") != promoSRT || strings.Contains(readAll(t, files[i].Path), "YTS") {
			t.Error(i, "backup or result is wrong")
		}
	})
	if left, _ := filepath.Glob(filepath.Join(dir, "*", "*", "*srtclean*")); len(left) != 0 || len(ownTemps.files) != 0 {
		t.Error("left over:", left, ownTemps.files)
	}
}

// Notepad's "ANSI": a keep rule must protect, and folder names must stay right.
func TestRulesAndSettingsSavedAsANSI(t *testing.T) {
	withRulesDir(t)
	os.WriteFile(rulesPath(), in8(t, &cp1254, "keep: Çeviren: Işıl Şen\r\n"), 0o644)
	ur, err := readUserRules()
	if err != nil {
		t.Fatal(err)
	}
	if v, _, ok := ur.match("ÇEVİREN: IŞIL ŞEN"); !ok || v != Keep {
		t.Errorf("not protected: %q", ur.Keep)
	}
	if _, err := addUserRule(ruleKindRemove, "güzel reklam"); err != nil {
		t.Fatal(err)
	}
	if s := readAll(t, rulesPath()); !strings.Contains(s, "keep: Çeviren: Işıl Şen") || !strings.Contains(s, "remove: güzel reklam") {
		t.Errorf("%q", s) // rewritten as UTF-8, both rules readable
	}
	os.WriteFile(settingsPath(), in8(t, &cp1254, `{"roots":["Z:\\Türkçe Şarkılar"]}`), 0o644)
	if s := loadSettings(); len(s.Roots) != 1 || s.Roots[0] != `Z:\Türkçe Şarkılar` {
		t.Errorf("%q", s.Roots)
	}
}

// ---------- long names ----------

func TestLongNames(t *testing.T) {
	withRulesDir(t)
	dir := t.TempDir()
	for _, name := range []string{strings.Repeat("a", 251) + ".srt", strings.Repeat("ş", 125) + ".srt", strings.Repeat("字", 83) + ".srt", strings.Repeat("x ", 60) + ".srt"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(promoSRT), 0o644); err != nil {
			t.Fatal(err)
		}
		u := newUndoWriter(time.Now())
		if n, err := CleanFile(ScanFile(p), CleanOptions{Overwrite: true, Undo: u}); n == 0 || err != nil {
			t.Errorf("%d bytes: %d %v", len(name), n, err)
		}
		u.close()
		es, _ := readUndo(u.path)
		if err := es[0].restore(); err != nil || readAll(t, p) != promoSRT {
			t.Error("undo", err)
		}
		// the slow way, where the original is moved aside
		testHook = func(s string) error {
			if s == "replace" {
				return errors.New("no")
			}
			return nil
		}
		n, err := CleanFile(ScanFile(p), CleanOptions{Overwrite: true})
		testHook = nil
		if n == 0 || err != nil || strings.Contains(readAll(t, p), "YTS") {
			t.Errorf("moved aside: %d %v", n, err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*srtclean*")); len(left) != 0 {
		t.Error("left over:", left)
	}
}

func TestSideNames(t *testing.T) {
	tmp, old := sideNames(filepath.Join("d", "a.srt"))
	if tmp != filepath.Join("d", "a.srt.srtclean-tmp") || old != filepath.Join("d", "a.srt.srtclean-old") {
		t.Error(tmp, old) // the name of all earlier versions
	}
	long := strings.Repeat("Ğ", 100)
	a, _ := sideNames(long + "1.srt")
	b, _ := sideNames(long + "2.srt")
	if a == b {
		t.Error("two files share a temp name")
	}
	if len(a) > maxPlainName || !strings.HasPrefix(a, "ĞĞĞ") || strings.ContainsRune(a, '\uFFFD') {
		t.Error(len(a), a)
	}
}

// ---------- several files at a time ----------

func TestCleanFilesOrderAndStop(t *testing.T) {
	var files []*FileReport
	for i := 0; i < 40; i++ {
		files = append(files, &FileReport{Path: fmt.Sprint(i), Cues: i})
	}
	for stopAt := 0; stopAt <= 40; stopAt += 5 {
		var started, running, most atomic.Int64
		clean := func(fr *FileReport) (int, error) {
			started.Add(1)
			for r := running.Add(1); r > most.Load(); {
				most.Store(r)
			}
			time.Sleep(time.Duration((fr.Cues*7)%5) * time.Millisecond)
			running.Add(-1)
			return fr.Cues, nil
		}
		var got []int
		n := cleanFiles(files, 4, clean, func() bool { return started.Load() >= int64(stopAt) }, func(i int, r cleaned) {
			if r.n != i {
				t.Errorf("result of %d given to %d", r.n, i)
			}
			got = append(got, i)
		})
		if n != len(got) || int64(n) != started.Load() || running.Load() != 0 {
			t.Errorf("stop at %d: handled %d, emitted %d, started %d, still running %d", stopAt, n, len(got), started.Load(), running.Load())
		}
		for i, v := range got {
			if i != v {
				t.Fatal("order", got)
			}
		}
		if stopAt == 40 && (n != 40 || most.Load() < 2 || most.Load() > 4) {
			t.Errorf("handled %d, at most %d at a time", n, most.Load())
		}
	}
	if n := cleanFiles(nil, 4, nil, nil, nil); n != 0 {
		t.Error(n)
	}
}

// A crash in one file: the others are finished and reported first.
func TestCleanFilesPanic(t *testing.T) {
	var files []*FileReport
	for i := 0; i < 10; i++ {
		files = append(files, &FileReport{Path: fmt.Sprint(i), Cues: i})
	}
	emitted, running := 0, atomic.Int64{}
	defer func() {
		if e := recover(); e == nil || !strings.Contains(fmt.Sprint(e), "boom") {
			t.Error("panic lost:", e)
		}
		if emitted < 4 || running.Load() != 0 {
			t.Errorf("emitted %d, running %d", emitted, running.Load())
		}
	}()
	cleanFiles(files, 4, func(fr *FileReport) (int, error) {
		running.Add(1)
		defer running.Add(-1)
		if fr.Cues == 3 {
			panic("boom")
		}
		time.Sleep(5 * time.Millisecond)
		return 1, nil
	}, nil, func(i int, r cleaned) {
		if (r.err != nil) != (i == 3) {
			t.Error(i, r.err)
		}
		emitted++
	})
}

// The same files listed twice (Z:\ and \\nas\share) and saved at the same time:
// every file ends up cleaned once, and undo gives every original back.
func TestCleaningTheSameFileTwiceAtOnce(t *testing.T) {
	withRulesDir(t)
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "other")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip(err)
	}
	var files []*FileReport
	for i := 0; i < 60; i++ {
		name := fmt.Sprintf("%d.srt", i)
		os.WriteFile(filepath.Join(dir, name), []byte(promoSRT), 0o644)
		files = append(files, ScanFile(filepath.Join(dir, name)), ScanFile(filepath.Join(link, name)))
	}
	u := newUndoWriter(time.Now())
	ok := 0
	var mu sync.Mutex
	cleanFiles(files, 8, func(fr *FileReport) (int, error) {
		n, err := CleanFile(fr, CleanOptions{Overwrite: true, Undo: u})
		if err == nil {
			mu.Lock()
			ok++
			mu.Unlock()
		}
		return n, err
	}, nil, func(int, cleaned) {})
	u.close()
	if ok < 60 {
		t.Errorf("%d of 60 files cleaned", ok)
	}
	for i := 0; i < 60; i++ {
		if s := readAll(t, filepath.Join(dir, fmt.Sprintf("%d.srt", i))); strings.Contains(s, "YTS") || !strings.Contains(s, "Hello") {
			t.Errorf("%d: %q", i, s)
		}
	}
	es, _ := readUndo(u.path)
	for _, e := range es {
		e.restore()
	}
	for i := 0; i < 60; i++ {
		if readAll(t, filepath.Join(dir, fmt.Sprintf("%d.srt", i))) != promoSRT {
			t.Errorf("%d not restored", i)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*srtclean*")); len(left) != 0 {
		t.Error("left over:", left)
	}
}

// ---------- old Cyrillic and Greek files ----------

func in8(t *testing.T, table *[128]rune, s string) []byte {
	var b bytes.Buffer
next:
	for _, r := range s {
		if r < 0x80 {
			b.WriteByte(byte(r))
			continue
		}
		for i, x := range table {
			if x == r {
				b.WriteByte(byte(0x80 + i))
				continue next
			}
		}
		t.Fatalf("%q is not in the table", r)
	}
	return b.Bytes()
}

func TestOldCyrillicAndGreekFiles(t *testing.T) {
	for _, c := range []struct {
		table  *[128]rune
		enc    string
		credit string
		talk   []string
	}{
		{&cp1251, encCyrillic, "Перевод: Иван Петров", []string{"Я не знаю, где он сейчас.", "Подожди меня здесь, хорошо?", "Мы должны уехать до рассвета."}},
		{&cp1251, encCyrillic, "Переклад: Іван Петренко", []string{"Я не знаю, де він зараз.", "Почекай мене тут, добре?", "Ми повинні поїхати до світанку."}},
		{&cp1251, encCyrillic, "Превод: Иван Петров", []string{"Не знам къде е сега.", "Чакай ме тук, става ли?", "Трябва да тръгнем преди изгрев."}},
		{&cp1253, encGreek, "Υποτιτλισμός: Νίκος Παππάς", []string{"Δεν ξέρω πού είναι τώρα.", "Περίμενέ με εδώ, εντάξει;", "Πρέπει να φύγουμε πριν το ξημέρωμα."}},
	} {
		p := filepath.Join(t.TempDir(), "a.srt")
		src := in8(t, c.table, srtOf(append([]string{c.credit}, c.talk...)...))
		os.WriteFile(p, src, 0o644)
		fr := ScanFile(p)
		if fr.Encoding != c.enc || len(fr.Hits) != 1 || fr.Hits[0].Cue.Text != c.credit || fr.Hits[0].Verdict != Promo {
			t.Errorf("%s: %s, %d hits", c.credit, fr.Encoding, len(fr.Hits))
			continue
		}
		if n, err := CleanFile(fr, CleanOptions{Overwrite: true}); n != 1 || err != nil {
			t.Error(c.credit, n, err)
		}
		got := []byte(readAll(t, p))
		for _, s := range c.talk {
			if !bytes.Contains(got, in8(t, c.table, s)) {
				t.Errorf("bytes of %q changed", s)
			}
		}
	}
}

func TestOtherAlphabetsAreNotGuessed(t *testing.T) {
	long := func(s string) []byte { return bytes.Repeat([]byte(s+"\r\n"), 20) }
	for name, b := range map[string][]byte{
		"Turkish":          in8(t, &cp1254, string(long("Şimdi değil, dostum. Güle güle, iyi günler!"))),
		"Turkish capitals": in8(t, &cp1254, string(long("ÇIĞLIK! GÖĞÜS, ÜÇÜNCÜ, ÖĞÜŞ"))),
		"French":           in8(t, &cp1254, string(long("Déjà vu, à côté de l'hôtel, créée été"))),
		"Hebrew":           long("\xf9\xec\xe5\xed \xe7\xe1\xf8 \xf9\xec\xe9, \xee\xe4 \xf9\xec\xe5\xee\xea \xe4\xe9\xe5\xed"),
		"Chinese":          long("\xc4\xe3\xba\xc3 \xca\xc0\xbd\xe7 \xce\xd2\xc3\xc7 \xd7\xdf\xb0\xc9 \xb2\xbb\xd2\xaa \xbf\xaa\xc7\xb9"),
		"one Russian word": []byte("He said \xcf\xf0\xe8\xe2\xe5\xf2 and left."),
	} {
		if g := guess8(b); g != enc8 {
			t.Errorf("%s: %s", name, g)
		}
	}
}

func TestTablesAreOneToOne(t *testing.T) {
	for _, enc := range []string{enc8, encCyrillic, encGreek} {
		seen := map[string]int{}
		for i := 0; i < 256; i++ {
			s := readable(enc, string([]byte{byte(i)}))
			if j, dup := seen[s]; dup {
				t.Errorf("%s: bytes %#x and %#x both give %q", enc, j, i, s)
			}
			seen[s] = i
		}
	}
}
