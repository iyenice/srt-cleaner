package main

import (
	"bytes"
	"errors"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Cue is one subtitle entry, independent of file format.
type Cue struct {
	Index int    // 0-based position in the file
	Time  string // display only, e.g. "00:00:02,000"
	Text  string // raw text including tags
}

// Doc is a parsed subtitle file that can be rebuilt with some cues dropped.
type Doc struct {
	Format   string // srt, vtt, microdvd, ass
	Encoding string // utf-8, utf-8-bom, utf-16le, utf-16be, 8-bit
	nl       string
	parts    []part // file in order: cues and non-cue chunks (headers, styles…)
	head     string // leading blank lines (srt/vtt)
	tail     string // trailing whitespace after the last block (srt/vtt)
	Cues     []Cue
}

type part struct {
	raw   string
	cue   int // -1 for non-cue chunk
	lines []string
}

var (
	errNoCues     = errors.New("no subtitle cues recognised")
	errBinary     = errors.New("contains binary data (not a text subtitle)")
	microDVDLine  = regexp.MustCompile(`^\{(\d+)\}\{(\d*)\}`)
	assDialogue   = regexp.MustCompile(`(?i)^\s*dialogue\s*:`)
	blankLineSep  = regexp.MustCompile(`\r?\n[ \t]*\r?\n(?:[ \t]*\r?\n)*`)
	digitsOnly    = regexp.MustCompile(`^\s*\d+\s*$`)
	srtTimeLeft   = regexp.MustCompile(`^\s*([0-9:.,]+)\s*-->`)
	utf8BOM       = []byte{0xEF, 0xBB, 0xBF}
	supportedExts = map[string]bool{".srt": true, ".sub": true, ".ass": true, ".ssa": true, ".vtt": true}
)

// decode turns file bytes into a Go string, reporting the encoding.
// 8-bit files (cp1252, cp1254 …) are kept byte-for-byte; only ASCII is matched.
func decode(b []byte) (string, string) {
	switch {
	case bytes.HasPrefix(b, utf8BOM):
		return string(b[3:]), "utf-8-bom"
	case len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE:
		return decode16(b[2:], false), "utf-16le"
	case len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF:
		return decode16(b[2:], true), "utf-16be"
	}
	// UTF-16 without BOM: lots of zero bytes in odd/even positions
	if len(b) >= 64 {
		var oddZero, evenZero int
		for i := 0; i < 64; i++ {
			if b[i] == 0 {
				if i%2 == 1 {
					oddZero++
				} else {
					evenZero++
				}
			}
		}
		if oddZero > 20 && evenZero < 4 {
			return decode16(b, false), "utf-16le"
		}
		if evenZero > 20 && oddZero < 4 {
			return decode16(b, true), "utf-16be"
		}
	}
	if isUTF8(b) {
		return string(b), "utf-8"
	}
	return string(b), "8-bit"
}

func isUTF8(b []byte) bool { return utf8.Valid(b) }

func decode16(b []byte, be bool) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		if be {
			u[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
		} else {
			u[i] = uint16(b[2*i+1])<<8 | uint16(b[2*i])
		}
	}
	return string(utf16.Decode(u))
}

// Parse reads any supported subtitle format.
func Parse(name string, b []byte) (*Doc, error) {
	s, enc := decode(b)
	// interrupted copies are often padded with zero bytes at the end
	s = strings.TrimRight(s, "\x00")
	if strings.ContainsRune(s, 0) {
		return nil, errBinary
	}
	d := &Doc{Encoding: enc, nl: "\n"}
	if strings.Contains(s, "\r\n") {
		d.nl = "\r\n"
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch {
	case ext == ".ass" || ext == ".ssa":
		d.Format = "ass"
		d.parseLines(s, func(line string) (bool, string, string) {
			if !assDialogue.MatchString(line) {
				return false, "", ""
			}
			body := line[strings.Index(line, ":")+1:]
			f := strings.SplitN(body, ",", 10)
			if len(f) < 10 {
				return true, "", body
			}
			return true, strings.TrimSpace(f[1]), f[9]
		})
	case ext == ".sub" && hasMicroDVD(s):
		d.Format = "microdvd"
		d.parseLines(s, func(line string) (bool, string, string) {
			m := microDVDLine.FindStringSubmatch(line)
			if m == nil {
				return false, "", ""
			}
			return true, "frame " + m[1], line[len(m[0]):]
		})
	case strings.Contains(s, "-->"):
		d.Format = "srt"
		if ext == ".vtt" || strings.HasPrefix(strings.TrimSpace(s), "WEBVTT") {
			d.Format = "vtt"
		}
		d.parseBlocks(s)
	default:
		return nil, errNoCues
	}
	if len(d.Cues) == 0 {
		return nil, errNoCues
	}
	return d, nil
}

func hasMicroDVD(s string) bool {
	n := 0
	for _, l := range strings.SplitN(s, "\n", 50) {
		if microDVDLine.MatchString(strings.TrimSpace(l)) {
			n++
		}
	}
	return n > 0
}

func (d *Doc) parseLines(s string, cueOf func(string) (bool, string, string)) {
	lines := strings.SplitAfter(s, "\n")
	for _, l := range lines {
		if l == "" {
			continue
		}
		if ok, t, text := cueOf(strings.TrimRight(l, "\r\n")); ok {
			d.parts = append(d.parts, part{raw: l, cue: len(d.Cues)})
			d.Cues = append(d.Cues, Cue{Index: len(d.Cues), Time: t, Text: text})
		} else {
			d.parts = append(d.parts, part{raw: l, cue: -1})
		}
	}
}

func (d *Doc) parseBlocks(s string) {
	body := strings.TrimLeft(s, "\r\n")
	d.head = s[:len(s)-len(body)]
	trimmed := strings.TrimRight(body, "\r\n \t")
	d.tail = body[len(trimmed):]
	for _, blk := range splitBlocks(trimmed) {
		lines := strings.Split(strings.ReplaceAll(blk, "\r\n", "\n"), "\n")
		var times []int
		for i, l := range lines {
			if strings.Contains(l, "-->") {
				times = append(times, i)
			}
		}
		vttHeader := d.Format == "vtt" && strings.HasPrefix(lines[0], "WEBVTT")
		if len(times) == 0 && d.attachToLastCue(blk, lines) {
			continue
		}
		if len(times) == 0 || (times[0] > 2 && !vttHeader) {
			d.parts = append(d.parts, part{raw: blk, cue: -1, lines: lines})
			continue
		}
		// where each cue starts: its timing line, or the index/id line just before it
		starts := make([]int, len(times))
		for k, t := range times {
			starts[k] = t
			lo := 0
			if k > 0 {
				lo = times[k-1] + 1
			}
			if t-1 < lo {
				continue
			}
			prev := lines[t-1]
			if digitsOnly.MatchString(prev) ||
				(d.Format == "vtt" && k == 0 && !strings.HasPrefix(prev, "WEBVTT") && strings.TrimSpace(prev) != "") {
				starts[k] = t - 1
			}
		}
		if len(times) == 1 && starts[0] == 0 {
			d.addCue(blk, lines, times[0]) // the normal case: one block = one cue
			continue
		}
		// several cues without blank lines between them (or a header glued to
		// the first cue): split, so dropping one never takes its neighbours along
		if starts[0] > 0 {
			pre := lines[:starts[0]]
			d.parts = append(d.parts, part{raw: strings.Join(pre, "\n"), cue: -1, lines: pre})
		}
		for k := range times {
			end := len(lines)
			if k+1 < len(starts) {
				end = starts[k+1]
			}
			cl := lines[starts[k]:end]
			d.addCue(strings.Join(cl, "\n"), cl, times[k]-starts[k])
		}
	}
}

// attachToLastCue: a block with no timing line right after a cue is the rest of
// that cue's text, split off by a blank line inside the cue. It is checked and
// dropped together with its cue, so removing a promo cue never leaves its
// second half behind as loose text. VTT NOTE/STYLE/REGION blocks stay apart.
func (d *Doc) attachToLastCue(raw string, lines []string) bool {
	if len(d.parts) == 0 {
		return false
	}
	last := &d.parts[len(d.parts)-1]
	if last.cue < 0 {
		return false
	}
	if d.Format == "vtt" {
		first := strings.TrimSpace(lines[0])
		for _, kw := range []string{"NOTE", "STYLE", "REGION", "WEBVTT"} {
			if strings.HasPrefix(first, kw) {
				return false
			}
		}
	}
	last.lines = append(append(append([]string{}, last.lines...), ""), lines...)
	last.raw += "\n\n" + raw
	d.Cues[last.cue].Text += "\n\n" + strings.Join(lines, "\n")
	return true
}

// splitBlocks splits at blank lines. It does the same as
// blankLineSep.Split(s, -1) (checked in the tests), in one pass.
func splitBlocks(s string) []string {
	if s == "" {
		return []string{""}
	}
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		j := i
		if s[j] == '\r' && j+1 < len(s) && s[j+1] == '\n' {
			j++
		}
		if s[j] != '\n' {
			continue
		}
		end := blankLineAt(s, j+1)
		if end < 0 {
			continue
		}
		for e := blankLineAt(s, end); e >= 0; e = blankLineAt(s, end) {
			end = e
		}
		out = append(out, s[start:i])
		start = end
		i = end - 1
	}
	return append(out, s[start:])
}

// blankLineAt matches [ \t]*\r?\n at k and returns the index after it, or -1.
func blankLineAt(s string, k int) int {
	for k < len(s) && (s[k] == ' ' || s[k] == '\t') {
		k++
	}
	if k < len(s) && s[k] == '\r' {
		k++
	}
	if k < len(s) && s[k] == '\n' {
		return k + 1
	}
	return -1
}

func (d *Doc) addCue(raw string, lines []string, ti int) {
	t := ""
	if m := srtTimeLeft.FindStringSubmatch(lines[ti]); m != nil {
		t = m[1]
	}
	d.parts = append(d.parts, part{raw: raw, cue: len(d.Cues), lines: lines})
	d.Cues = append(d.Cues, Cue{Index: len(d.Cues), Time: t, Text: strings.Join(lines[ti+1:], "\n")})
}

// Build writes the document back without the cues in drop.
// UTF-16 files come back as UTF-8 with BOM; 8-bit files keep their bytes.
func (d *Doc) Build(drop map[int]bool) []byte {
	var out strings.Builder
	switch d.Format {
	case "srt", "vtt":
		n := 0
		first := true
		out.WriteString(d.head)
		for _, p := range d.parts {
			if p.cue >= 0 && drop[p.cue] {
				continue
			}
			if !first {
				out.WriteString(d.nl + d.nl)
			}
			first = false
			lines := p.lines
			if p.cue >= 0 && d.Format == "srt" {
				n++
				if len(lines) > 0 && digitsOnly.MatchString(lines[0]) {
					lines = append([]string{strconv.Itoa(n)}, lines[1:]...)
				}
			}
			out.WriteString(strings.Join(lines, d.nl))
		}
		if d.tail == "" {
			out.WriteString(d.nl)
		} else {
			out.WriteString(d.tail)
		}
	default:
		for _, p := range d.parts {
			if p.cue >= 0 && drop[p.cue] {
				continue
			}
			out.WriteString(p.raw)
		}
	}
	b := []byte(out.String())
	if d.Encoding == "utf-8-bom" || strings.HasPrefix(d.Encoding, "utf-16") {
		b = append(append([]byte{}, utf8BOM...), b...)
	}
	return b
}
