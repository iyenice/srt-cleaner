package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A Turkish 8-bit (Windows-1254) file: credits are found, the preview shows
// real letters, and the kept bytes stay as they are.
func TestTurkish8BitFile(t *testing.T) {
	in := []byte("1\r\n00:00:01,000 --> 00:00:02,000\r\n\xc7eviren: Mehmet Kaya\r\n\r\n2\r\n00:00:03,000 --> 00:00:04,000\r\n\xddyi ak\xfeamlar, \xe7ok \xfe\xfdk.\r\n\r\n3\r\n00:00:05,000 --> 00:00:06,000\r\n\xddndirin: www.site.com\r\n")
	want := []byte("1\r\n00:00:03,000 --> 00:00:04,000\r\n\xddyi ak\xfeamlar, \xe7ok \xfe\xfdk.\r\n\r\n2\r\n00:00:05,000 --> 00:00:06,000\r\n\xddndirin: www.site.com\r\n")
	p := filepath.Join(t.TempDir(), "tr.srt")
	os.WriteFile(p, in, 0o644)
	fr := ScanFile(p)
	if fr.Encoding != "8-bit" || len(fr.Hits) != 2 || fr.Hits[0].Verdict != Promo || fr.Hits[0].Cue.Text != "Çeviren: Mehmet Kaya" || fr.Hits[1].Cue.Text != "İndirin: www.site.com" {
		t.Fatalf("%s %+v", fr.Encoding, fr.Hits)
	}
	if n, err := CleanFile(fr, CleanOptions{Overwrite: true}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if got, _ := os.ReadFile(p); !bytes.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

// Every byte gets its own character, or two different texts could look alike.
func TestReadableIsOneToOne(t *testing.T) {
	seen := map[string]int{}
	for i := 0; i < 256; i++ {
		s := readable("8-bit", string([]byte{byte(i)}))
		if j, dup := seen[s]; dup {
			t.Errorf("bytes %#x and %#x both give %q", j, i, s)
		}
		seen[s] = i
	}
}

func TestInvisibleCharactersDoNotHideAdverts(t *testing.T) {
	for _, s := range []string{"Y\u200bTS.MX", "Down\u200bloaded from Y\u200bTS.MX", "\u202bwww.Open\u00adSubtitles.org\u202c"} {
		if v := verdictAt(t, s, 100); v != Promo {
			t.Errorf("%v: %q", v, s)
		}
	}
}

func TestSubtitleSiteAdverts(t *testing.T) {
	for _, s := range []string{
		"Do you want subtitles for any video?\n-=[ ai.OpenSubtitles.com ]=-", "Use the free code JOINNOW at \nwww.playships.eu",
		"www.turkcealtyazi.org", "Türkçe Altyazı\nTurkceAltyazi.org", "Altyazı.org", "PlanetDP.org",
	} {
		if v := verdictAt(t, s, 100); v != Promo {
			t.Errorf("%v: %q", v, s)
		}
	}
	for _, s := range []string{
		"Use the code 4711 to open the door.", "Enter code BRAVO, now!", "Did you see him?\nwww.OpenSubtitles.org",
		"Use the free code on Facebook.com, I said it's JOINNOW", "Altyazı yok.",
	} {
		if v := verdictAt(t, s, 100); v == Promo {
			t.Errorf("removed: %q", s)
		}
	}
}

// Preview rows must not keep whole subtitle files in memory.
func TestReportsDoNotHoldTheFile(t *testing.T) {
	big := "1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX\n\nwww.x.com\n\n" + strings.Repeat("2\n00:00:03,000 --> 00:00:04,000\nLorem ipsum dolor sit amet\n\n", 40000)
	p := filepath.Join(t.TempDir(), "big.srt")
	os.WriteFile(p, []byte(big), 0o644)
	heap := func() int64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	before := heap()
	var keep []*FileReport
	for i := 0; i < 10; i++ {
		keep = append(keep, ScanFile(p))
	}
	if held := heap() - before; held > int64(len(big)) {
		t.Errorf("10 reports hold %d KB, one file is %d KB", held>>10, len(big)>>10)
	}
	runtime.KeepAlive(keep)
}
