package main

import (
	"path/filepath"
	"strings"
)

// skipList holds the folders you do not want scanned. An entry without a slash
// is a folder name and counts everywhere ("backup-cold"); one with a slash is
// one folder with everything in it ("\\Synology\usb-share\misc").
// A folder that you added to the scan list yourself is always scanned.
type skipList struct {
	names map[string]bool
	paths map[string]bool
}

func newSkipList(entries []string) *skipList {
	l := &skipList{names: map[string]bool{}, paths: map[string]bool{}}
	for _, e := range cleanSkipEntries(entries) {
		if strings.ContainsAny(e, `\/`) || strings.HasSuffix(e, ":") {
			l.paths[pathKey(e)] = true
		} else {
			l.names[strings.ToLower(e)] = true
		}
	}
	return l
}

// pathKey: the same folder gives the same key, however it is typed.
func pathKey(p string) string {
	return strings.TrimRight(strings.ToLower(strings.ReplaceAll(filepath.Clean(p), "/", `\`)), `\`)
}

func (l *skipList) has(path, name string) bool {
	if l == nil || len(l.names)+len(l.paths) == 0 {
		return false
	}
	return l.names[strings.ToLower(name)] || len(l.paths) > 0 && l.paths[pathKey(path)]
}

// cleanSkipEntries tidies what was typed: one entry per line, no quotes, no
// empty lines, nothing twice. Entries that would skip everything are dropped.
func cleanSkipEntries(entries []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range entries {
		e = strings.TrimSpace(strings.Trim(strings.TrimSpace(e), `"`))
		if len(e) > 3 { // not "C:\"
			e = strings.TrimRight(e, `\/`)
		}
		k := pathKey(e)
		if strings.Trim(e, `\/. *`) == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, e)
	}
	return out
}

// skipText is the list as shown in the edit box, ready for the next line.
func skipText(entries []string) string {
	if len(entries) == 0 {
		return ""
	}
	return strings.Join(entries, "\r\n") + "\r\n"
}

// unmatched lists the entries that no skipped folder belongs to: a typing
// error, or the same folder written another way (Z:\ instead of \\nas\share).
func unmatched(entries, skipped []string) []string {
	var out []string
	for _, e := range entries {
		one, hit := newSkipList([]string{e}), false
		for _, d := range skipped {
			if one.has(d, d[strings.LastIndexAny(d, `\/`)+1:]) {
				hit = true
				break
			}
		}
		if !hit {
			out = append(out, e)
		}
	}
	return out
}
