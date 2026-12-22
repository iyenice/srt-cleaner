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
	"legenda", "traducerea", "traducere", "subtitrarea", "subtitrare", "sincronizare",
	// German, Dutch, Nordic
	"übersetzung", "übersetzt von", "untertitel", "untertitelung", "vertaling", "ondertiteling", "ondertitels",
	"oversættelse", "undertekster", "oversettelse", "översättning", "undertexter", "undertextning", "käännös", "suomennos", "tekstitys",
	"tekster", "svensk text", "dansk tekst", "danske tekster", "norsk tekst", "norske tekster",
	// Slavic
	"tłumaczenie", "napisy", "korekta", "synchronizacja", "dopasowanie",
	"překlad", "titulky", "časování", "preklad", "prevod", "prijevod", "obrada", "titlovi",
	"перевод", "субтитры", "редактор субтитров", "переклад", "субтитри", "превод", "prijevod titlova", "prevod titlova",
	// other
	"fordította", "fordítás", "felirat", "μετάφραση", "υπότιτλοι", "απόδοση διαλόγων", "υποτιτλισμός",
	"çeviren", "çevirmen", "çeviri", "altyazı", "alt yazı", "altyazı çevirmeni", "alt yazı çevirmeni", "altyazı çeviri", "senkron", "ترجمة", "الترجمة", "תרגום", "字幕", "字幕组", "자막", "phụ đề", "terjemahan", "penerjemah",
}

// secondLabels only count next to one of the labels ("Çeviri ve Düzenleme: X").
var secondLabels = []string{
	"düzenleme", "düzeltme", "zamanlama", "uyarlama", "adaptation", "adaptación", "adattamento", "adaptação", "adaptare", "adaptarea",
	"bearbeitung", "anpassung", "timing", "sync", "synchro", "redakcja", "úprava", "обработка", "тайминг", "corrections", "correzioni", "correcciones", "correções",
}

// everydayAnswers: what follows a label in a menu or a scene ("Çeviri: Hayır",
// "Untertitel: Deutsch"). Yes, no, nothing, ready, and names of languages.
const answerTail = `[\s\pP]*$`

var everydayAnswers = `(` + strings.Join([]string{
	"evet", "hayir", "yok", "var", "tamam", "a[çc]ik", "kapali", "hazir", "hi[çc]", "[şs]imdi", "yarin", "bug[üu]n",
	"oui", "non", "rien", "aucune?", "maintenant", "demain", "impossible", "termin[ée]e?", "pr[êe]te?s?",
	"s[iì]", "s[ií]", "no", "niente", "nulla", "nessun[oa]", "domani", "adesso", "ora", "complet(at)?[oa]", "pronto", "pronta", "fatto", "fatta",
	"nada", "ninguna?", "ma[ñn]ana", "ahora", "listo", "lista", "hoy", "n[ãa]o", "sim", "nenhuma?", "agora", "amanh[ãa]", "hoje",
	"ja", "nein", "nichts", "keine?", "morgen", "jetzt", "heute", "fertig", "nee", "niets", "geen", "nu", "nej", "ingen", "inget", "intet", "nei", "klar",
	"tak", "nie", "nic", "brak", "jutro", "teraz", "dzisiaj", "ano", "ne", "da", "nista", "ni[šs]ta", "sutra", "z[íi]tra", "zajtra",
	"да", "нет", "ничего", "сейчас", "завтра", "сегодня", "готово", "готов", "ні", "так", "не", "няма",
	"uno", "dos", "tres", "eins", "zwei", "drei", "deux", "trois", "due", "tre", "iki",
	"t[üu]rk[çc]e", "ingilizce", "almanca", "fransizca", "ispanyolca", "italyanca", "rus[çc]a", "arap[çc]a",
	"fran[çc]ais", "anglais", "allemand", "espagnol", "italien", "russe", "arabe", "turc",
	"italiano", "inglese", "francese", "tedesco", "spagnolo", "espa[ñn]ol", "ingl[ée]s", "franc[ée]s", "alem[áa]n", "alem[ãa]o", "portugu[êe]s", "espanhol", "franc[êe]s", "ingl[êe]s", "rom[âa]n[ăa]", "englez[ăa]",
	"deutsch", "englisch", "franz[öo]sisch", "spanisch", "italienisch", "t[üu]rkisch", "russisch", "nederlands", "engels", "duits", "frans",
	"svenska", "engelska", "dansk", "engelsk", "norsk", "suomi", "englanti",
	"polski[eai]?", "angielski[eai]?", "niemiecki[eai]?", "[čc]esk[yýáaé]", "[čc]e[šs]tina", "anglick[yýáaé]", "sloven[čc]ina", "hrvatski", "srpski", "engleski",
	"русский", "русские", "английский", "английские", "українська", "английски", "български", "magyar", "angol", "ελληνικ[άα]", "αγγλικ[άα]",
}, "|") + `)`

var labelAnswers = regexp.MustCompile(`(?i)[:：]\s*` + everydayAnswers + answerTail)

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
	"çeviri ve senkron", "çeviren", "altyazı çevirmeni", "alt yazı çevirmeni",
	"napisy pobrane z", "legendas baixadas de", "sous-titres téléchargés sur", "субтитры подготовлены командой", "phụ đề bởi", "dịch bởi", "diterjemahkan oleh", "alih bahasa oleh",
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
// exclamation or question mark may not. Dots of a trailing "…" and the full
// stop of a date ("01/2004.") are fine.
const foreignTail = `(\.{2,}|…|\d\.)?[\s)\]"'»”*~♪♫=_#-]*$`

func foreignCreditRules() []rule {
	labels := creditAlt(creditLabels)
	label := labels + `(\s*(&|/|,|\+|and|et|e|y|i|und|en|och|og|ve|и)\s*` + creditAlt(append(append([]string{}, creditLabels...), secondLabels...)) + `)?\s*[:：]\s*` + properName
	return []rule{
		// one label or several in a row ("Traduction : A  Synchro : B")
		r(`^[\s\pP\pS]*`+label+`(\s`+label+`){0,3}`+foreignTail, foreignCreditReason, creditLits(creditLabels)...).vetoes(labelAnswers),
		r(`^[\s\pP\pS]*`+creditAlt(creditByPhrases)+`\s*[:：]?\s+`+properName+foreignTail, foreignCreditReason, creditLits(creditByPhrases)...).
			vetoes(regexp.MustCompile(`(?i)^[\s\pP\pS]*` + creditAlt(creditByPhrases) + `\s*[:：]?\s+` + everydayAnswers + answerTail)),
	}
}

// foreignSuspectRules list the same phrases with something that may not be a
// name: small letters, or a script without capitals (Arabic, Hebrew, Chinese …),
// where a name and an ordinary sentence look alike. Only shown.
func foreignSuspectRules() []rule {
	return []rule{
		r(`^[\s\pP\pS]*`+creditAlt(creditByPhrases)+`\s*[:：]?\s+[^\s.!?:：]{2,40}`+foreignTail, "possible credit", creditLits(creditByPhrases)...),
		r(`^[\s\pP\pS]*`+creditAlt(creditLabels)+`(\s+[^\s:：]+){0,3}\s*[:：]\s*[^.!?:：]{1,40}`+foreignTail, "possible credit", creditLits(creditLabels)...),
	}
}
