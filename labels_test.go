package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestForeignCredits(t *testing.T) {
	for _, s := range []string{
		"Traduction : Marie Dupont", "Traduzione: IScrew", "Vertaling: Jan de Vries", "Vertaald door: Suurtje", "Перевод: Иван Петров",
		"Субтитры сделал DimaTorzok", "Übersetzung: Max Mustermann", "Untertitel von Stephanie Geiges", "Tłumaczenie: Grupa Hatak",
		"Překlad: Titulky Team", "Översättning: Anna Berg", "Oversat af Nikolaj Hansen", "Fordította: Kovács Péter", "Μετάφραση: Νίκος",
		"Çeviren: Mehmet Kaya", "ÇEVİREN: ESEKHERIF",
		"Traduction : Marie\nSynchro : Paul", "Traduction & synchro: Marie", "<i>Traducerea: Alex</i>", "- Vertaling: Jan -", "Phụ đề bởi Minh", "Subtítulos por aRGENTeaM", "Traducido por Juan Pérez",
	} {
		for _, at := range []int{2, 198} {
			if v := verdictAt(t, s, at); v != Promo {
				t.Errorf("%q at %d: %v", s, at, v)
			}
		}
		if v := verdictAt(t, s, 100); v == Promo {
			t.Errorf("%q removed in the middle of a film", s)
		}
	}
	// a script without capitals, or a nickname in small letters: could be
	// dialogue, so it is shown but never ticked
	for _, s := range []string{"ترجمة: أحمد", "תרגום: דני", "字幕：某某字幕组", "Altyazı: planetdp", "Legendas: imfreemozart"} {
		if v := verdictAt(t, s, 2); v != Suspect {
			t.Errorf("%q: %v, want a check row", s, v)
		}
	}
	for _, s := range []string{
		"Traduction : il est complètement fou, ton frère, et je ne veux plus jamais le voir ici", "Traduction : il ment.", "Traduzione: sei licenziato!",
		"Übersetzt von wem?", "La traduction est mauvaise", "Перевод: он врёт!", "Это перевод", "Vertaald door mijn moeder", "Traducido por mi hermana.",
		"Titulky jsou špatně", "Mówi, że to tłumaczenie", "Revisione dell'auto domani", "Prevela me je preko ulice", "Tłumaczył mi to wczoraj",
		"Son çeviri: berbat olmuş, tekrar yap.", "Synchro?", "Korekta", "Traducido por accidente", "Traduction : il ment", "\"Translated by Constance Garnett.\" That's who ruined it.",
		"Use promo code PIZZA at checkout, it's half off.", "Untertitel von allen Filmen",
	} {
		if v := verdictAt(t, s, 3); v == Promo {
			t.Errorf("dialogue would be removed: %q", s)
		}
	}
}

// Every cue of the real samples, judged as if it stood at the very start of a
// film, where all rules apply. SRTCLEAN_SAMPLES only.
func TestRealDialogueAtTheStart(t *testing.T) {
	dir := os.Getenv("SRTCLEAN_SAMPLES")
	if dir == "" {
		t.Skip("set SRTCLEAN_SAMPLES")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.srt"))
	n, got := 0, map[string]int{}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		d, err := Parse(f, b)
		if err != nil {
			continue
		}
		for _, c := range d.Cues {
			n++
			c.Index = 0
			v, why := Classify(c.Text)
			if v, why = safeVerdict(v, why, c, len(d.Cues)); v == Promo {
				got[why+"  <-  "+short(c.Text, 90)]++
			}
		}
	}
	t.Logf("%d real cues", n)
	for k, c := range got {
		t.Logf("%3d x %s", c, k)
	}
}
