package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxLogSize = 8 << 20

func equalFold(a, b string) bool { return strings.EqualFold(a, b) }

// relName shows a path relative to the scan root it came from (like the old log).
func relName(roots []string, p string) string {
	best := ""
	for _, r := range roots {
		rc := strings.TrimRight(r, `\/`)
		if len(rc) > len(best) && len(p) > len(rc) && strings.EqualFold(p[:len(rc)], rc) && (p[len(rc)] == '\\' || p[len(rc)] == '/') {
			best = rc
		}
	}
	if best == "" {
		return p
	}
	return p[len(best)+1:]
}

func rootOf(roots []string, p string) string {
	rel := relName(roots, p)
	if rel == p {
		return filepath.Dir(p)
	}
	return strings.TrimRight(p[:len(p)-len(rel)], `\/`)
}

// logWriter keeps the on-screen log and srtclean.log in the same format as v0.1.
type logWriter struct {
	b    strings.Builder
	emit func(string)
}

func (l *logWriter) Printf(f string, a ...interface{}) {
	s := fmt.Sprintf(f, a...)
	l.b.WriteString(s)
	if l.emit != nil {
		l.emit(s)
	}
}

func (l *logWriter) save() string {
	p := filepath.Join(dataDir(), "srtclean.log")
	os.MkdirAll(filepath.Dir(p), 0o755)
	// a 10,000-file clean writes about 4 MB; keep the current log plus one older one
	if st, err := os.Stat(p); err == nil && st.Size() > maxLogSize {
		os.Rename(p, filepath.Join(dataDir(), "srtclean.old.log"))
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return ""
	}
	_, werr := f.WriteString(strings.ReplaceAll(l.b.String(), "\r\n", "\n") + "\n")
	if cerr := f.Close(); werr != nil || cerr != nil {
		return ""
	}
	return p
}

func header(mode string) string {
	return fmt.Sprintf("SRT Cleaner v%s  —  %s  —  %s", appVersion, time.Now().Format("2006-01-02 15:04"), mode)
}

func modeName(o CleanOptions) string {
	if !o.Overwrite {
		return "write .clean copies"
	}
	if o.Backup {
		return "OVERWRITE originals (with .bak backup)"
	}
	return "OVERWRITE originals"
}

func short(s string, n int) string {
	s = plainText(s)
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// extBreakdown: "935 .srt, 40 .ass, 24 .sub" so totals can be checked against Explorer.
func extBreakdown(reports []*FileReport) string {
	counts := map[string]int{}
	for _, fr := range reports {
		counts[strings.ToLower(filepath.Ext(fr.Path))]++
	}
	var parts []string
	for _, e := range []string{".srt", ".sub", ".ass", ".ssa", ".vtt"} {
		if counts[e] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[e], e))
		}
	}
	return strings.Join(parts, ", ")
}
