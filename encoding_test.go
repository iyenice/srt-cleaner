package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

// Encoding preservation (approved 15 Dec 2026): a cleaned file keeps its
// encoding, byte-order mark, line endings and layout; only the removed cues go.

func utf16bytes(s string, be, bom bool) []byte {
	return encode16(s, be, bom)
}

// cleanBytes writes in as name, cleans it, and returns the result and error.
func cleanBytes(t *testing.T, name string, in []byte) ([]byte, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	os.WriteFile(p, in, 0o644)
	fr := ScanFile(p)
	if fr.Skipped != "" {
		t.Fatalf("%s skipped: %s", name, fr.Skipped)
	}
	_, err := CleanFile(fr, CleanOptions{Overwrite: true})
	out, _ := os.ReadFile(p)
	return out, err
}

const twoCues = "1\r\n00:00:01,000 --> 00:00:02,000\r\nDownloaded from YTS.MX\r\n\r\n2\r\n00:00:03,000 --> 00:00:04,000\r\nİstanbul’da “çay” — ğüşıöç 日本 😀\r\n"
const twoCuesClean = "1\r\n00:00:03,000 --> 00:00:04,000\r\nİstanbul’da “çay” — ğüşıöç 日本 😀\r\n"

func TestEncodingsRoundTrip(t *testing.T) {
	cases := []struct {
		name    string
		in, out []byte
	}{
		{"utf8", []byte(twoCues), []byte(twoCuesClean)},
		{"utf8-bom", append(append([]byte{}, utf8BOM...), twoCues...), append(append([]byte{}, utf8BOM...), twoCuesClean...)},
		{"utf16le-bom", utf16bytes(twoCues, false, true), utf16bytes(twoCuesClean, false, true)},
		{"utf16be-bom", utf16bytes(twoCues, true, true), utf16bytes(twoCuesClean, true, true)},
		{"utf16le-nobom", utf16bytes(twoCues, false, false), utf16bytes(twoCuesClean, false, false)},
		{"utf16be-nobom", utf16bytes(twoCues, true, false), utf16bytes(twoCuesClean, true, false)},
		// cp1254 Turkish: Ğ=0xD0 ş=0xFE ı=0xFD, not valid UTF-8, kept byte for byte
		{"cp1254", []byte("1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX\n\n2\n00:00:03,000 --> 00:00:04,000\n\xd0\xfcze\xfe g\xfcn\xfd\n"),
			[]byte("1\n00:00:03,000 --> 00:00:04,000\n\xd0\xfcze\xfe g\xfcn\xfd\n")},
		// mixed line endings and odd blank lines stay as they were
		{"mixed-eol", []byte("1\n00:00:01,000 --> 00:00:02,000\r\nHi\r\n \r\n\n2\n00:00:03,000 --> 00:00:04,000\nDownloaded from YTS.MX\n\n\n3\r\n00:00:05,000 --> 00:00:06,000\r\nBye\n"),
			[]byte("1\n00:00:01,000 --> 00:00:02,000\r\nHi\r\n \r\n\n2\r\n00:00:05,000 --> 00:00:06,000\r\nBye\n")},
	}
	for _, c := range cases {
		out, err := cleanBytes(t, "x.srt", c.in)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if !bytes.Equal(out, c.out) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, out, c.out)
		}
		// and nothing else would change if nothing were removed
		if d, err := Parse("x.srt", c.in); err != nil || !d.reproduces(c.in) {
			t.Errorf("%s: does not reproduce (%v)", c.name, err)
		}
	}
}

func TestUnpreservableUTF16IsRefused(t *testing.T) {
	// an unpaired surrogate cannot be written back: refuse, leave the file alone
	u := utf16.Encode([]rune(twoCues))
	u = append(u[:len(u)-2], 0xD800, u[len(u)-2], u[len(u)-1])
	bad := []byte{0xFF, 0xFE}
	for _, c := range u {
		bad = append(bad, byte(c), byte(c>>8))
	}
	odd := append(utf16bytes(twoCues, false, true), 0x41) // odd byte count
	for name, in := range map[string][]byte{"surrogate": bad, "odd": odd} {
		out, err := cleanBytes(t, "x.srt", in)
		if !errors.Is(err, errUnsafe) {
			t.Errorf("%s: want refusal, got %v", name, err)
		}
		if !bytes.Equal(out, in) {
			t.Errorf("%s: file changed", name)
		}
	}
}

func TestOtherFormatsKeepLayout(t *testing.T) {
	ass := "\ufeff[Script Info]\r\nTitle: x\r\n\r\n[Events]\r\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\r\nDialogue: 0,0:00:01.00,0:00:05.00,Default,,0,0,0,,{\\an8}Downloaded from YTS.MX\r\nDialogue: 0,0:00:06.00,0:00:08.00,Default,,0,0,0,,İyi {\\i1}akşamlar{\\i0}\r\n"
	want := "\ufeff[Script Info]\r\nTitle: x\r\n\r\n[Events]\r\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\r\nDialogue: 0,0:00:06.00,0:00:08.00,Default,,0,0,0,,İyi {\\i1}akşamlar{\\i0}\r\n"
	if out, err := cleanBytes(t, "x.ass", []byte(ass)); err != nil || string(out) != want {
		t.Errorf("ass: %v %q", err, out)
	}
	vtt := "WEBVTT - title\n\nNOTE keep me\n\nSTYLE\n::cue { color: lime }\n\nintro\n00:01.000 --> 00:02.000 align:start line:0\n<i>Downloaded from YTS.MX</i>\n\nid-2\n00:03.000 --> 00:04.000 position:10%\n<b>Plus d’informations</b> demain.\n"
	wantV := "WEBVTT - title\n\nNOTE keep me\n\nSTYLE\n::cue { color: lime }\n\nid-2\n00:03.000 --> 00:04.000 position:10%\n<b>Plus d’informations</b> demain.\n"
	if out, err := cleanBytes(t, "x.vtt", []byte(vtt)); err != nil || string(out) != wantV {
		t.Errorf("vtt: %v %q", err, out)
	}
}

// Found by fuzzing: an 8-bit file whose only non-UTF-8 byte is in the removed
// cue becomes valid UTF-8; it is still the same bytes and must be cleaned.
func TestEightBitOnlyInRemovedCue(t *testing.T) {
	in := []byte("1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX \xfe\n\n2\n00:00:03,000 --> 00:00:04,000\nHello\n")
	out, err := cleanBytes(t, "x.srt", in)
	if err != nil || string(out) != "1\n00:00:03,000 --> 00:00:04,000\nHello\n" {
		t.Fatalf("%v %q", err, out)
	}
	// and a short UTF-16 file without BOM, re-guessed as something else after cleaning
	short := utf16bytes("1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX\n\n2\n00:00:03,000 --> 00:00:04,000\nHi\n", false, false)
	if out, err := cleanBytes(t, "y.srt", short); err != nil || !bytes.Equal(out, utf16bytes("1\n00:00:03,000 --> 00:00:04,000\nHi\n", false, false)) {
		t.Fatalf("short utf-16: %v %q", err, out)
	}
}
