package main

import (
	"strings"
	"unicode/utf8"
)

// Old Turkish and West European files are 8-bit without saying which code page.
// Such a file is written back byte for byte, but its text is judged and shown
// as Windows-1254: that is Turkish, and Windows-1252 except for six letters.
// In other code pages (Cyrillic, Greek …) letters come out wrong, but not
// worse than raw bytes.

// cp1254 holds the characters of 0x80–0x9F. The unused codes keep their own
// number, so two different texts never look the same.
var cp1254 = [32]rune{
	'€', 0x81, '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', 0x8D, 0x8E, 0x8F,
	0x90, '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', 0x9D, 0x9E, 'Ÿ',
}

var cp1254Turkish = map[byte]rune{0xD0: 'Ğ', 0xDD: 'İ', 0xDE: 'Ş', 0xF0: 'ğ', 0xFD: 'ı', 0xFE: 'ş'}

// readable returns cue text as it is judged and shown. Only 8-bit text changes,
// and the wrong bytes of damaged UTF-8.
func readable(encoding, s string) string {
	if encoding == damagedUTF8 {
		if utf8.ValidString(s) {
			return s
		}
	} else if encoding != "8-bit" || isASCII(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + len(s)/4)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if encoding == damagedUTF8 {
			if r, n := utf8.DecodeRuneInString(s[i:]); r != utf8.RuneError || n > 1 {
				b.WriteString(s[i : i+n])
				i += n - 1
				continue
			}
		}
		switch r, turkish := cp1254Turkish[c]; {
		case c < 0x80:
			b.WriteByte(c)
		case c < 0xA0:
			b.WriteRune(cp1254[c-0x80])
		case turkish:
			b.WriteRune(r)
		default:
			b.WriteRune(rune(c))
		}
	}
	return b.String()
}
