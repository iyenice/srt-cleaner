package main

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// Lines people say or read in films. None may be ticked, wherever it stands.
func TestDialogueThatLooksLikeAnAdvert(t *testing.T) {
	for _, s := range []string{
		"I lost two hundred quid on Bet365.",
		"Stick a tenner on Bet365 for the Derby.",
		"Use promo code SPARKY at checkout for ten percent off.",
		"Enter promo code at checkout.",
		"Promo code: Thunder",
		"Downloaded from the company site, www.initech.com",
		"Downloaded from my dad's site, bobsburgers.com",
		"Official government site: www.irs.gov",
		"translated by monks", "ripped by wolves", "timed by experts", "encoded by germans", "corrected by hand",
		"Encoded: Eyes Only", "Encoded: Message", "Ripped: Jeans",
		"Çeviri: Hayır", "Çeviri: Evet", "Altyazı: Türkçe", "Altyazı: Yok", "ALTYAZI: KAPALI", "Altyazı: İngilizce", "Senkron: Tamam",
		"I found @lucy on Telegram.", "She's @lucy on Telegram",
		"Traduction: Non", "Traduction : Impossible", "Sous-titres: Allemand", "Synchro: Maintenant",
		"Traduzione: Niente", "Revisione: Domani", "Revisione: Completa", "Sottotitoli: Italiano",
		"Traducción: Nada", "Subtítulos: Español", "Corrección: Dos", "Tradução: Nada", "Legendas: Português",
		"Übersetzung: Nein", "Untertitel: Deutsch", "Napisy: Nie", "Napisy: Polskie", "Korekta: Jutro", "Překlad: Ne",
		"Перевод: Нет", "Субтитры: Русские", "Çeviren Hayır",
		"Legenda głosi, że tu był skarb.", "Tekster er vigtige.",
	} {
		for _, at := range []int{1, 3, 100, 195, 200} {
			if verdictAt(t, s, at) == Promo {
				_, why := Classify(s)
				t.Errorf("cue %d: %q would be removed (%s)", at, s, why)
			}
		}
	}
}

func TestMoreCreditsAndSites(t *testing.T) {
	for _, s := range []string{ // at the start or end only
		"Çeviri ve Düzenleme: Tuğçe Şahin", "Çeviren\nBurak Öztürk", "Altyazı çevirmeni: Selin Öztürk", "Alt yazı çevirmeni:\nAyşe Demir", "ÇEVİRMEN: Ali Veli",
		"Traduction et adaptation : Sophie Martin", "Tekster: Mette Hansen", "Svensk text: Karin Lindqvist", "Legenda: Rafael Souza",
		"Υποτιτλισμός: Νίκος Παππάς", "Prijevod titlova: Ana Kovač",
		"Translated by monks of Zen", "Synced and corrected by honeybunny", "sync by n17t01", "subs by honeybunny",
	} {
		if v := verdictAt(t, s, 3); v != Promo {
			if s == "Translated by monks of Zen" { // small letters in a longer name: only shown
				continue
			}
			t.Errorf("start: %q is %v", s, v)
		}
		if verdictAt(t, s, 100) == Promo {
			t.Errorf("middle: %q would be removed", s)
		}
	}
	for _, s := range []string{ // anywhere: these names are nothing but subtitle sites
		"Visita www.subdivx.com\npara más subtítulos", "Baixe mais legendas em\nwww.legendas.tv", "Visita il nostro sito www.subspedia.tv",
		"Napisy pobrane z NapiProjekt", "www.tvsubtitles.net", "Join @subs_daily on Telegram\nfor new episodes", "Downloaded from YTS.MX", "Official YIFY movies site: YTS.MX",
		"Bet365: 100% bonus at www.bet365.com",
	} {
		if v := verdictAt(t, s, 100); v != Promo {
			t.Errorf("middle: %q is %v", s, v)
		}
	}
	if v := verdictAt(t, "İyi seyirler.\nÇeviri: www.turkcealtyazi.org", 2); v != Promo {
		t.Error("greeting above a site name", v)
	}
}

// Notepad may save settings.json with a byte-order mark or as UTF-16.
func TestSettingsSavedByNotepad(t *testing.T) {
	js := `{"roots":["\\\\nas\\Dizi İzle"]}`
	for name, b := range map[string][]byte{"bom": append(append([]byte{}, utf8BOM...), js...), "utf-16": encode16(js, false, true)} {
		withRulesDir(t)
		os.WriteFile(settingsPath(), b, 0o644)
		if s := loadSettings(); len(s.Roots) != 1 || s.Roots[0] != `\\nas\Dizi İzle` || s.Note != "" {
			t.Errorf("%s: %q %s", name, s.Roots, s.Note)
		}
	}
}

// A settings file that is there but cannot be read is never replaced by the
// defaults.
func TestUnreadableSettingsAreLeftAlone(t *testing.T) {
	withRulesDir(t)
	os.Mkdir(settingsPath(), 0o755) // reading a folder fails, for root as well
	s := loadSettings()
	if s.Note == "" || s.unread == nil {
		t.Fatal("not noticed")
	}
	if err := s.save(); err == nil || !errors.Is(err, s.unread) {
		t.Error("saved over it:", err)
	}
	withRulesDir(t)
	os.WriteFile(settingsPath(), []byte("{broken"), 0o644)
	s = loadSettings()
	if !strings.Contains(s.Note, "damaged") || s.save() != nil {
		t.Error(s.Note)
	}
}
