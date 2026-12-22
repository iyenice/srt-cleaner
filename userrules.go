package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
)

// Your own rules live in rules.txt next to the exe, one per line:
//
//	remove: wannatalkaboutit.com
//	keep: www.rickandmorty.com
//
// A cue whose text contains the phrase (upper/lower case ignored) is always
// removed ("remove") or never flagged ("keep"). "keep" wins over "remove",
// and both win over the built-in rules.

const (
	rulesFileName    = "rules.txt"
	minPhraseLen     = 4
	userRulePrefix   = "your rule: "
	rulesFileHeader  = "# SRT Cleaner: your own rules. One per line, upper/lower case is ignored.\n#   remove: text   a cue containing this text is always removed\n#   keep: text     a cue containing this text is never flagged\n# Lines starting with # are ignored. Delete a line to drop the rule.\n\n"
	ruleKindRemove   = "remove"
	ruleKindKeep     = "keep"
	maxPhraseDisplay = 40
)

// UserRules is an immutable set of phrases; replace it as a whole.
type UserRules struct {
	Remove []string // normalised phrases
	Keep   []string
	// Ignored: lines of rules.txt that are no usable rule, with the reason
	Ignored []string
}

// customRules is what Classify consults. nil means no custom rules.
var customRules atomic.Pointer[UserRules]

// normPhrase puts cue text and rule phrases in the same shape for matching.
func normPhrase(s string) string { return strings.ToLower(plainText(s)) }

// foldCase makes upper and lower case equal, also for the Turkish pairs İ/i
// and I/ı ("ALTYAZI" matches "altyazı").
func foldCase(s string) string {
	if isASCII(s) {
		return strings.ToLower(s)
	}
	return strings.ToLower(turkishI.Replace(s))
}

func rulesPath() string { return filepath.Join(dataDir(), rulesFileName) }

func parseUserRules(s string) *UserRules {
	ur := &UserRules{}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimPrefix(s, "\xef\xbb\xbf"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		kind, phrase, ok := strings.Cut(line, ":")
		if !ok {
			ur.Ignored = append(ur.Ignored, line+"  (no \"keep:\" or \"remove:\")")
			continue
		}
		kind = strings.ToLower(strings.TrimSpace(kind))
		phrase = foldCase(normPhrase(phrase))
		if kind != ruleKindRemove && kind != ruleKindKeep {
			ur.Ignored = append(ur.Ignored, line+"  (no \"keep:\" or \"remove:\")")
			continue
		}
		if len([]rune(phrase)) < minPhraseLen {
			ur.Ignored = append(ur.Ignored, fmt.Sprintf("%s  (shorter than %d characters)", line, minPhraseLen))
			continue
		}
		if seen[kind+"\x00"+phrase] {
			continue
		}
		seen[kind+"\x00"+phrase] = true
		switch kind {
		case ruleKindRemove:
			ur.Remove = append(ur.Remove, phrase)
		case ruleKindKeep:
			ur.Keep = append(ur.Keep, phrase)
		}
	}
	return ur
}

// readUserRules reads rules.txt; a missing file is simply no rules. A file
// that is there but cannot be read is an error: scanning without your "keep"
// rules would tick lines you protect.
func readUserRules() (*UserRules, error) {
	s, err := readRulesText()
	if err != nil {
		return nil, err
	}
	return parseUserRules(s), nil
}

// readRulesText returns rules.txt as text. Notepad may have saved it as UTF-16 or ANSI.
func readRulesText() (string, error) {
	b, err := os.ReadFile(rulesPath())
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	s, enc, _ := decode(b)
	return readable(enc, s), nil // Notepad's "ANSI" holds Turkish letters as single bytes
}

// match reports what the custom rules say about already-plain cue text.
func (ur *UserRules) match(plain string) (Verdict, string, bool) {
	if ur == nil || (len(ur.Remove) == 0 && len(ur.Keep) == 0) {
		return Keep, "", false
	}
	low := foldCase(plain)
	for _, p := range ur.Keep {
		if strings.Contains(low, p) {
			return Keep, "", true
		}
	}
	for _, p := range ur.Remove {
		if strings.Contains(low, p) {
			return Promo, userRulePrefix + shortPhrase(p), true
		}
	}
	return Keep, "", false
}

func shortPhrase(p string) string {
	if r := []rune(p); len(r) > maxPhraseDisplay {
		return string(r[:maxPhraseDisplay-1]) + "…"
	}
	return p
}

// addUserRule appends one rule to rules.txt and returns the reloaded set.
func addUserRule(kind, phrase string) (*UserRules, error) {
	phrase = normPhrase(phrase)
	if len([]rune(phrase)) < minPhraseLen {
		return nil, fmt.Errorf("the text is too short: use at least %d characters, so the rule cannot match ordinary dialogue", minPhraseLen)
	}
	out, err := readRulesText()
	if err != nil {
		return nil, err
	}
	if kind == ruleKindRemove {
		folded := foldCase(phrase)
		for _, k := range parseUserRules(out).Keep {
			if strings.Contains(folded, k) {
				return nil, fmt.Errorf("your rule \"keep: %s\" protects this text and wins over \"remove\". Delete that line first (Open my rules)", k)
			}
		}
	}
	if out == "" {
		out = rulesFileHeader
	} else if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	out += kind + ": " + phrase + "\n"
	if err := writeAtomic(rulesPath(), []byte(out)); err != nil {
		return nil, err
	}
	return parseUserRules(out), nil
}

var domainRe = regexp.MustCompile(`(?i)(?:https?://)?(?:www\.)?((?:[a-z0-9-]+\.)+[a-z]{2,})`)

// suggestPhrase proposes the text for a new rule from a preview row: the
// site name when the row was flagged for a link (so the rule also catches
// the same card in other languages), otherwise the whole line.
func suggestPhrase(h *Hit) string {
	plain := plainText(h.Cue.Text)
	if strings.Contains(h.Reason, "link") || strings.Contains(h.Reason, "domain") {
		if m := domainRe.FindStringSubmatch(plain); m != nil {
			return strings.ToLower(m[1])
		}
	}
	return normPhrase(plain)
}

// applyUserRules re-judges the rows of a finished scan after a rule was
// added, without reading the files again. Rows that are already cleaned are
// left alone. It returns the rows to show and how many changed.
func applyUserRules(ur *UserRules, reports []*FileReport) (hits []*Hit, changed int) {
	for _, fr := range reports {
		kept := fr.Hits[:0]
		for _, h := range fr.Hits {
			if h.State == "" {
				if v, why, ok := ur.match(plainText(h.Cue.Text)); ok {
					if v == Keep {
						changed++
						continue // no longer flagged
					}
					v, why = safeVerdict(v, why, h.Cue, fr.Cues)
					if h.rule != why { // else: judged by this rule before, your tick or untick stands
						changed++
						h.Verdict, h.Reason, h.rule, h.Remove = v, why, why, v == Promo
					}
				}
			}
			kept = append(kept, h)
		}
		fr.Hits = kept
		guardRunawayRules(fr)
		hits = append(hits, kept...)
	}
	return hits, changed
}
