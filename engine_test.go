package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestClassifyPromo(t *testing.T) {
	promo := []string{
		"Downloaded from YTS.BZ",
		"Official YIFY movies site: YTS.BZ",
		"<font color=\"#ffff00\">Downloaded from\nYTS.MX</font>",
		"Closed Captions: MELS",
		"Translated by Ayse Yilmaz",
		"Subtitles: robot",
		"-- Captions by VITA --",
		"Captions made possible by HOME BOX OFFICE, INC.",
		"Use promo code YTS at checkout",
		"Subtitle Production by Aura",
		"Subtitles: VICOMEDIA 01/2004.",
		"Sub By THIWANKA...",
		"Subtitle translation by: Ahmedşah Bilgi",
		"Subtitle translation by Andrea Coppola.",
		"Subtitle translation by:",
		"Subtitles by explosiveskull",
		"Sync and corrections by n17t01",
		"Synced & corrected by -robot-",
		"Advertise your product or brand here\ncontact www.OpenSubtitles.org today",
		"Support us and become VIP member\nto remove all ads from OpenSubtitles.org",
		"www.yts.mx",
		"Captioned by the National Captioning Institute",
		"{\\an8}Watch movies and TV shows online at www.hdmovie8.com",
	}
	for _, s := range promo {
		if v, _ := Classify(s); v != Promo {
			t.Errorf("should be promo: %q (got %v)", s, v)
		}
	}
	// advert phrases without the link real adverts carry are shown, not removed (15 Dec audit)
	for _, s := range []string{"Advertise your product or brand here", "{\\an8}Watch movies and TV shows online"} {
		if v, _ := Classify(s); v != Suspect {
			t.Errorf("should be a check row: %q (got %v)", s, v)
		}
	}
	keep := []string{
		"Tenzing, will you translate for me?",
		"It ripped him up but didn't eat a thing.",
		"to promote his big jump this fall.",
		"Who the fuck has been translating this whole time?",
		"<i>A message from Concerned Children's Advertisers.</i>",
		"that come up in Hollywood movies",
		"<i>Oh. Oh, shit, Maya. He just syncopized.</i>",
		"which translates to the \"Crow people,\"",
		"The car ripped apart in the air.",
		"MELS",
		"Just alcohol addicts",
		"Official business, step aside.",
		"TRANSLATION:",
		"No 19-digit promo code for you.",
		"www.rickandmorty.com.",
		"Subtitle: Zip it.",
		"but always in subs that were built by big government programs.",
		"We are the ones who had one of our subs sunk by Godzilla.",
		"get ripped by the rocks, and we're like, \"Oh, this is not good.",
		"English translation: \"But more and more frequently, his mother...\"",
		"Translation: he says the bridge is closed.",
		"Captions: the ones on the photos are wrong, I told you that already twice",
	}
	for _, s := range keep {
		if v, why := Classify(s); v == Promo {
			t.Errorf("false positive: %q (%s)", s, why)
		}
	}
}

func TestRoundTripAndSamples(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(samplesDir(), "*.srt"))
	if len(files) == 0 {
		t.Skip("no samples")
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		d, err := Parse(f, b)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		// no drop: re-numbered output must parse to the same cues
		d2, err := Parse(f, d.Build(nil))
		if err != nil || len(d2.Cues) != len(d.Cues) {
			t.Fatalf("%s: round trip changed cue count", f)
		}
		fr := ScanFile(f)
		for _, h := range fr.Hits {
			t.Logf("%-55.55s #%-4d %-6v %-22s %q", filepath.Base(f), h.Cue.Index+1, map[Verdict]string{Promo: "PROMO", Suspect: "CHECK"}[h.Verdict], h.Reason, plainText(h.Cue.Text))
		}
	}
}

func TestCleanFileModes(t *testing.T) {
	dir := t.TempDir()
	src := "1\r\n00:00:02,000 --> 00:00:07,000\r\nDownloaded from YTS.BZ\r\n\r\n2\r\n00:00:08,000 --> 00:00:13,000\r\nOfficial YIFY movies site: YTS.BZ\r\n\r\n3\r\n00:00:45,333 --> 00:00:47,249\r\nWe are here.\r\n\r\n4\r\n00:00:48,000 --> 00:00:49,000\r\nBye.\r\n"
	p := filepath.Join(dir, "Türkçe.tur.srt")
	os.WriteFile(p, []byte(src), 0o644)

	fr := ScanFile(p)
	if len(fr.Hits) != 2 {
		t.Fatalf("hits=%d", len(fr.Hits))
	}
	n, err := CleanFile(fr, CleanOptions{Overwrite: false})
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	out, _ := os.ReadFile(filepath.Join(dir, "Türkçe.tur.clean.srt"))
	want := "1\r\n00:00:45,333 --> 00:00:47,249\r\nWe are here.\r\n\r\n2\r\n00:00:48,000 --> 00:00:49,000\r\nBye.\r\n"
	if string(out) != want {
		t.Fatalf("got %q", out)
	}
	n, err = CleanFile(fr, CleanOptions{Overwrite: true, Backup: true})
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	bak, _ := os.ReadFile(p + ".bak")
	if string(bak) != src {
		t.Fatal("backup differs")
	}
	if got, _ := os.ReadFile(p); string(got) != want {
		t.Fatal("overwrite differs")
	}
	// rescan of cleaned file: nothing left
	if fr2 := ScanFile(p); len(fr2.Hits) != 0 {
		t.Fatal("still has hits")
	}
	// .clean and .bak are never picked up as inputs
	files, _, _ := Collect([]string{dir}, true, nil)
	if len(files) != 1 || !strings.HasSuffix(files[0], "Türkçe.tur.srt") {
		t.Fatalf("collect: %v", files)
	}
}

func TestUTF16AndOtherFormats(t *testing.T) {
	dir := t.TempDir()
	// UTF-16LE with BOM
	s := "1\r\n00:00:01,000 --> 00:00:02,000\r\nDownloaded from YTS.MX\r\n\r\n2\r\n00:00:03,000 --> 00:00:04,000\r\nMerhaba dünya\r\n"
	var b []byte = []byte{0xFF, 0xFE}
	for _, r := range s {
		b = append(b, byte(r), byte(r>>8))
	}
	p := filepath.Join(dir, "a.srt")
	os.WriteFile(p, b, 0o644)
	fr := ScanFile(p)
	if fr.Encoding != "utf-16le" || len(fr.Hits) != 1 {
		t.Fatalf("%+v", fr)
	}
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	// the file stays UTF-16LE with its BOM (approved 15 Dec 2026: preserve encoding)
	want := []byte{0xFF, 0xFE}
	for _, r := range "1\r\n00:00:03,000 --> 00:00:04,000\r\nMerhaba dünya\r\n" {
		want = append(want, byte(r), byte(r>>8))
	}
	if got, _ := os.ReadFile(p); string(got) != string(want) {
		t.Fatalf("%q", got)
	}

	ass := "[Script Info]\nTitle: x\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:01.00,0:00:05.00,Default,,0,0,0,,{\\an8}Downloaded from YTS.MX\nDialogue: 0,0:00:06.00,0:00:08.00,Default,,0,0,0,,Hello, there\\Nfriend\n"
	pa := filepath.Join(dir, "b.ass")
	os.WriteFile(pa, []byte(ass), 0o644)
	fr = ScanFile(pa)
	if len(fr.Hits) != 1 {
		t.Fatalf("ass hits %d", len(fr.Hits))
	}
	CleanFile(fr, CleanOptions{Overwrite: true})
	got, _ := os.ReadFile(pa)
	if strings.Contains(string(got), "YTS") || !strings.Contains(string(got), "Hello, there") {
		t.Fatalf("%s", got)
	}

	sub := "{1}{1}23.976\n{50}{120}Downloaded from|YTS.MX\n{200}{260}Hello|there\n"
	ps := filepath.Join(dir, "c.sub")
	os.WriteFile(ps, []byte(sub), 0o644)
	fr = ScanFile(ps)
	if len(fr.Hits) != 1 {
		t.Fatalf("sub hits %d", len(fr.Hits))
	}

	// 8-bit Turkish (cp1254) bytes survive untouched
	cp := []byte("1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.MX\n\n2\n00:00:03,000 --> 00:00:04,000\nG\xfczel \xfeey\n")
	pc := filepath.Join(dir, "d.srt")
	os.WriteFile(pc, cp, 0o644)
	fr = ScanFile(pc)
	CleanFile(fr, CleanOptions{Overwrite: true})
	got, _ = os.ReadFile(pc)
	if string(got) != "1\n00:00:03,000 --> 00:00:04,000\nG\xfczel \xfeey\n" {
		t.Fatalf("%q", got)
	}
}

func TestMidFilmLinkIsOnlyChecked(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 200; i++ {
		txt := "Line " + strconv.Itoa(i)
		switch i {
		case 1:
			txt = "Downloaded from YTS.BZ"
		case 100:
			txt = "www.spyingforyou.gov.uk."
		case 110:
			txt = "-- Captions by VITA --"
		case 120:
			txt = "Subtitles: Someone"
		case 199:
			txt = "Subtitles: Arigon"
		}
		fmt.Fprintf(&b, "%d\n00:00:%02d,000 --> 00:00:%02d,500\n%s\n\n", i, i%60, i%60, txt)
	}
	p := filepath.Join(t.TempDir(), "x.srt")
	os.WriteFile(p, []byte(b.String()), 0o644)
	got := map[int]Verdict{}
	for _, h := range ScanFile(p).Hits {
		got[h.Cue.Index+1] = h.Verdict
	}
	if got[1] != Promo || got[100] != Suspect || got[110] != Promo || got[120] != Suspect || got[199] != Promo {
		t.Fatalf("%v", got)
	}
}
