package main

import (
	"regexp"
	"strings"
)

// Subtitle credits in other languages: "Traduction : X", "Vertaald door X",
// "Перевод: X". They are written from general knowledge of the languages, not
// from the holdout corpus. All of them are positional (start or end of a file
// only) and must hold nothing but the credit: a name of at most 40 characters
// without a sentence ending, so an ordinary line that starts with the same
// word stays.

// creditLabels are followed by a colon and a name.
var creditLabels = []string{
	// French, Italian, Spanish, Portuguese, Romanian
	"traduction", "traduit par", "sous-titres", "sous-titrage", "relecture", "synchro", "synchronisation",
	"traduzione", "sottotitoli", "sincronizzazione", "revisione",
	"traducción", "traduccion", "subtítulos", "subtitulos", "sincronización", "corrección",
	"tradução", "legendas", "legendagem", "sincronia", "revisão",
	"traducerea", "traducere", "subtitrarea", "subtitrare", "sincronizare",
	// German, Dutch, Nordic
	"übersetzung", "übersetzt von", "untertitel", "untertitelung", "vertaling", "ondertiteling", "ondertitels",
	"oversættelse", "undertekster", "oversettelse", "översättning", "undertexter", "undertextning", "käännös", "suomennos", "tekstitys",
	// Slavic
	"tłumaczenie", "napisy", "korekta", "synchronizacja", "dopasowanie",
	"překlad", "titulky", "časování", "preklad", "prevod", "prijevod", "obrada", "titlovi",
	"перевод", "субтитры", "редактор субтитров", "переклад", "субтитри", "превод",
	// other
	"fordította", "fordítás", "felirat", "μετάφραση", "υπότιτλοι", "απόδοση διαλόγων",
	"çeviren", "çeviri", "altyazı", "senkron", "ترجمة", "الترجمة", "תרגום", "字幕", "字幕组", "자막", "phụ đề", "terjemahan", "penerjemah",
}

// creditByPhrases already hold their "by": a name follows without a colon.
var creditByPhrases = []string{
	"traduction par", "traduit par", "sous-titres par", "sous-titrage par", "sous-titré par",
	"tradotto da", "sottotitoli di", "sottotitoli a cura di", "traduzione a cura di",
	"traducido por", "traducción por", "traduccion por", "subtitulado por", "subtítulos por", "subtitulos por", "subtítulos de",
	"traduzido por", "tradução por", "traduçao por", "legendas por", "legendado por", "legendas de",
	"tradus de", "subtitrat de", "traducerea și adaptarea",
	"übersetzt von", "untertitel von", "untertitelt von", "vertaald door", "vertaling door", "ondertiteld door", "ondertiteling door",
	"oversat af", "tekstet af", "undertekster af", "oversatt av", "tekstet av", "undertekster av", "översatt av", "undertexter av", "undertextad av",
	"suomentanut", "tłumaczenie i napisy", "napisy stworzone przez", "tłumaczył", "tłumaczyła", "přeložil", "přeložila", "preložil", "preložila",
	"preveo", "prevela", "titlove preveo", "titlove prevela", "субтитры сделал", "субтитры создал", "субтитры подготовил", "субтитры от", "превод от",
	"çeviri ve senkron", "phụ đề bởi", "dịch bởi", "diterjemahkan oleh", "alih bahasa oleh",
}

const foreignCreditReason = "translator credit"

// creditAlt joins phrases for a pattern, folded like the cue text is.
func creditAlt(phrases []string) string {
	var q []string
	for _, p := range phrases {
		q = append(q, strings.ReplaceAll(regexp.QuoteMeta(turkishI.Replace(p)), " ", `\s+`))
	}
	return "(" + strings.Join(q, "|") + ")"
}

// creditLits: the start of every phrase, for the prefilter.
func creditLits(phrases []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range phrases {
		first, _, _ := strings.Cut(lowerFold(turkishI.Replace(p)), " ")
		if !seen[first] {
			seen[first] = true
			out = append(out, first)
		}
	}
	return out
}

// foreignTail: brackets, dashes and quotes may follow the name, a full stop,
// exclamation or question mark may not.
const foreignTail = `[\s)\]"'»”*~♪♫-]*$`

func foreignCreditRules() []rule {
	// a name starts with a capital letter, a digit or @ (or is in a script
	// without capitals), or is a single word such as a nickname
	const properName = `(?-i:\p{Ll}*[\p{Lu}\p{Lo}\d@])[^.!?:：]{0,39}`
	const name = `(` + properName + `|[^\s.!?:：]{2,40})`
	labels := creditAlt(creditLabels)
	label := labels + `(\s*(&|/|,|\+|and|et|e|y|i|und|en|och|og|ve|и)\s*` + labels + `)?\s*[:：]\s*` + name
	return []rule{
		// one label or several in a row ("Traduction : A  Synchro : B")
		r(`^[\s\pP\pS]*`+label+`(\s`+label+`){0,3}`+foreignTail, foreignCreditReason, ":", "："),
		r(`^[\s\pP\pS]*`+creditAlt(creditByPhrases)+`\s*[:：]?\s+`+properName+foreignTail, foreignCreditReason, creditLits(creditByPhrases)...),
	}
}

// foreignSuspectRule lists the same phrases with a name in small letters
// ("traducido por argenteam"): that can also be dialogue, so it is only shown.
func foreignSuspectRule() rule {
	return r(`^[\s\pP\pS]*`+creditAlt(creditByPhrases)+`\s*[:：]?\s+[^\s.!?:：]{2,40}`+foreignTail, "possible credit", creditLits(creditByPhrases)...)
}
