package main

import (
	"math"
	"strings"
	"unicode/utf8"
)

// Old files are 8-bit without saying which code page. Such a file is written
// back byte for byte, but its text is judged and shown as Windows-1254 (that
// is Turkish, and Windows-1252 except for six letters), or as Windows-1251 or
// 1253 when it is clearly written in Cyrillic or Greek letters. In other code
// pages letters come out wrong, but not worse than raw bytes.

// The encodings of 8-bit files. All of them are written back as they were.
const (
	enc8        = "8-bit"
	encCyrillic = "8-bit (Cyrillic)"
	encGreek    = "8-bit (Greek)"
)

// The tables hold the characters of 0x80–0xFF. Unused codes keep their own
// number, so two different texts never look the same.
var cp1254 = [128]rune{
	'€', 0x81, '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', 0x8D, 0x8E, 0x8F,
	0x90, '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', 0x9D, 0x9E, 'Ÿ',
	0xA0, '¡', '¢', '£', '¤', '¥', '¦', '§', '¨', '©', 'ª', '«', '¬', 0xAD, '®', '¯',
	'°', '±', '²', '³', '´', 'µ', '¶', '·', '¸', '¹', 'º', '»', '¼', '½', '¾', '¿',
	'À', 'Á', 'Â', 'Ã', 'Ä', 'Å', 'Æ', 'Ç', 'È', 'É', 'Ê', 'Ë', 'Ì', 'Í', 'Î', 'Ï',
	'Ğ', 'Ñ', 'Ò', 'Ó', 'Ô', 'Õ', 'Ö', '×', 'Ø', 'Ù', 'Ú', 'Û', 'Ü', 'İ', 'Ş', 'ß',
	'à', 'á', 'â', 'ã', 'ä', 'å', 'æ', 'ç', 'è', 'é', 'ê', 'ë', 'ì', 'í', 'î', 'ï',
	'ğ', 'ñ', 'ò', 'ó', 'ô', 'õ', 'ö', '÷', 'ø', 'ù', 'ú', 'û', 'ü', 'ı', 'ş', 'ÿ',
}

var cp1251 = [128]rune{
	'Ђ', 'Ѓ', '‚', 'ѓ', '„', '…', '†', '‡', '€', '‰', 'Љ', '‹', 'Њ', 'Ќ', 'Ћ', 'Џ',
	'ђ', '‘', '’', '“', '”', '•', '–', '—', 0x98, '™', 'љ', '›', 'њ', 'ќ', 'ћ', 'џ',
	0xA0, 'Ў', 'ў', 'Ј', '¤', 'Ґ', '¦', '§', 'Ё', '©', 'Є', '«', '¬', 0xAD, '®', 'Ї',
	'°', '±', 'І', 'і', 'ґ', 'µ', '¶', '·', 'ё', '№', 'є', '»', 'ј', 'Ѕ', 'ѕ', 'ї',
	'А', 'Б', 'В', 'Г', 'Д', 'Е', 'Ж', 'З', 'И', 'Й', 'К', 'Л', 'М', 'Н', 'О', 'П',
	'Р', 'С', 'Т', 'У', 'Ф', 'Х', 'Ц', 'Ч', 'Ш', 'Щ', 'Ъ', 'Ы', 'Ь', 'Э', 'Ю', 'Я',
	'а', 'б', 'в', 'г', 'д', 'е', 'ж', 'з', 'и', 'й', 'к', 'л', 'м', 'н', 'о', 'п',
	'р', 'с', 'т', 'у', 'ф', 'х', 'ц', 'ч', 'ш', 'щ', 'ъ', 'ы', 'ь', 'э', 'ю', 'я',
}

var cp1253 = [128]rune{
	'€', 0x81, '‚', 'ƒ', '„', '…', '†', '‡', 0x88, '‰', 0x8A, '‹', 0x8C, 0x8D, 0x8E, 0x8F,
	0x90, '‘', '’', '“', '”', '•', '–', '—', 0x98, '™', 0x9A, '›', 0x9C, 0x9D, 0x9E, 0x9F,
	0xA0, '΅', 'Ά', '£', '¤', '¥', '¦', '§', '¨', '©', 0xAA, '«', '¬', 0xAD, '®', '―',
	'°', '±', '²', '³', '΄', 'µ', '¶', '·', 'Έ', 'Ή', 'Ί', '»', 'Ό', '½', 'Ύ', 'Ώ',
	'ΐ', 'Α', 'Β', 'Γ', 'Δ', 'Ε', 'Ζ', 'Η', 'Θ', 'Ι', 'Κ', 'Λ', 'Μ', 'Ν', 'Ξ', 'Ο',
	'Π', 'Ρ', 0xD2, 'Σ', 'Τ', 'Υ', 'Φ', 'Χ', 'Ψ', 'Ω', 'Ϊ', 'Ϋ', 'ά', 'έ', 'ή', 'ί',
	'ΰ', 'α', 'β', 'γ', 'δ', 'ε', 'ζ', 'η', 'θ', 'ι', 'κ', 'λ', 'μ', 'ν', 'ξ', 'ο',
	'π', 'ρ', 'ς', 'σ', 'τ', 'υ', 'φ', 'χ', 'ψ', 'ω', 'ϊ', 'ϋ', 'ό', 'ύ', 'ώ', 0xFF,
}

func tableOf(encoding string) *[128]rune {
	switch encoding {
	case encCyrillic:
		return &cp1251
	case encGreek:
		return &cp1253
	}
	return &cp1254
}

// Rough letter frequencies in per mille, lower case, accents as written.
var (
	cyrillicFreq = map[rune]float64{'о': 109, 'е': 85, 'а': 80, 'и': 74, 'н': 67, 'т': 63, 'с': 55, 'р': 47, 'в': 45, 'л': 44, 'к': 35, 'м': 32,
		'д': 30, 'п': 28, 'у': 26, 'я': 20, 'ы': 19, 'ь': 17, 'г': 17, 'з': 16, 'б': 16, 'ч': 14, 'й': 12, 'х': 10, 'ж': 9, 'ш': 7, 'ю': 6, 'ц': 5,
		'щ': 4, 'э': 3, 'ф': 3, 'ъ': 3, 'ё': 1, 'і': 5, 'ї': 1, 'є': 1, 'ј': 4, 'љ': 1, 'њ': 1, 'ћ': 1, 'ђ': 1, 'џ': 1}
	greekFreq = map[rune]float64{'α': 95, 'ο': 85, 'τ': 80, 'ε': 70, 'ι': 65, 'ν': 65, 'σ': 45, 'ς': 40, 'κ': 42, 'ρ': 42, 'η': 38, 'π': 38, 'μ': 34,
		'υ': 32, 'λ': 30, 'ί': 28, 'ά': 22, 'ό': 22, 'έ': 20, 'δ': 18, 'γ': 18, 'θ': 14, 'ω': 13, 'ή': 13, 'ύ': 10, 'χ': 12, 'ώ': 8, 'φ': 9, 'β': 7,
		'ξ': 5, 'ζ': 4, 'ψ': 2, 'ϊ': 1, 'ΐ': 1, 'ϋ': 1, 'ΰ': 1}
)

// guess8 tells Cyrillic and Greek files from the rest. In a Latin alphabet the
// letters above 0x7F stand alone between ASCII letters ("déjà"); in these two
// whole words are made of them. Then the letter frequencies decide.
func guess8(b []byte) string {
	const enough = 40 // letters: a few words in a foreign alphabet decide nothing
	together, alone := 0, 0
	for i := 1; i < len(b); i++ {
		p, c := b[i-1], b[i]
		switch {
		case p >= 0xC0 && c >= 0xC0:
			together++
		case p >= 0xC0 && isLetter(c), c >= 0xC0 && isLetter(p):
			alone++
		}
	}
	if together < enough || together < 4*alone {
		return enc8
	}
	var count [256]int
	n := 0
	for _, c := range b {
		if c >= 0xA0 {
			count[c]++
			n++
		}
	}
	// average log-likelihood of a letter
	fit := func(t *[128]rune, freq map[rune]float64) float64 {
		sum := 0.0
		for c := 0xA0; c < 256; c++ {
			if count[c] > 0 {
				f := freq[[]rune(strings.ToLower(string(t[c-0x80])))[0]]
				sum += float64(count[c]) * math.Log(max(f, 0.05)/1000)
			}
		}
		return sum / float64(n)
	}
	accents := count[0xDC] + count[0xDD] + count[0xDE] + count[0xDF] + count[0xFC] + count[0xFD] + count[0xFE] // ά έ ή ί ό ύ ώ
	cyr, gre := fit(&cp1251, cyrillicFreq), fit(&cp1253, greekFreq)
	// real text gives about -3; another alphabet (Hebrew, Chinese …) far less
	const poor = -4.5
	switch {
	case cyr > gre && cyr > poor:
		return encCyrillic
	case gre > cyr && gre > poor && accents*33 > n: // Hebrew falls on Greek letters too, but never on accents
		return encGreek
	}
	return enc8
}

func isLetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// needsReading: the text of such a file is not shown as it is stored.
func needsReading(encoding string) bool {
	return encoding == enc8 || encoding == encCyrillic || encoding == encGreek || encoding == damagedUTF8
}

// readable returns cue text as it is judged and shown. Only 8-bit text changes,
// and the wrong bytes of damaged UTF-8.
func readable(encoding, s string) string {
	if !needsReading(encoding) || isASCII(s) || encoding == damagedUTF8 && utf8.ValidString(s) {
		return s
	}
	t := tableOf(encoding)
	var b strings.Builder
	b.Grow(len(s) * 2)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if encoding == damagedUTF8 {
			if r, n := utf8.DecodeRuneInString(s[i:]); r != utf8.RuneError || n > 1 {
				b.WriteString(s[i : i+n])
				i += n - 1
				continue
			}
		}
		if c < 0x80 {
			b.WriteByte(c)
		} else {
			b.WriteRune(t[c-0x80])
		}
	}
	return b.String()
}
