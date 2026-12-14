package main

import (
	"regexp"
	"strings"
)

// Verdict says what the cleaner thinks of one cue.
type Verdict int

const (
	Keep    Verdict = iota // normal dialogue
	Promo                  // advert / site promo / credit: removed by default
	Suspect                // looks odd, shown in preview but NOT removed unless you tick it
)

const moreInfoReason = "\"more information\" link"

type rule struct {
	re     *regexp.Regexp
	reason string
}

func r(pattern, reason string) rule {
	return rule{regexp.MustCompile(`(?i)` + pattern), reason}
}

// promoRules: a cue matching any of these is an injected advert or a credit line.
// Phrases are anchored on purpose so normal dialogue ("translate for me",
// "ripped apart", "promote his jump") is never touched.
var promoRules = []rule{
	// release-group / site injections
	r(`\bdownloaded\s+from\b`, "\"downloaded from\" promo"),
	r(`\bofficial\b.{0,30}\bsite\b`, "\"official … site\" promo"),
	r(`\byts\s*\.\s*(bz|gg|mx|lt|am|ag|rs|pm|do|lol|ltd)\b`, "YTS site"),
	r(`\byts\s*movies\b|\byify\b`, "YIFY/YTS"),
	r(`\brarbg\b`, "RARBG"),
	r(`open\s*subtitles|\bsubscene\b|\baddic7ed\b|\bpodnapisi\b|subtitles\s*\.\s*org|\bcenflix\b|\bmy-subs\b|getdirectlink|\bhdmovie8\b|\bexplosiveskull\b|\bpsarips\b|\btitlovi\b`, "subtitle/movie site"),
	r(`remove\s+all\s+ads|opt\s+out\s+of\s+all\s+ads|advertise\s+your\s+(product|brand|business)|support\s+us\s+and\s+become\s+(a\s+)?vip|become\s+a\s+vip\s+member`, "advert"),
	r(`watch\s+(movies|films)\s+(and\s+tv\s+shows\s+)?online|free\s+online\s+movies|want\s+more\s+fun\s+like\b.*\bmovie|free\s+warez|best\s+(movie|subtitle)s?\s+site`, "advert"),
	r(`\b(use|enter|with)\s+(the\s+|my\s+|our\s+)?promo\s*code\b|promo\s*code\s*:|\b1xbet\b|\bbet365\b|\bmelbet\b|\bt\.me/|\btelegram\s*:`, "advert / betting / telegram"),
	// streaming-service info cards ("More information at www.wannatalkaboutit.com"), in any language
	r(`wannatalkaboutit\s*\.\s*com`, "info-card link"),
	r(`(\bmore|\bm[áa]s|\bmais|\bplus\s+d['’]\s*|\bweitere|\bmehr|\bmaggiori|\bulteriori|\bmeer|\bmere?|\bwi[ęe]cej|\bv[íi]ce|\bdaha\s+fazla)\s*(info|bilgi)\S*\s.{0,40}(https?://|\bwww\.|\.(com|org|net)\b)`, moreInfoReason),
	// credit lines (start of cue)
	r(`^\W*(english\s+)?(subtitles?\s+(translations?|production)|subtitles?|subs?|captions?|closed\s+captions?|captioning|translations?|translated|transcripts?|transcribed|sync(ed|hronized|hronised)?|re-?sync(ed)?|timing|timed|corrected|corrections|subedit(ed)?|ripped|encoded|re-?encoded|proofread|retail\s+subs?)(\s+(and|&|/)\s+\w+)?\s+by\b\s*:?`, "credit line"),
	r(`^\W*(english\s+)?(subtitles|subs|srt|captions|closed\s+captions?|captioning|sync(ed)?|re-?sync(ed)?|ripped|encoded)\s*:\s*\S.{0,30}$`, "credit label"),
	r(`captioned\s+by\s+(the\s+national|visual\s+data|vitac)|caption(s|ing)?\s+by\s+(vitac?|cci|ncsi)\b|captions?\s+(made\s+possible|provided|paid\s+for|sponsored)\s+by\b|media\s+access\s+group\s+at\s+wgbh|beta\s+version\s+softsub`, "captioning credit"),
}

// suspectRules: worth a look, never removed unless ticked in the preview.
var suspectRules = []rule{
	r(`https?://|\bwww\.`, "contains a link"),
	r(`\b[a-z0-9-]{2,}\.(com|net|org|io|info|club|site|online|live|vip|app|cc|ws|xyz|gov|tv|bz|gg|mx)\b`, "contains a domain"),
	r(`^\W*(subtitles?|subs?|captions?)\b.{0,20}\bby\b`, "possible credit"),
	r(`^\W*(encoded|ripped|synced)\s+by\b`, "possible credit"),
}

var (
	tagRe   = regexp.MustCompile(`<[^>]*>|\{[^}]*\}`)
	spaceRe = regexp.MustCompile(`\s+`)
	// Go's (?i) does not fold the Turkish İ and ı to i, so "BİLGİ" would not match "bilgi"
	turkishI = strings.NewReplacer("İ", "I", "ı", "i")
	emailRe  = regexp.MustCompile(`(?i)[^\s@:;,<>()]+@[a-z0-9-]+(\.[a-z0-9-]+)+`)
)

// plainText removes formatting tags (<i>, {\an8}, ASS overrides, \N) so rules see the words only.
func plainText(s string) string {
	s = strings.NewReplacer(`\N`, " ", `\n`, " ", `\h`, " ", "|", " ", "\x00", "").Replace(s)
	s = tagRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

// Classify decides what to do with one cue's text.
func Classify(text string) (Verdict, string) {
	// real cues are a few hundred characters; corrupt files can have megabyte
	// "cues" that would make the regexes crawl
	if len(text) > 2000 {
		text = text[:2000]
	}
	t := plainText(text)
	if t == "" {
		return Keep, ""
	}
	// your own rules (rules.txt) come first
	if v, why, ok := customRules.Load().match(t); ok {
		return v, why
	}
	t = turkishI.Replace(t)
	for _, ru := range promoRules {
		if ru.re.MatchString(t) {
			return Promo, ru.reason
		}
	}
	// an e-mail address spoken or shown in the film is dialogue, not a link
	// worth checking; adverts with an address are caught by promoRules above
	t = emailRe.ReplaceAllString(t, " ")
	for _, ru := range suspectRules {
		if ru.re.MatchString(t) {
			return Suspect, ru.reason
		}
	}
	return Keep, ""
}
