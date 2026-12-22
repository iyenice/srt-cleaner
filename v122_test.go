package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func srtOf(texts ...string) string {
	var b strings.Builder
	for i, s := range texts {
		fmt.Fprintf(&b, "%d\r\n00:%02d:01,000 --> 00:%02d:02,000\r\n%s\r\n\r\n", i+1, i, i, s)
	}
	return b.String()
}

// One wrong byte must not turn a whole UTF-8 file into 8-bit text: then every
// Turkish letter is misread, and the credits are missed.
func TestDamagedUTF8File(t *testing.T) {
	withRulesDir(t)
	p := filepath.Join(t.TempDir(), "a.srt")
	src := srtOf("Çeviren: Mehmet Kaya", "Şimdi değil, dostum.", "kötü \xe7 bayt", "İyi günler, güle güle.")
	os.WriteFile(p, []byte(src), 0o644)
	fr := ScanFile(p)
	if fr.Encoding != damagedUTF8 || len(fr.Hits) != 1 || fr.Hits[0].Verdict != Promo || fr.Hits[0].Cue.Text != "Çeviren: Mehmet Kaya" {
		t.Fatalf("%s %+v", fr.Encoding, fr.Hits)
	}
	// a file with only a few such letters
	q := filepath.Join(t.TempDir(), "b.srt")
	os.WriteFile(q, []byte(srtOf("Çeviren: Mehmet Kaya", "Şimdi değil, dostum.", "bad \xe7 byte")), 0o644)
	if f := ScanFile(q); len(f.Hits) != 1 {
		t.Errorf("few letters: %s, %d hits", f.Encoding, len(f.Hits))
	}
	u := newUndoWriter(fr.ModTime)
	if n, err := CleanFile(fr, CleanOptions{Overwrite: true, Undo: u}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	u.close()
	if got, want := readAll(t, p), srtOf("Çeviren: Mehmet Kaya", "Şimdi değil, dostum.", "kötü \xe7 bayt", "İyi günler, güle güle."); !strings.Contains(got, "kötü \xe7 bayt") ||
		strings.Contains(got, "Mehmet") || len(got) != len(want)-len(srtOf("Çeviren: Mehmet Kaya")) {
		t.Errorf("%q", got)
	}
	es, _ := readUndo(u.path)
	if err := es[0].restore(); err != nil || readAll(t, p) != src {
		t.Error("undo", err)
	}
	// a credit pasted in from an old Turkish file
	os.WriteFile(p, []byte(srtOf("\xc7eviren: Ay\xfee Kaya", "Şimdi değil, dostum.", "İyi günler, güle güle.", "Çok güzel, değil mi?")), 0o644)
	if fr := ScanFile(p); len(fr.Hits) != 1 || fr.Hits[0].Cue.Text != "Çeviren: Ayşe Kaya" {
		t.Errorf("%s %+v", fr.Encoding, fr.Hits)
	}
}

// Real 8-bit files must stay 8-bit.
func TestEightBitIsNotTakenForDamagedUTF8(t *testing.T) {
	for _, s := range []string{
		"\xc7eviren: Mehmet Kaya, \xddyi g\xfcnler", "caf\xe9 d\xe9j\xe0 vu", "\xcf\xf0\xe8\xe2\xe5\xf2, \xd2\xb8\xec\xed\xfb\xe9", // Turkish, French, Russian
		"\xc3\xa9 \xe9 \xe9",                                                                                   // one accidental UTF-8 letter
		"\xc4\xe3\xba\xc3\xa3\xac\xca\xc0\xbd\xe7", "\xb0\xae\xc4\xe3\xa3\xac\xce\xd2\xb5\xc4\xc5\xf3\xd3\xd1", // Chinese (GBK)
	} {
		if _, enc, _ := decode([]byte(s)); enc != "8-bit" {
			t.Errorf("%q: %s", s, enc)
		}
	}
}

// Picture subtitles are recognised by their first bytes; a text .sub file is
// read whole.
func TestPictureSubtitlesAreNotRead(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "a.SUB")
	os.WriteFile(p, append([]byte{0, 0, 1, 0xBA}, bytes.Repeat([]byte{1, 0}, 1<<20)...), 0o644)
	if b, err := readSubtitle(p); b != nil || err != errVobSub {
		t.Error(len(b), err)
	}
	if fr := ScanFile(p); !strings.Contains(fr.Skipped, "VobSub") || fr.Err != nil {
		t.Errorf("%+v", fr)
	}
	for _, s := range []string{"", "{1}", "{1}{50}Downloaded from YTS.MX\r\n{60}{90}Hello.\r\n"} {
		os.WriteFile(p, []byte(s), 0o644)
		if b, err := readSubtitle(p); string(b) != s || err != nil {
			t.Errorf("%q: %q %v", s, b, err)
		}
	}
	if fr := ScanFile(p); len(fr.Hits) != 1 {
		t.Errorf("%+v", fr)
	}
}

func TestSpokenTelegram(t *testing.T) {
	for _, s := range []string{"Join the Telegram group.", "Join a Telegram channel.", "It's in the Telegram group."} {
		if v := verdictAt(t, s, 100); v == Promo {
			t.Errorf("%q would be removed", s)
		}
	}
	for _, s := range []string{"Join our Telegram channel", "Telegram channel: @subs4u", "Telegram kanalımıza katıl.", "Join the Telegram channel t.me/subs"} {
		if v := verdictAt(t, s, 100); v != Promo {
			t.Errorf("%q is %v", s, v)
		}
	}
}

func TestJunkFileCannotReserveMuchMemory(t *testing.T) {
	if n := cuesIn(strings.Repeat("-->", 1<<20)); n > 200_000 {
		t.Error(n)
	}
}

func TestSpokenSubtitleSite(t *testing.T) {
	for _, s := range []string{"The file came from OpenSubtitles.", "They got the subtitles from Subscene.", "OpenSubtitles? Never heard of it.",
		"I read it on Addic7ed.", "Try Podnapisi, it has everything.", "- Where from?\n- Subscene, he said."} {
		if v := verdictAt(t, s, 100); v != Suspect {
			t.Errorf("%q is %v, want a check row", s, v)
		}
	}
	for _, s := range []string{"Subtitles downloaded from OpenSubtitles", "OpenSubtitles", "Do you like it? Get it at www.OpenSubtitles.org", "-= Subscene =-",
		"Support us and become VIP member\nto remove all ads from OpenSubtitles.org", "Subtitles by Subscene", "We have the best at Podnapisi.net",
		"Watch any video online with Open-SUBTITLES\nFree Browser extension: osdb.link/ext"} {
		if v := verdictAt(t, s, 100); v != Promo {
			t.Errorf("%q is %v, want removed", s, v)
		}
	}
}
