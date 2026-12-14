package main

import (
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
