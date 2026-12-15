package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// film builds an .srt with n dialogue cues and the given text as cue number at.
func film(n, at int, text string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		t := "Just some dialogue."
		if i == at {
			t = text
		}
		fmt.Fprintf(&b, "%d\n00:%02d:%02d,000 --> 00:%02d:%02d,900\n%s\n\n", i, i/60, i%60, i/60, i%60, t)
	}
	return b.String()
}

func scanText(t *testing.T, s string) *FileReport {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.srt")
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	return ScanFile(p)
}

// Info cards that streaming services append ("More information at www…")
// are removed at the end of a film in any language, but only flagged mid-film.
func TestInfoCardLinks(t *testing.T) {
	end := []string{
		"MÁS INFORMACIÓN EN WWW.WANNATALKABOUTIT.COM.",
		"MAIS INFORMAÇÕES EM WWW.WANNATALKABOUTIT.COM.",
		"WWW.WANNATALKABOUTIT.COM'DAN BİLGİ VE DESTEK ALABİLİRSİNİZ",
		"Akıl sağlığı sorunlarına dair bilgi için www.wannatalkaboutit.com'u ziyaret edin.",
		"For more information, visit www.example.org",
		"Weitere Informationen unter www.example.com",
		"Daha fazla bilgi için: www.example.com",
	}
	for _, text := range end {
		fr := scanText(t, film(200, 199, text))
		if len(fr.Hits) != 1 || fr.Hits[0].Verdict != Promo || !fr.Hits[0].Remove {
			t.Errorf("end of film, want promo: %q -> %+v", text, fr.Hits)
		}
	}
	// the same generic sentence in the middle of a film is only a check row
	fr := scanText(t, film(200, 100, "For more information, visit www.example.org"))
	if len(fr.Hits) != 1 || fr.Hits[0].Verdict != Suspect || fr.Hits[0].Remove {
		t.Errorf("mid-film, want unticked check row: %+v", fr.Hits)
	}
	// dialogue that only mentions a domain stays a check row
	for _, text := range []string{
		"AARON'S WEBSITE, theinfo.org,",
		"www.rickandmorty.com.",
		"@historicbrentwood.info.",
		"Mail info@theranos.com or see www.theranos.com",
	} {
		fr := scanText(t, film(200, 199, text))
		if len(fr.Hits) != 1 || fr.Hits[0].Verdict != Suspect {
			t.Errorf("want check row only: %q -> %+v", text, fr.Hits)
		}
	}
	// an e-mail address in dialogue or on screen is not flagged at all
	for _, text := range []string{
		"They said it was randomly sent to info@theranos.com, the general email.",
		"to information@losangeles.gov, so action has been taken.",
		"HAS RECIBIDO UN MENSAJE SEGURO DE GDF065@PROTONMAIL.COM",
		"Dostępna na miejscu albo przez stronę GłosCzarnych@gmail.com.",
		"Μπορείτε να το αγοράσετε μέσω Venmo στο ΜαύρεςΦωνές@gmail.com.",
		"concierge@fyre.com",
	} {
		if v, why := Classify(text); v != Keep {
			t.Errorf("e-mail in dialogue flagged (%s): %q", why, text)
		}
	}
	// but an advert with an address is still promo
	if v, _ := Classify("Advertise your product here, contact ads@example.com"); v != Promo {
		t.Error("advert with an e-mail address must stay promo")
	}
	for _, text := range []string{"I need more information.", "Más información, por favor."} {
		if v, _ := Classify(text); v != Keep {
			t.Errorf("plain dialogue flagged: %q", text)
		}
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	dataDirOnce.Do(func() {})
	old := dataDirPath
	dataDirPath = t.TempDir()
	defer func() { dataDirPath = old }()

	s := defaultSettings()
	if s.Backup {
		t.Fatal(".bak backup must never be on by default")
	}
	s.Roots = []string{`D:\Movies`}
	s.rememberServer("nas")
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	got := loadSettings()
	if len(got.Roots) != 1 || got.Roots[0] != `D:\Movies` || got.LastServer != "nas" {
		t.Errorf("settings not restored: %+v", got)
	}
	if _, err := os.Stat(settingsPath() + ".tmp"); err == nil {
		t.Error("temp file left behind")
	}
	// a damaged file gives clean defaults instead of half-read values
	os.WriteFile(settingsPath(), []byte(`{"roots":["x"],"recursive":fal`), 0o644)
	if got := loadSettings(); len(got.Roots) != 0 || !got.Recursive || !got.Overwrite {
		t.Errorf("damaged settings not replaced by defaults: %+v", got)
	}
}

// A fresh portable copy must not inherit the folder list of an old %APPDATA%
// install (it would open with the real library lined up), only its options.
func TestLegacySettingsDropFolders(t *testing.T) {
	dataDirOnce.Do(func() {})
	old := dataDirPath
	dataDirPath = t.TempDir()
	defer func() { dataDirPath = old }()
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg) // os.UserConfigDir on Linux
	t.Setenv("APPDATA", cfg)         // and on Windows
	if err := os.MkdirAll(legacyDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(legacyDir(), "settings.json"),
		[]byte(`{"roots":["\\\\nas\\movies"],"recursive":false,"overwrite":true,"servers":["nas"],"last_server":"nas"}`), 0o644)
	got := loadSettings()
	if len(got.Roots) != 0 {
		t.Errorf("folders taken over from the old install: %v", got.Roots)
	}
	if got.Recursive || got.LastServer != "nas" {
		t.Errorf("options not taken over: %+v", got)
	}
	// the copy's own settings keep their folders
	got.Roots = []string{`D:\Movies`}
	got.save()
	if again := loadSettings(); len(again.Roots) != 1 {
		t.Errorf("own folders lost: %+v", again)
	}
}
