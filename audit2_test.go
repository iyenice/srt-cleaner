package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

// Ordinary dialogue that holds an advert word. Found by the audit of 22 Dec
// 2026: each of these was removed. Never at the start, middle or end.
func TestDialogueWithAdvertWords(t *testing.T) {
	for _, s := range []string{
		"I sent a telegram across the Channel.", "Send a telegram to the harbour, then the channel opens.", "The telegram said nothing about the channel.",
		"Subs by Norway, sir. Three of them.", "This is the official crime scene site: stay back.", "Use the official site: it's safer.", "Official launch site: Baikonur.",
		"Encoded: attack at dawn.", "Subs: three of them, sir.", "Sync: now!", "Ripped: my best dress.", "Captions: none.", "Subtitles: off",
		"He downloaded from www.example.com, officer.", "I advertise your business on Facebook.com, okay?", "Is it on RARBG?", "My yify friend is here",
		"Caption provided by witnesses.", "Translated by monks in the twelfth century.", "Timing by ear is hard, son.",
		"Synchro: gotowe", "Revisione: domani", "Obrada: hotovo", "Felirat: nincs", "Prevod: laže", "Titulky: vypnuto", "字幕：他已经死了", "ترجمة: لا أفهم",
		"Synchro: Hans, komm her", "Prevela Marija jednu starinu", "Přeložil Karel dopis včera", "Tłumaczył Janek całą noc", "Preveo Marko brata do bolnice",
		"ENCODED: ATTACK AT DAWN", "SUBS: THREE OF THEM", "Captions: On", "Subtitles: English",
	} {
		for _, at := range []int{3, 100, 198} {
			if verdictAt(t, s, at) == Promo {
				t.Errorf("removed at cue %d: %q", at, s)
			}
		}
	}
}

// One cue that holds an advert and a line of dialogue is shown, never ticked.
func TestAdvertAndDialogueInOneCue(t *testing.T) {
	for _, s := range []string{
		"Downloaded from YTS.BZ\nDon't leave me, John.", "I love you.\nDownloaded from YTS.BZ", "- Where is he?\n- Official YIFY movies site: YTS.BZ",
		"Napisy: Anna\nGdzie jesteś, kochanie", "Subtitles by John Smith\nWhere were you last night",
	} {
		for _, at := range []int{3, 100, 198} {
			if v := verdictAt(t, s, at); v == Promo {
				t.Errorf("removed at cue %d: %q", at, s)
			}
		}
		if verdictAt(t, s, 3) != Suspect {
			t.Errorf("not shown as a check row: %q", s)
		}
	}
	for _, s := range []string{ // real adverts of several lines are still removed
		"Downloaded from\nYTS.BZ", "Official YIFY movies site:\nYTS.BZ", "Support us and become VIP member\nto remove all ads from www.OpenSubtitles.org",
		"Advertise your product or brand here\ncontact www.OpenSubtitles.org today", "Subtitles by\nJohn Smith", "Traduction : Marie\nSynchro : Paul",
		"Please rate this subtitle at www.osdb.link/abc\nHelp other users to choose the best subtitles", "Subtitles by explosiveskull\nwww.OpenSubtitles.org",
	} {
		if v := verdictAt(t, s, 3); v != Promo {
			t.Errorf("advert no longer removed (%v): %q", v, s)
		}
	}
}

func utf16File(s string) []byte {
	var b []byte
	for _, c := range utf16.Encode([]rune("\ufeff" + s)) {
		b = append(b, byte(c), byte(c>>8))
	}
	return b
}

// Notepad can save rules.txt as "Unicode" (UTF-16). The rules were then
// silently ignored: a line you protect with "keep" would be removed.
func TestRulesFileAsUTF16(t *testing.T) {
	withRulesDir(t)
	os.WriteFile(rulesPath(), utf16File("keep: www.myshow.com\r\nremove: acme subs\r\n"), 0o644)
	ur, err := readUserRules()
	if err != nil || len(ur.Keep) != 1 || len(ur.Remove) != 1 {
		t.Fatalf("%+v %v", ur, err)
	}
	if ur, err = addUserRule(ruleKindRemove, "hello world"); err != nil || len(ur.Remove) != 2 || len(ur.Keep) != 1 {
		t.Fatalf("after adding: %+v %v", ur, err)
	}
	if ur, err = readUserRules(); err != nil || len(ur.Remove) != 2 || len(ur.Keep) != 1 {
		t.Errorf("read back: %+v %v", ur, err)
	}
}

// A rules.txt that is there but cannot be read must be an error, not "no rules".
func TestUnreadableRulesAreAnError(t *testing.T) {
	withRulesDir(t)
	if _, err := readUserRules(); err != nil {
		t.Errorf("no file is fine: %v", err)
	}
	os.Mkdir(rulesPath(), 0o755)
	if _, err := readUserRules(); err == nil {
		t.Error("no error")
	}
}

func TestIgnoredRuleLinesAreReported(t *testing.T) {
	ur := parseUserRules("# note\nkeep: www.myshow.com\nkeep www.other.com\nremove: abc\nremove: acme subs\nremove: ACME subs\n")
	if len(ur.Ignored) != 2 || !strings.Contains(ur.Ignored[0], "www.other.com") || !strings.Contains(ur.Ignored[1], "abc") {
		t.Errorf("ignored: %q", ur.Ignored)
	}
}

// "keep" wins over "remove", so a new remove rule for a kept line does nothing.
func TestRemoveRuleAgainstKeepRuleIsRefused(t *testing.T) {
	withRulesDir(t)
	if _, err := addUserRule(ruleKindKeep, "www.myshow.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := addUserRule(ruleKindRemove, "visit www.myshow.com"); err == nil || !strings.Contains(err.Error(), "keep") {
		t.Errorf("got %v", err)
	}
}

// Old Mac line endings (CR only) are not understood; the file must be named
// as skipped, not counted (and remembered) as clean.
func TestCROnlyFileIsReported(t *testing.T) {
	p := filepath.Join(t.TempDir(), "mac.srt")
	os.WriteFile(p, []byte(strings.ReplaceAll(promoSRT, "\r\n", "\r")), 0o644)
	if b, _ := os.ReadFile(p); strings.Contains(string(b), "\n") {
		os.WriteFile(p, []byte(strings.ReplaceAll(string(b), "\n", "\r")), 0o644)
	}
	if fr := ScanFile(p); fr.Skipped == "" {
		t.Errorf("not reported: %d cues, %d hits", fr.Cues, len(fr.Hits))
	}
}

// ---- gaps found by breaking the code on purpose (22 Dec 2026) ----

// CleanFile must depend on the read-back check, not only have one.
func TestSaveDependsOnTheReadBackCheck(t *testing.T) {
	p, fr := scanned(t, "v.srt", promoSRT)
	before, _ := os.ReadFile(p)
	defer func() { verify = verifyRebuild }()
	verify = func(*Doc, map[int]bool, []byte, string) error { return errors.New("bad output") }
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); !errors.Is(err, errUnsafe) {
		t.Errorf("err = %v", err)
	}
	if now, _ := os.ReadFile(p); string(now) != string(before) {
		t.Error("the file was changed although the check failed")
	}
}

func TestCleanCopyTargetIsAFolder(t *testing.T) {
	p, fr := scanned(t, "v.srt", promoSRT)
	dir := strings.TrimSuffix(p, ".srt") + ".clean.srt"
	os.Mkdir(dir, 0o755)
	if _, err := CleanFile(fr, CleanOptions{}); !errors.Is(err, errUnsafe) {
		t.Errorf("err = %v", err)
	}
}

// Without punctuation, so that only the check under test can hold these back.
func TestLongAndGluedCuesWithoutPunctuation(t *testing.T) {
	long := "Downloaded from YTS.BZ " + strings.Repeat("and then he told me everything ", 80)
	glued := "Downloaded from YTS.BZ 00:00:03,000 -> 00:00:04,000 and then he told me"
	for _, s := range []string{long, glued} {
		if v := verdictAt(t, s, 3); v != Suspect {
			t.Errorf("%v for %.60q", v, s)
		}
	}
}

// Credits only count in the first 10 cues and the last 10% (at least 15).
func TestCreditZones(t *testing.T) {
	for at, want := range map[int]Verdict{1: Promo, 10: Promo, 11: Suspect, 12: Suspect, 180: Suspect, 181: Promo, 200: Promo} {
		if v := verdictAt(t, "Subtitles: Arigon", at); v != want {
			t.Errorf("cue %d of 200: %v, want %v", at, v, want)
		}
	}
}

func TestLogRotationKeepsTheOldLog(t *testing.T) {
	withRulesDir(t)
	p := filepath.Join(dataDir(), "srtclean.log")
	big := strings.Repeat("x", maxLogSize+1)
	os.WriteFile(p, []byte(big), 0o644)
	lw := &logWriter{}
	lw.Printf("new entry")
	if lw.save() == "" {
		t.Fatal("not saved")
	}
	old, _ := os.ReadFile(filepath.Join(dataDir(), "srtclean.old.log"))
	now, _ := os.ReadFile(p)
	if string(old) != big || !strings.Contains(string(now), "new entry") || len(now) > 100 {
		t.Errorf("old %d bytes, new %q", len(old), short(string(now), 60))
	}
}

// "Skip unchanged files" trusts earlier results, so every change to the rules
// needs a new judgeVersion. When this fails: raise judgeVersion in checked.go
// and put the new pair here.
func TestJudgeVersionFollowsTheRules(t *testing.T) {
	h := sha256.New()
	for _, rs := range [][]rule{promoRules, suspectRules} {
		for _, ru := range rs {
			fmt.Fprintf(h, "%s|%s|%v|%v\n", ru.re, ru.reason, ru.need, ru.veto)
		}
	}
	const wantVersion, wantRules = "2026-12-22b", "9aeac814af9e7bb2"
	if got := fmt.Sprintf("%x", h.Sum(nil))[:16]; judgeVersion != wantVersion || got != wantRules {
		t.Errorf("rules %s with judgeVersion %s; expected %s with %s", got, judgeVersion, wantRules, wantVersion)
	}
}

// Some shares keep times to 2 seconds and an edit can keep the length: only
// the bytes show such a change. Between scan and clean, and during the save.
func TestSameSizeSameTimeEditIsNoticed(t *testing.T) {
	edit := func(p string) string {
		st, _ := os.Stat(p)
		b, _ := os.ReadFile(p)
		s := strings.Replace(string(b), "Downloaded", "DOWNLOADED", 1)
		os.WriteFile(p, []byte(s), 0o644)
		os.Chtimes(p, st.ModTime(), st.ModTime())
		return s
	}
	p, fr := scanned(t, "a.srt", promoSRT)
	want := edit(p)
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); !errors.Is(err, errFileChanged) {
		t.Errorf("edit after the scan: %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != want || want == promoSRT {
		t.Error("the edit was lost")
	}
	p, fr = scanned(t, "b.srt", promoSRT)
	testHook = func(stage string) error {
		if stage == "written" {
			want = edit(p)
		}
		return nil
	}
	defer func() { testHook = nil }()
	if _, err := CleanFile(fr, CleanOptions{Overwrite: true}); !errors.Is(err, errFileChanged) {
		t.Errorf("edit during the save: %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != want {
		t.Error("the edit made during the save was lost")
	}
}

func TestLooseTextWithoutPunctuationAfterAdvert(t *testing.T) {
	if v := verdictAt(t, "Downloaded from YTS.BZ\n\nand then he left", 3); v != Suspect {
		t.Errorf("%v", v)
	}
}

func TestJudgeIDHoldsTheVersion(t *testing.T) {
	want := fmt.Sprintf("%x", sha256.Sum256([]byte(judgeVersion+"\n")))[:16]
	if got := judgeID(nil); got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// ---- second review: mistakes made by the fixes of the first ----

func TestAdvertsStillRemovedAfterTheAudit(t *testing.T) {
	for _, s := range []string{
		"Join us: t.me/subsgroup", "Follow @moviesubs on t.me/moviesubs", "Telegram: @subsgroup", "Our telegram channel https://t.me/abc",
		"If you or someone you know is struggling.\nMore information at www.wannatalkaboutit.com.",
		"If you need help, you are not alone.\nMore information at\nwww.wannatalkaboutit.com",
		"Captioning made possible by\nWarner Bros.", "Subtitles by\nMurat K.", "Captioned by\nMedia Access Group at WGBH\naccess.wgbh.org",
		"YIFY", "RARBG.com", "Ripped by RARBG", "== sync, corrected by elderman ==",
	} {
		if v := verdictAt(t, s, 198); v != Promo {
			t.Errorf("no longer removed (%v): %q", v, s)
		}
	}
	for _, s := range []string{"We have a telegram channel, you know.", "My yify friend is here"} {
		if v := verdictAt(t, s, 100); v != Suspect {
			t.Errorf("should be a check row (%v): %q", v, s)
		}
	}
}

// Your own rule on a card of several lines ticks it, whatever the lines are.
func TestOwnRuleOnACardOfSeveralLines(t *testing.T) {
	card := "Good evening from Acme.\nVisit www.acme-films.com today."
	for _, rule := range []string{"remove: www.acme-films.com", "remove: " + normPhrase(card)} {
		withRules(t, "")
		fr := scanText(t, film(200, 50, card))
		ur := withRules(t, rule)
		if v := verdictAt(t, card, 50); v != Promo {
			t.Errorf("scan with %q: %v", rule, v)
		}
		hits, _ := applyUserRules(ur, []*FileReport{fr})
		if len(hits) != 1 || !hits[0].Remove {
			t.Errorf("adding %q does not tick the row", rule)
		}
	}
}
