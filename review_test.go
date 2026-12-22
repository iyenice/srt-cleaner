package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Fixes from the 15 Dec review.

func TestMoreInfoFrenchAndTurkish(t *testing.T) {
	for _, s := range []string{
		"Pour plus d'informations, rendez-vous sur www.example.com",
		"Plus d’informations sur www.example.com",
		"DAHA FAZLA BİLGİ İÇİN WWW.EXAMPLE.COM",
		"Daha fazla bilgi için www.example.com",
	} {
		fr := scanText(t, film(200, 199, s))
		if len(fr.Hits) != 1 || fr.Hits[0].Verdict != Promo {
			t.Errorf("end of film, want promo: %q -> %+v", s, fr.Hits)
		}
	}
	// a Turkish line with İ/ı that is not promo stays untouched
	if v, why := Classify("İstanbul'a dönüyoruz, ışıklar yanıyor."); v != Keep {
		t.Errorf("plain Turkish dialogue flagged: %s", why)
	}
}

func TestOrphanTextGoesWithItsCue(t *testing.T) {
	src := "1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.BZ\n\nOfficial YIFY site\n\n2\n00:00:03,000 --> 00:00:04,000\nHello.\n"
	d, err := Parse("x.srt", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Cues) != 2 || !strings.Contains(d.Cues[0].Text, "Official YIFY site") {
		t.Fatalf("orphan text not part of cue 1: %+v", d.Cues)
	}
	if got := string(d.Build(nil)); got != src {
		t.Errorf("no-drop rebuild changed the file:\n%q\n%q", src, got)
	}
	want := "1\n00:00:03,000 --> 00:00:04,000\nHello.\n"
	if got := string(d.Build(map[int]bool{0: true})); got != want {
		t.Errorf("dropping cue 1 left text behind:\n%q", got)
	}
	// a kept cue keeps its blank line and second half
	if got := string(d.Build(map[int]bool{1: true})); !strings.Contains(got, "YTS.BZ\n\nOfficial YIFY site") {
		t.Errorf("kept cue lost its second half:\n%q", got)
	}
	// text before the first cue is a header, not part of any cue
	d, _ = Parse("x.srt", []byte("Created by someone\n\n1\n00:00:01,000 --> 00:00:02,000\nHi\n"))
	if len(d.Cues) != 1 || strings.Contains(d.Cues[0].Text, "Created") {
		t.Errorf("header glued to a cue: %+v", d.Cues)
	}
	// VTT NOTE blocks stay separate
	d, _ = Parse("x.vtt", []byte("WEBVTT\n\n00:01.000 --> 00:02.000\nHi\n\nNOTE keep me\n\n00:03.000 --> 00:04.000\nBye\n"))
	if len(d.Cues) != 2 || strings.Contains(d.Cues[0].Text, "NOTE") {
		t.Errorf("NOTE glued to a cue: %+v", d.Cues)
	}
}

// TestPrefilterIsExact: the literal prefilter only skips work. Every verdict
// with it must equal the verdict without it, on the corpus and real files.
func TestPrefilterIsExact(t *testing.T) {
	var texts []string
	for _, e := range loadCorpus(t, "testdata/corpus.tsv") {
		texts = append(texts, e.text)
	}
	fs, _ := filepath.Glob(filepath.Join(samplesDir(), "*.srt"))
	for _, f := range fs {
		b, _ := os.ReadFile(f)
		if d, err := Parse(f, b); err == nil {
			for _, c := range d.Cues {
				texts = append(texts, c.Text)
			}
		}
	}
	texts = append(texts, "ſubſcene", "Kelegram: @x", "RARBİG", "DOWNLOADED FROM YTS.MX")
	for _, s := range texts {
		comparePrefilter(t, s)
	}
}

func comparePrefilter(t *testing.T, s string) {
	usePrefilter = true
	v1, r1 := Classify(s)
	usePrefilter = false
	v2, r2 := Classify(s)
	usePrefilter = true
	if v1 != v2 || r1 != r2 {
		t.Fatalf("prefilter changed the verdict for %q: %v %q vs %v %q", s, v1, r1, v2, r2)
	}
}

func FuzzClassifyPrefilter(f *testing.F) {
	for _, s := range []string{"Downloaded from YTS.MX", "Subtitles by X", "Telegram: @x", "ſubſcene", "MÁS INFORMACIÓN EN WWW.X.COM", "Encoded by the Enigma"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) { comparePrefilter(t, s) })
}

// reference versions of the hand-written fast paths
var invisibleRe = regexp.MustCompile(`[\x{00ad}\x{200b}-\x{200f}\x{202a}-\x{202e}\x{2060}\x{2066}-\x{2069}\x{feff}]`)

func plainTextRegex(s string) string {
	s = strings.Join(invisibleRe.Split(s, -1), "") // not ReplaceAll: it would also change invalid UTF-8
	s = tagSpace.Replace(s)
	s = tagRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

var tagRe, spaceRe = regexp.MustCompile(`<[^>]*>|\{[^}]*\}`), regexp.MustCompile(`\s+`)

var blankLineSep = regexp.MustCompile(`\r?\n[ \t]*\r?\n(?:[ \t]*\r?\n)*`)

func splitBlocks(s string) []string {
	var out []string
	for _, sp := range splitBlockSpans(s) {
		out = append(out, s[sp[0]:sp[1]])
	}
	return out
}

func checkFastPaths(t *testing.T, s string) {
	if a, b := plainText(s), plainTextRegex(s); a != b {
		t.Fatalf("plainText(%q) = %q, regex version %q", s, a, b)
	}
	a, b := splitBlocks(s), blankLineSep.Split(s, -1)
	if strings.Join(a, "\x00|") != strings.Join(b, "\x00|") || len(a) != len(b) {
		t.Fatalf("splitBlocks(%q) = %q, regex version %q", s, a, b)
	}
}

func TestFastPathsMatchRegex(t *testing.T) {
	for _, s := range []string{"", "a", "<i>x</i>", "{\\an8}y", "<no close", "{no close", "a\n\nb", "a\r\n\r\nb", "a\n \t\n\n  \nb", "a\r\nb", "a\n\r\n \r\nb", "\n\n", "x\r\r\n\ny", "a\n\n", "|\\N\\h\x00 z"} {
		checkFastPaths(t, s)
	}
	fs, _ := filepath.Glob(filepath.Join(samplesDir(), "*.srt"))
	for _, f := range fs {
		b, _ := os.ReadFile(f)
		checkFastPaths(t, string(b))
	}
}

func FuzzFastPaths(f *testing.F) {
	for _, s := range []string{"<i>a</i>\n\n{b}", "a\r\n \r\n\r\nb", "x\n\t\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) { checkFastPaths(t, s) })
}
