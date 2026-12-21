package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func scanSRT(t *testing.T, s string) *FileReport {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.srt")
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	return ScanFile(p)
}

func withRules(t *testing.T, rules string) *UserRules {
	t.Helper()
	old := customRules.Load()
	t.Cleanup(func() { customRules.Store(old) })
	ur := parseUserRules(rules)
	customRules.Store(ur)
	return ur
}

// A rule added from the preview must pass the same safety checks as a scan:
// a cue that also holds dialogue after a blank line is shown, never ticked.
func TestNewRuleKeepsSafetyChecks(t *testing.T) {
	withRules(t, "")
	for name, s := range map[string]string{
		"dialogue after blank line": "1\n00:00:01,000 --> 00:00:02,000\nVisit www.example.com now\n\nDon't leave me, John.\n\n2\n00:00:05,000 --> 00:00:06,000\nHi.\n",
		"glued timing":              "1\n00:00:01,000 --> 00:00:02,000\nVisit www.example.com now\n2\n00:00:03,000 -> 00:00:04,000\nDon't leave me, John.\n\n3\n00:00:05,000 --> 00:00:06,000\nHi.\n",
	} {
		fr := scanSRT(t, s)
		if len(fr.Hits) == 0 {
			t.Fatalf("%s: setup: no hit", name)
		}
		ur := withRules(t, "remove: www.example.com")
		hits, _ := applyUserRules(ur, []*FileReport{fr})
		for _, h := range hits {
			if h.Remove {
				t.Errorf("%s: ticked a cue that holds dialogue: %q", name, h.Cue.Text)
			}
		}
		for _, h := range ScanFile(fr.Path).Hits {
			if h.Remove {
				t.Errorf("%s: rescan ticks it: %q", name, h.Cue.Text)
			}
		}
	}
}

// A too broad rule added from the preview is not ticked, as after a scan.
func TestNewRuleRunawayNotTicked(t *testing.T) {
	withRules(t, "")
	var b strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&b, "%d\n00:00:%02d,000 --> 00:00:%02d,500\nLook at www.example.com number %d\n\n", i, i, i, i)
	}
	fr := scanSRT(t, b.String())
	ur := withRules(t, "remove: www.example.com")
	hits, _ := applyUserRules(ur, []*FileReport{fr})
	if len(hits) != 30 {
		t.Fatalf("hits %d", len(hits))
	}
	for _, h := range hits {
		if h.Remove {
			t.Fatal("a rule that hits 30 lines of one file must not be ticked")
		}
	}
	// a further rule must not stack the note or change these rows
	why := hits[0].Reason
	ur = withRules(t, "remove: www.example.com\nremove: something else")
	hits, n := applyUserRules(ur, []*FileReport{fr})
	if hits[0].Reason != why || n != 0 {
		t.Errorf("reason %q -> %q, changed %d", why, hits[0].Reason, n)
	}
}

// Rows you unticked stay unticked when you add another rule.
func TestNewRuleKeepsYourUntick(t *testing.T) {
	withRules(t, "remove: www.example.com")
	fr := scanSRT(t, "1\n00:00:01,000 --> 00:00:02,000\nVisit www.example.com now\n\n2\n00:00:05,000 --> 00:00:06,000\nsee www.other.org\n")
	if len(fr.Hits) != 2 || !fr.Hits[0].Remove {
		t.Fatalf("setup: %+v", fr.Hits)
	}
	fr.Hits[0].Remove = false
	ur := withRules(t, "remove: www.example.com\nremove: www.other.org")
	hits, n := applyUserRules(ur, []*FileReport{fr})
	if hits[0].Remove {
		t.Error("the untick was undone")
	}
	if !hits[1].Remove || n != 1 {
		t.Errorf("the new rule must tick its row: %+v changed=%d", hits[1], n)
	}
}

// Only the first 2000 characters of a cue are judged, so a longer one is
// shown but never ticked: the rest could be dialogue.
func TestVeryLongCueIsNotTicked(t *testing.T) {
	withRules(t, "")
	fr := scanSRT(t, "1\n00:00:01,000 --> 00:00:02,000\nDownloaded from YTS.BZ\n"+strings.Repeat("And then he told me everything.\n", 80)+"\n2\n00:00:05,000 --> 00:00:06,000\nHi.\n")
	if len(fr.Hits) != 1 || fr.Hits[0].Remove {
		t.Errorf("long cue must be listed and unticked: %+v", fr.Hits)
	}
}

// "Upper and lower case are ignored" also has to hold for Turkish İ/I/ı.
func TestUserRuleTurkishCase(t *testing.T) {
	for _, c := range [][2]string{{"daha fazla bilgi", "DAHA FAZLA BİLGİ"}, {"DAHA FAZLA BİLGİ", "daha fazla bilgi"}, {"altyazı ekibi", "ALTYAZI EKİBİ"}} {
		ur := parseUserRules("remove: " + c[0])
		if _, _, ok := ur.match(c[1]); !ok {
			t.Errorf("rule %q does not match %q", c[0], c[1])
		}
	}
}
