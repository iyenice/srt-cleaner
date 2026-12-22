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
	Index int      // 0-based position in the file
	Time  string   // display only, e.g. "00:00:02,000"
	Text  string   // raw text including tags
	extra []string // text blocks after blank lines inside the cue (see attachToLastCue)
}

// Doc is a parsed subtitle file that can be rebuilt with some cues dropped.
type Doc struct {
	Format   string // srt, vtt, microdvd, ass
	Encoding string // utf-8, utf-8-bom, utf-16le, utf-16be, damagedUTF8, or one of enc8 …
	src      string // decoded text, without trailing zero padding
	pad      string // trailing zero padding, written back as it was
	bom      bool   // UTF-16: the file started with a byte-order mark
	parts    []part // file in order: cues and non-cue chunks (headers, styles…)
	Cues     []Cue
}

// part is a byte range of src. Text between two parts (blank lines) is kept
// exactly as it was; Build only cuts parts out.
type part struct {
	cue        int      // -1 for non-cue chunk
	lines      []string // srt/vtt: its lines without line endings
	start, end int      // srt/vtt: without the line ending after the last line
	attached   int      // blocks joined by attachToLastCue
}

// maxAttached bounds attachToLastCue: real cues have at most a few blank
// lines inside; a long run of loose text blocks stays separate (and fast).
const maxAttached = 20

// isIndexLine: an .srt cue number, also with a stray byte-order mark before it.
func isIndexLine(l string) bool {
	if l != "" && allDigits(l) { // nearly every index line; the regex handles the rest
		return true
	}
	return indexLineRegex(l)
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// plainTiming recognises "00:01:02,345 --> 0…", the form nearly every file
// uses, and returns the start time. false: let the regexes decide.
func plainTiming(l string) (string, bool) {
	if len(l) < 18 || l[2] != ':' || l[5] != ':' || (l[8] != ',' && l[8] != '.') || l[12:17] != " --> " ||
		!allDigits(l[0:2]) || !allDigits(l[3:5]) || !allDigits(l[6:8]) || !allDigits(l[9:12]) || !allDigits(l[17:18]) {
		return "", false
	}
	return l[:12], true
}

func indexLineRegex(l string) bool { return digitsOnly.MatchString(strings.TrimPrefix(l, "\ufeff")) }

var (
	errNoCues     = errors.New("no subtitle cues recognised")
	errOldMac     = errors.New("old Mac line endings (CR only) are not supported; open and save it in a text editor first")
	errBinary     = errors.New("contains binary data (not a text subtitle)")
	microDVDLine  = regexp.MustCompile(`^\{(\d+)\}\{(\d*)\}`)
	assDialogue   = regexp.MustCompile(`(?i)^\s*dialogue\s*:`)
	digitsOnly    = regexp.MustCompile(`^\s*\d+\s*$`)
	timingArrow   = regexp.MustCompile(`\d[^\d\n]{0,4}-->[^\d\n]{0,4}\d`) // spaces of any kind around the arrow
	srtTimeLeft   = regexp.MustCompile(`^\s*([0-9:.,]+)\s*-->`)
	utf8BOM       = []byte{0xEF, 0xBB, 0xBF}
	supportedExts = map[string]bool{".srt": true, ".sub": true, ".ass": true, ".ssa": true, ".vtt": true}
)

// decode turns file bytes into a Go string, reporting the encoding.
// 8-bit files (cp1252, cp1254 …) are kept byte-for-byte; only ASCII is matched.
func decode(b []byte) (string, string, bool) {
	switch {
	case bytes.HasPrefix(b, utf8BOM):
		return string(b[3:]), "utf-8-bom", true
	case len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE:
		return decode16(b[2:], false), "utf-16le", true
	case len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF:
		return decode16(b[2:], true), "utf-16be", true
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
			return decode16(b, false), "utf-16le", false
		}
		if evenZero > 20 && oddZero < 4 {
			return decode16(b, true), "utf-16be", false
		}
	}
	if isUTF8(b) {
		return string(b), "utf-8", false
	}
	if mostlyUTF8(b) {
		return string(b), damagedUTF8, false
	}
	return string(b), guess8(b), false
}

// damagedUTF8: UTF-8 with a few bytes that are not (a cut-off copy, or a line
// pasted in from an old file). Like 8-bit text it is written back byte for byte.
const damagedUTF8 = "utf-8 (damaged)"

// mostlyUTF8: 8-bit text hardly ever holds a valid UTF-8 letter by accident, and
// then has many more letters that are not: the majority decides.
func mostlyUTF8(b []byte) bool {
	good, bad := 0, 0
	for i := 0; i < len(b); {
		if b[i] < utf8.RuneSelf {
			i++
			continue
		}
		r, n := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && n == 1 {
			bad++
		} else {
			good++
		}
		i += n
	}
	return good > bad
}

func encode16(s string, be, bom bool) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, 0, 2*len(u)+2)
	if bom {
		u = append([]uint16{0xFEFF}, u...)
	}
	for _, c := range u {
		if be {
			out = append(out, byte(c>>8), byte(c))
		} else {
			out = append(out, byte(c), byte(c>>8))
		}
	}
	return out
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
	s, enc, bom := decode(b)
	// only here, not in parseText: what is left after removing every cue may
	// be a lone CR, and that is fine
	if strings.Contains(s, "\r") && !strings.Contains(s, "\n") {
		return nil, errOldMac
	}
	return parseText(name, s, enc, bom)
}

// decodeAs reads b in an encoding that is already known (the original file's),
// so a cleaned file is checked as what it is, not re-guessed.
func decodeAs(b []byte, enc string, bom bool) (string, error) {
	switch enc {
	case "utf-8-bom":
		if !bytes.HasPrefix(b, utf8BOM) {
			return "", errors.New("byte-order mark missing")
		}
		return string(b[3:]), nil
	case "utf-16le", "utf-16be":
		mark := []byte{0xFF, 0xFE}
		if enc == "utf-16be" {
			mark = []byte{0xFE, 0xFF}
		}
		if bom {
			if !bytes.HasPrefix(b, mark) {
				return "", errors.New("byte-order mark missing")
			}
			b = b[2:]
		}
		if len(b)%2 != 0 {
			return "", errors.New("odd number of bytes for UTF-16")
		}
		return decode16(b, enc == "utf-16be"), nil
	}
	return string(b), nil
}

func parseText(name, s, enc string, bom bool) (*Doc, error) {
	// interrupted copies are often padded with zero bytes at the end
	trimmed := strings.TrimRight(s, "\x00")
	if strings.ContainsRune(trimmed, 0) {
		return nil, errBinary
	}
	d := &Doc{Encoding: enc, bom: bom, src: trimmed, pad: s[len(trimmed):]}
	s = trimmed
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
	off := 0
	for _, l := range strings.SplitAfter(s, "\n") {
		if l == "" {
			continue
		}
		start, end := off, off+len(l)
		off = end
		if ok, t, text := cueOf(strings.TrimRight(l, "\r\n")); ok {
			d.parts = append(d.parts, part{cue: len(d.Cues), start: start, end: end})
			d.Cues = append(d.Cues, Cue{Index: len(d.Cues), Time: t, Text: text})
		} else {
			d.parts = append(d.parts, part{cue: -1, start: start, end: end})
		}
	}
}

// cuesIn estimates the number of cues, to reserve memory. A cue takes more than
// 20 bytes, so a junk file full of arrows cannot ask for too much.
func cuesIn(s string) int { return min(strings.Count(s, "-->"), len(s)/20) }

// linesAt splits a block into lines without their endings, and returns where
// each line starts in src (block starts at off). Same lines as replacing
// "\r\n" with "\n" and splitting at "\n".
func linesAt(blk string, off int) (lines []string, at []int) {
	n := strings.Count(blk, "\n") + 1
	lines, at = make([]string, 0, n), make([]int, 0, n)
	ls := 0
	for {
		at = append(at, off+ls)
		nl := strings.IndexByte(blk[ls:], '\n')
		if nl < 0 {
			return append(lines, blk[ls:]), at
		}
		lines = append(lines, strings.TrimSuffix(blk[ls:ls+nl], "\r"))
		ls += nl + 1
	}
}

func (d *Doc) parseBlocks(s string) {
	body := strings.TrimLeft(s, "\r\n")
	off0 := len(s) - len(body)
	trimmed := strings.TrimRight(body, "\r\n \t")
	n := cuesIn(trimmed) // growing the lists step by step cost more than reading
	d.Cues, d.parts = make([]Cue, 0, n), make([]part, 0, n)
	for _, sp := range splitBlockSpans(trimmed) {
		bs, be := off0+sp[0], off0+sp[1]
		blk := s[bs:be]
		lines, at := linesAt(blk, bs)
		lineEnd := func(k int) int { // where the text of line k-1 ends, before its line ending
			if k >= len(at) {
				return be
			}
			e := at[k] - 1 // the \n
			if e > bs && s[e-1] == '\r' {
				e--
			}
			return e
		}
		var times []int
		for i, l := range lines {
			// a timing line has digits on both sides of the arrow; "Go -->" in dialogue is text
			if len(l) < 3 || strings.IndexByte(l, '>') < 0 {
				continue
			}
			if _, ok := plainTiming(l); ok || (strings.Contains(l, "-->") && timingArrow.MatchString(l)) {
				times = append(times, i)
			}
		}
		vttHeader := d.Format == "vtt" && strings.HasPrefix(lines[0], "WEBVTT")
		if len(times) == 0 && d.attachToLastCue(lines, be) {
			continue
		}
		if len(times) == 0 || (times[0] > 2 && !vttHeader) {
			d.parts = append(d.parts, part{cue: -1, lines: lines, start: bs, end: be})
			continue
		}
		// where each cue starts: its timing line, or the index/id line just before it
		starts := make([]int, len(times))
		prevNum := -1 // number of the previous cue in this block
		for k, t := range times {
			starts[k] = t
			lo := 0
			if k > 0 {
				lo = times[k-1] + 1
			}
			if t-1 < lo {
				prevNum = -1
				continue
			}
			prev := lines[t-1]
			num, nerr := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(prev, "\ufeff")))
			// inside glued cues a number is only the next index if it follows
			// on from the previous one; "42" said in dialogue stays dialogue
			// (with no known previous number, it stays text: a stray number may
			// remain in the file, but dialogue is never removed with a promo cue)
			if isIndexLine(prev) && (k == 0 || (nerr == nil && prevNum >= 0 && num == prevNum+1)) {
				starts[k] = t - 1
				prevNum = num
				if nerr != nil {
					prevNum = -1
				}
			} else {
				if d.Format == "vtt" && k == 0 && !strings.HasPrefix(prev, "WEBVTT") && strings.TrimSpace(prev) != "" {
					starts[k] = t - 1
				}
				prevNum = -1
			}
		}
		if len(times) == 1 && starts[0] == 0 {
			d.addCue(lines, times[0], bs, be) // the normal case: one block = one cue
			continue
		}
		// several cues without blank lines between them (or a header glued to
		// the first cue): split, so dropping one never takes its neighbours along
		if starts[0] > 0 {
			d.parts = append(d.parts, part{cue: -1, lines: lines[:starts[0]], start: bs, end: lineEnd(starts[0])})
		}
		for k := range times {
			end := len(lines)
			if k+1 < len(starts) {
				end = starts[k+1]
			}
			d.addCue(lines[starts[k]:end], times[k]-starts[k], at[starts[k]], lineEnd(end))
		}
	}
}

// attachToLastCue: a block with no timing line right after a cue is the rest of
// that cue's text, split off by a blank line inside the cue. It is checked and
// dropped together with its cue, so removing a promo cue never leaves its
// second half behind as loose text. VTT NOTE/STYLE/REGION blocks stay apart.
func (d *Doc) attachToLastCue(lines []string, end int) bool {
	if len(d.parts) == 0 {
		return false
	}
	last := &d.parts[len(d.parts)-1]
	if last.cue < 0 {
		return false
	}
	if last.attached >= maxAttached {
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
	last.end = end
	last.attached++
	more := strings.Join(lines, "\n")
	c := &d.Cues[last.cue]
	c.Text += "\n\n" + more
	c.extra = append(c.extra, more)
	return true
}

// splitBlockSpans returns the byte ranges of the blocks between blank lines,
// split where blankLineSep would (checked in the tests), in one pass.
func splitBlockSpans(s string) [][2]int {
	if s == "" {
		return [][2]int{{0, 0}}
	}
	out := make([][2]int, 0, cuesIn(s)+1)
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
		out = append(out, [2]int{start, i})
		start = end
		i = end - 1
	}
	return append(out, [2]int{start, len(s)})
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

func (d *Doc) addCue(lines []string, ti, start, end int) {
	t, ok := plainTiming(lines[ti])
	if ok {
		// done
	} else if m := srtTimeLeft.FindStringSubmatch(lines[ti]); m != nil {
		t = m[1]
	}
	d.parts = append(d.parts, part{cue: len(d.Cues), lines: lines, start: start, end: end})
	d.Cues = append(d.Cues, Cue{Index: len(d.Cues), Time: t, Text: strings.Join(lines[ti+1:], "\n")})
}

// Build writes the document back without the cues in drop, renumbering .srt
// cues. Everything else (blank lines, line endings, encoding, byte-order mark,
// zero padding) is written back exactly as it was in the file.
func (d *Doc) Build(drop map[int]bool) []byte { return d.build(drop, true) }

func (d *Doc) build(drop map[int]bool, renumber bool) []byte {
	src := d.src
	if len(d.parts) == 0 {
		return d.encode(src)
	}
	var out strings.Builder
	out.Grow(len(src))
	out.WriteString(src[:d.parts[0].start])
	n, last := 0, -1
	for i, p := range d.parts {
		if p.cue >= 0 && drop[p.cue] {
			continue
		}
		if last >= 0 {
			// between two kept parts: of the original gaps around the removed
			// parts (if any), keep the one with the most line breaks, so cues
			// are never glued together and no blank line appears from nowhere
			prev := d.parts[last]
			// after a stray CR the gap that followed it stays: another one
			// could start with LF and turn the two into one line ending
			strayCR := strings.HasSuffix(src[prev.start:prev.end], "\r")
			gap := ""
			for k := last + 1; k <= i; k++ {
				g := src[d.parts[k-1].end:d.parts[k].start]
				if gap == "" || !strayCR && strings.Count(g, "\n") > strings.Count(gap, "\n") {
					gap = g
				}
			}
			out.WriteString(gap)
		}
		text := src[p.start:p.end]
		if p.cue >= 0 && d.Format == "srt" {
			n++
			if renumber && len(p.lines) > 0 && isIndexLine(p.lines[0]) {
				k := strings.IndexByte(text, '\n')
				if k < 0 {
					k = len(text)
				}
				cr := ""
				if strings.HasSuffix(text[:k], "\r") {
					cr = "\r"
				}
				text = strconv.Itoa(n) + cr + text[k:]
			}
		}
		out.WriteString(text)
		last = i
	}
	// the file's own ending (also when every part was removed)
	out.WriteString(src[d.parts[len(d.parts)-1].end:])
	return d.encode(out.String())
}

// encode writes text back in the file's own encoding.
func (d *Doc) encode(s string) []byte {
	s += d.pad
	switch d.Encoding {
	case "utf-8-bom":
		return append(append([]byte{}, utf8BOM...), s...)
	case "utf-16le":
		return encode16(s, false, d.bom)
	case "utf-16be":
		return encode16(s, true, d.bom)
	}
	return []byte(s)
}

// reproduces reports whether the file can be written back byte-for-byte when
// nothing is removed. If not (an invalid UTF-16 sequence, an odd byte count),
// cleaning it would change more than the removed cues, so it is refused.
func (d *Doc) reproduces(orig []byte) bool { return bytes.Equal(d.build(nil, false), orig) }
