package main

import (
	"os"
	"strings"
	"testing"
)

func withRulesDir(t *testing.T) {
	t.Helper()
	dataDirOnce.Do(func() {})
	old := dataDirPath
	dataDirPath = t.TempDir()
	t.Cleanup(func() { dataDirPath = old; customRules.Store(nil) })
}

func TestUserRulesParseAndMatch(t *testing.T) {
	ur := parseUserRules("\xef\xbb\xbf# comment\nremove: WannaTalkAboutIt.com\nKEEP:  www.rickandmorty.com \nremove: abc\nnonsense line\nremove: wannatalkaboutit.com\n")
	if len(ur.Remove) != 1 || ur.Remove[0] != "wannatalkaboutit.com" || len(ur.Keep) != 1 {
		t.Fatalf("parsed wrong: %+v", ur)
	}
	if v, why, ok := ur.match("MÁS INFORMACIÓN EN WWW.WANNATALKABOUTIT.COM."); !ok || v != Promo || !strings.HasPrefix(why, userRulePrefix) {
		t.Errorf("remove rule did not match: %v %q %v", v, why, ok)
	}
	if v, _, ok := ur.match("www.rickandmorty.com."); !ok || v != Keep {
		t.Error("keep rule did not match")
	}
	if _, _, ok := ur.match("Just some dialogue."); ok {
		t.Error("matched plain dialogue")
	}
	// keep wins when both match
	both := parseUserRules("remove: example.com\nkeep: example.com/show\n")
	if v, _, ok := both.match("Visit example.com/show tonight"); !ok || v != Keep {
		t.Error("keep must win over remove")
	}
	var none *UserRules
	if _, _, ok := none.match("x"); ok {
		t.Error("nil rules matched")
	}
}

func TestUserRulesInClassify(t *testing.T) {
	withRulesDir(t)
	if v, _ := Classify("Brought to you by Acme Subs Team"); v != Keep {
		t.Skip("built-in rules already flag the test line")
	}
	ur, err := addUserRule(ruleKindRemove, "  Acme   SUBS team ")
	if err != nil {
		t.Fatal(err)
	}
	customRules.Store(ur)
	// a custom remove rule is promo anywhere in the film, formatting tags ignored
	fr := scanText(t, film(200, 100, "<i>Brought to you by ACME Subs Team</i>"))
	if len(fr.Hits) != 1 || fr.Hits[0].Verdict != Promo || !fr.Hits[0].Remove {
		t.Fatalf("custom remove rule not applied: %+v", fr.Hits)
	}
	// a keep rule silences a built-in check row
	ur, err = addUserRule(ruleKindKeep, "www.rickandmorty.com")
	if err != nil {
		t.Fatal(err)
	}
	customRules.Store(ur)
	if fr := scanText(t, film(200, 100, "www.rickandmorty.com.")); len(fr.Hits) != 0 {
		t.Errorf("keep rule not applied: %+v", fr.Hits)
	}
	// both rules survive a reload from rules.txt, which stays hand-editable
	got := mustRules(t)
	if len(got.Remove) != 1 || got.Remove[0] != "acme subs team" || len(got.Keep) != 1 {
		t.Errorf("reload: %+v", got)
	}
	b, _ := os.ReadFile(rulesPath())
	if !strings.HasPrefix(string(b), "#") || !strings.Contains(string(b), "remove: acme subs team\n") {
		t.Errorf("rules.txt not readable:\n%s", b)
	}
	if _, err := addUserRule(ruleKindRemove, " a "); err == nil {
		t.Error("too-short phrase accepted")
	}
}

func TestApplyUserRulesToPreview(t *testing.T) {
	withRulesDir(t)
	fr := scanText(t, film(200, 100, "MÁS INFORMACIÓN EN WWW.EXAMPLE-HELP.ORG.")+"")
	fr2 := scanText(t, film(200, 100, "www.rickandmorty.com."))
	if len(fr.Hits) != 1 || fr.Hits[0].Verdict != Suspect || len(fr2.Hits) != 1 {
		t.Fatalf("setup: %+v %+v", fr.Hits, fr2.Hits)
	}
	if got := suggestPhrase(fr.Hits[0]); got != "example-help.org" {
		t.Errorf("suggested phrase %q", got)
	}
	ur := parseUserRules("remove: example-help.org\nkeep: rickandmorty.com\n")
	hits, changed := applyUserRules(ur, []*FileReport{fr, fr2})
	if changed != 2 || len(hits) != 1 || hits[0].Verdict != Promo || !hits[0].Remove || len(fr2.Hits) != 0 {
		t.Errorf("preview not updated: changed=%d hits=%+v", changed, hits)
	}
	// rows that are already cleaned are never touched
	hits[0].State = "removed ✓"
	if _, changed := applyUserRules(parseUserRules("keep: example-help.org\n"), []*FileReport{fr}); changed != 0 || len(fr.Hits) != 1 {
		t.Error("finished row was changed")
	}
}

func mustRules(t *testing.T) *UserRules {
	t.Helper()
	ur, err := readUserRules()
	if err != nil {
		t.Fatal(err)
	}
	return ur
}
