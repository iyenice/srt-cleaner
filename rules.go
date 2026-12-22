package main

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Verdict says what the cleaner thinks of one cue.
type Verdict int

const (
	Keep    Verdict = iota // normal dialogue
	Promo                  // advert / site promo / credit: removed by default
	Suspect                // looks odd, shown in preview but NOT removed unless you tick it
)

const (
	moreInfoReason   = "\"more information\" link"
	infoCardReason   = "info-card link"
	creditLabel      = "credit label"
	weakCreditReason = "translator/encoder credit"
	promoCodeReason  = "promo code"
)

type rule struct {
	re     *regexp.Regexp
	reason string
	// lits: the lower-cased cue must contain one of these for the rule to be
	// tried at all. Every text the pattern can match contains one of them, so
	// this only skips work (TestPrefilterIsExact checks it).
	lits []string
	need *regexp.Regexp // must also match somewhere in the cue, or the rule does not fire
	veto *regexp.Regexp // if this matches, the rule does not fire (ordinary dialogue)
}

func r(pattern, reason string, lits ...string) rule {
	return rule{re: regexp.MustCompile(`(?i)` + pattern), reason: reason, lits: lits}
}

func (ru rule) needs(re *regexp.Regexp) rule  { ru.need = re; return ru }
func (ru rule) vetoes(re *regexp.Regexp) rule { ru.veto = re; return ru }

var (
	// linkish: a web address or a known subtitle/torrent site. Advert phrases
	// such as "watch movies online" only count as promo next to one of these.
	linkish = regexp.MustCompile(`(?i)https?://|\bwww\.|\b[a-z0-9-]+\.(com|org|net|info|io|me|tv|bz|mx|lt|am|ag|rs|pm|to|gg|cc|ws|xyz|club|site|online|live|vip|app|link|ru|tr|de|fr|es|it|nl|pl|cz|hr|si|ba|uk|co)\b|\bt\.me/|\byts\b|\byify\b|opensub|subscene|addic7ed|podnapisi|titlovi|rarbg`)
	// spoken: a promo code read out in a scene ("Use promo code PIZZA, it's half off")
	spoken = regexp.MustCompile(`(?i)\b(it's|that's|i'm|you're|he's|she's|we're|they're|i'll|you'll|i|me)\b`)
	// creditVeto: "Encoded by the Enigma machine", "Subtitles by the way",
	// "Translated by whom?", "Timing by sunset is crucial" are dialogue, not
	// credits: a credit names someone and has no verb of its own.
	creditVeto = regexp.MustCompile(`(?i)\bby\s*:?\s*(the|a|an|my|your|his|her|our|their|its|this|that|these|those|whom|who|what|which|me|him|us|them|you|it|then|now|tomorrow|tonight|today|noon|midnight|morning|evening|night|monday|tuesday|wednesday|thursday|friday|saturday|sunday|way|god|hand|accident|mistake|far|myself|yourself|himself|herself|ourselves|themselves|one|two|three|ten|hundreds|thousands|car|train|plane|bus|boat|phone|email|mail|force|law|chance|default|design|heart|name)\b|\?\s*$|\b(is|are|was|were|will|would|can|could|should|must|has|have|had|isn't|aren't|wasn't|don't|didn't|won't|that's|it's|he's|she's|there's|who's|what's|i'm|you're|we're|they're)\b`)
)

// workVeto adds: "translated by monks" is more likely the middle of a sentence
// that runs over several cues than a credit, which starts with a capital.
var workVeto = regexp.MustCompile(creditVeto.String() + `|^(?-i:translat|transcri|tim(ed|ing)\b|correct|ripped|encoded|re-?encoded|proofread)[^@\d]*\bby\s*:?\s*(?-i:\p{Ll}+)\s*$`)

// ownSite: "downloaded from the company site, www.…" is somebody talking.
var ownSite = regexp.MustCompile(`(?i)\bfrom\s+(the|a|an|my|your|his|her|our|their|this|that|some)\b`)

// telegramAdvert: "Join the Telegram group." is something people in films say;
// adverts name their own channel, a link or an @name.
var telegramAdvert = regexp.MustCompile(linkish.String() + `|@\w|(?i:\b(our|my|notre|nuestro|nosso|nostro|unser(em|en)?|nasz(ego|ym)?|kanal[ıi]m[ıi]z\w*)\b|наш)`)

// talk: somebody is speaking about the site or the telegram, so it is no advert.
var talk = regexp.MustCompile(`(?i)\?\W*$|\b(i|i'm|me|my|he|she|his|her|we|was|were|did|does|said|says|sent|had|sir|is\s+it|it's|that's)\b`)

// siteTalk: a sentence about a subtitle site. "Subtitles downloaded from
// OpenSubtitles" and "Support OpenSubtitles!" have none of these words.
var siteTalk = regexp.MustCompile(talk.String() + `|(?i:\b(they|them|came|come|comes|got|get|gets|found|find|heard|never|used|use|uses|like|likes|loves?|hates?|is|are|has|had|have|been|works?|worked|died|sued|hacked|closed|stole|try|tried|ask|asked|check|checked|look|looked)\b)`)

// labelAnswer: "Subtitles: off", "Captions: English" name no person or group.
var labelAnswer = regexp.MustCompile(`(?i):\s*(on|off|none|yes|not|now|here|there|please|english|spanish|french|german|dutch|italian|turkish|available|disabled|enabled|missing|ready|done|both|same|unknown)[\s\pP]*$`)

// properName: one to five words that start with a capital letter, a digit or @
// (or hold a capital, like aRGENTeaM), with small words such as "de" or "and"
// between them. Everyday words after a label ("Subtitles: off") are no name.
const (
	nameWord   = `((?-i:\p{Lu})\.|(?-i:\p{Ll}*[\p{Lu}\d@])[^\s,.!?:：]*(\.[^\s,.!?:：]+)*)` // "K." or "Kaya"
	nameSep    = `(\.?\s+|\s*[&/+-]\s*)`
	nameJoin   = `((de|da|do|di|du|del|della|for|van|von|der|den|la|le|al|bin|and|et|und|en|och|og|e|y|i|ve|и)\s+)?`
	properName = nameWord + `(` + nameSep + nameJoin + nameWord + `){0,4}`

	workCreditVerb = `(english\s+)?(subs?|sync(ed|hronized|hronised)?|re-?sync(ed)?|retail\s+subs?|translations?|translated|transcripts?|transcribed|timing|timed|corrected|corrections|subedit(ed)?|ripped|encoded|re-?encoded|proofread)(\s*(\band\b|&|/|,|\+)\s*\w+)?`
	// after "by" a nickname in small letters is common ("corrected by honeybunny")
	workCredit = workCreditVerb + `\s+by\s*:?\s*(` + properName + `|[^\s,.!?:：]{3,40})`
)

// subtitleSites: names that mean nothing but a subtitle site or group.
const subtitleSites = `\bsubdivx\b|\bargenteam\s*\.\s*net\b|\blegendas\s*\.\s*tv\b|\bsubspedia\b|\bsubcentral\b|\bnapiprojekt\b|\bnotabenoid\b|\b(tv|movie)subtitles\s*\.\s*(net|org)\b|\byify-?subtitles\b|\bsubtitlecat\b|\bsubf2m\b|\bdownsub\s*\.\s*com\b|\bsous-titres\s*\.\s*eu\b`

// promoRules: a cue matching any of these is an injected advert or a credit
// line. Weak phrases need a link (need) or a name (veto), so dialogue such as
// "I downloaded from the server" or "Encoded by the Enigma machine" is kept.
var promoRules = append([]rule{
	// release-group / site injections
	r(`^\W*((sub(title)?s?|file|movie)\s+)?downloaded\s+from\b`, "\"downloaded from\" promo", "downloaded").needs(linkish).vetoes(ownSite),
	r(`\bofficial\b.{0,20}\b(movies?|films?|series|tv|subtitles?|torrents?|yify|yts|rarbg)\b.{0,15}\bsite\s*:`, "\"official … site\" promo", "official").needs(linkish),
	r(`\byts\s*\.\s*(bz|gg|mx|lt|am|ag|rs|pm|do|lol|ltd)\b`, "YTS site", "yts"),
	r(`\byts\s*movies\b|\byify\b`, "YIFY/YTS", "yts", "yify").vetoes(talk),
	r(`\brarbg\b`, "RARBG", "rarbg").vetoes(talk),
	// people in films may name these ("The file came from OpenSubtitles."): with
	// a web address it is an advert, without one a sentence is only shown
	r(`\b(open-?subtitles|subscene|addic7ed|podnapisi)\s*\.\s*[a-z]{2,4}\b`, "subtitle/movie site", "opensubtitles", "open-subtitles", "subscene", "addic7ed", "podnapisi"),
	r(`\bopen-?subtitles\b|\bsubscene\b|\baddic7ed\b|\bpodnapisi\b`, "subtitle/movie site", "opensubtitles", "open-subtitles", "subscene", "addic7ed", "podnapisi").vetoes(siteTalk),
	r(`open\s+subtitles\s*\.\s*(org|com)|subtitles\s*\.\s*org|\bcenflix\b|\bmy-subs\b|getdirectlink|\bhdmovie8\b|\bexplosiveskull\b|\bpsarips\b|titlovi\s*\.\s*com|\bosdb\.link\b|\b(turkce)?altyazi\s*\.\s*(org|net|com)\b|\bplanetdp\s*\.\s*org\b|\bdivxplanet\s*\.\s*com\b|`+subtitleSites, "subtitle/movie site",
		"open", "subtitles", "cenflix", "my-subs", "getdirectlink", "hdmovie8", "explosiveskull", "psarips", "titlovi", "osdb", "altyazi", "planetdp", "divxplanet",
		"subdivx", "argenteam", "legendas", "subspedia", "subcentral", "napiprojekt", "notabenoid", "tvsubtitles", "moviesubtitles", "subtitlecat", "subf2m", "downsub", "sous-titres"),
	r(`remove\s+all\s+ads|opt\s+out\s+of\s+all\s+ads|^\W*advertise\s+your\s+(product|brand|business)|support\s+us\s+and\s+become\s+(a\s+)?vip|become\s+a?\s*vip\s+member`, "advert", "ads", "advertise", "vip").needs(linkish),
	r(`watch\s+(movies|films)\s+(and\s+tv\s+shows\s+)?online|free\s+online\s+movies|want\s+more\s+fun\s+like\b.*\bmovie|free\s+warez|best\s+(movie|subtitle)s?\s+site`, "advert", "watch", "online", "want", "warez", "best").needs(linkish),
	r(`\b(use|enter)\s+promo\s*code\s+\S|promo\s*code\s*:\s*\S`, promoCodeReason, "promo").needs(linkish).vetoes(spoken),
	r(`\b(use|with|enter)\s+(the\s+)?(free|promo|bonus|discount)?\s*code:?\s+["'“]?(?-i:[A-Z0-9]{4,})\b`, "advert code", "code").needs(linkish).vetoes(spoken),
	r(`\b1xbet\b|\bmelbet\b|\bbetwinner\d*\b|\bmostbet\b`, "betting advert", "1xbet", "melbet", "betwinner", "mostbet"),
	r(`\bbet365\b`, "betting advert", "bet365").needs(linkish), // people in films do say this name
	r(`\bt\.me/|\btelegram\b.{0,40}(@\w|https?://|\bwww\.)|\btelegram\s*:\s*@`, "telegram link", "t.me/", "telegram"),
	r(`\btelegram\s+(channel|group|kanal)|\bkanal\w*\s+(na\s+)?telegram|@\w+\s+(on|en|auf|su|na|no)\s+telegram\b`, "telegram channel", "telegram").needs(telegramAdvert).vetoes(talk),
	// streaming-service info cards ("More information at www.wannatalkaboutit.com"), in any language
	r(`wannatalkaboutit\s*\.\s*com`, infoCardReason, "wannatalkaboutit"),
	r(`(\bmore|\bm[áa]s|\bmais|\bplus\s+d['’]\s*|\bweitere|\bmehr|\bmaggiori|\bulteriori|\bmeer|\bmere?|\bwi[ęe]cej|\bv[íi]ce|\bdaha\s+fazla)\s*(info|bilgi)\S*\s.{0,40}(https?://|\bwww\.|\.(com|org|net)\b)`, moreInfoReason, "info", "bilgi"),
	// credit lines (start of cue). Subtitle/caption credits count anywhere:
	// broadcast captions put them mid-episode after the cold open.
	r(`^\W*(english\s+)?(subtitles?\s+(translations?|production)|subtitles?|captions?|closed\s+captions?|captioning)(\s+(and|&|/)\s+\w+)?\s+by\b\s*:?`, "credit line", "by").vetoes(creditVeto),
	// translator/encoder credits use everyday words ("subs by Norway, sir"), so
	// only at the start or end of a file, and only with a name and nothing else
	r(`^\W*`+workCredit+`([\s\-–—,.&|/]+`+workCredit+`){0,3}`+foreignTail, weakCreditReason, "by").vetoes(workVeto),
	r(`^\W*(english\s+)?(subtitles|subs|srt|captions|closed\s+captions?|captioning|sync(ed)?|re-?sync(ed)?)\s*:\s*`+properName+foreignTail, creditLabel, "subtitles", "subs", "srt", "caption", "sync").vetoes(labelAnswer),
	// one word in small letters is a nickname, unless it is an answer
	r(`^\W*(english\s+)?(subtitles|subs|captions|closed\s+captions?)\s*:\s*[\p{L}\d_-]{3,40}`+foreignTail, creditLabel, "subtitles", "subs", "caption").vetoes(labelAnswer),
	r(`captioned\s+by\s+(the\s+national|visual\s+data|vitac)|caption(s|ing)?\s+by\s+(vitac?|cci|ncsi)\b|caption(s|ing)\s+(made\s+possible|provided|paid\s+for|sponsored)\s+by\b|media\s+access\s+group\s+at\s+wgbh|beta\s+version\s+softsub`, "captioning credit", "caption", "media", "softsub"),
}, foreignCreditRules()...)

// suspectRules: worth a look, never removed unless ticked in the preview.
var suspectRules = append([]rule{
	r(`https?://|\bwww\.`, "contains a link", "http", "www."),
	r(`\b[a-z0-9-]{2,}\.(com|net|org|io|info|club|site|online|live|vip|app|cc|ws|xyz|gov|tv|bz|gg|mx)\b`, "contains a domain",
		".com", ".net", ".org", ".io", ".info", ".club", ".site", ".online", ".live", ".vip", ".app", ".cc", ".ws", ".xyz", ".gov", ".tv", ".bz", ".gg", ".mx"),
	r(`^\W*(subtitles?|subs?|captions?)\b.{0,20}\bby\b`, "possible credit", "by"),
	r(`^\W*`+workCreditVerb+`\s+by\b`, "possible credit", "by").vetoes(creditVeto),
	r(`^\W*(english\s+)?(subtitles|subs|captions|closed\s+captions?|ripped|encoded)\s*:\s*\S`, "possible credit", "subtitles", "subs", "caption", "ripped", "encoded"),
	r(`\byts\b|\byify\b|\brarbg\b|\bopen-?subtitles\b|\bsubscene\b|\baddic7ed\b|\bpodnapisi\b`, "names a movie site", "yts", "yify", "rarbg", "opensubtitles", "open-subtitles", "subscene", "addic7ed", "podnapisi"),
	r(`\btelegram\s+(channel|group|kanal)`, "names a telegram channel", "telegram"),
}, foreignSuspectRules()...)

var (
	// Go's (?i) does not fold the Turkish İ and ı to i, so "BİLGİ" would not match "bilgi"
	turkishI = strings.NewReplacer("İ", "I", "ı", "i")
	tagSpace = strings.NewReplacer(`\N`, " ", `\n`, " ", `\h`, " ", "|", " ", "\x00", "")
	emailRe  = regexp.MustCompile(`(?i)[^\s@:;,<>()]+@[a-z0-9-]+(\.[a-z0-9-]+)+`)
)

// plainText removes formatting tags (<i>, {\an8}, ASS overrides, \N) so rules see the words only.
// It does the same as replacing tagRe and then spaceRe with " " (see
// plainTextRegex in the tests), in one pass, because it runs on every cue.
func plainText(s string) string {
	if !isASCII(s) {
		s = invisible.Replace(s)
	}
	if strings.IndexByte(s, '\\') >= 0 || strings.IndexByte(s, '|') >= 0 || strings.IndexByte(s, 0) >= 0 {
		s = tagSpace.Replace(s)
	}
	var b strings.Builder
	b.Grow(len(s))
	space := false // last byte written was a collapsed space
	put := func(c byte) {
		if c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r' {
			if !space {
				b.WriteByte(' ')
				space = true
			}
			return
		}
		b.WriteByte(c)
		space = false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '<' || c == '{' {
			closer := byte('>')
			if c == '{' {
				closer = '}'
			}
			if j := strings.IndexByte(s[i+1:], closer); j >= 0 {
				put(' ')
				i += j + 1
				continue
			}
		}
		put(c)
	}
	return strings.TrimSpace(b.String())
}

// invisible: characters without a shape (zero-width spaces, direction marks,
// soft hyphen). They can split a word ("Y\u200bTS.MX") so that no rule sees it.
var invisible = strings.NewReplacer("\u00ad", "", "\u200b", "", "\u200c", "", "\u200d", "", "\u200e", "", "\u200f", "",
	"\u202a", "", "\u202b", "", "\u202c", "", "\u202d", "", "\u202e", "", "\u2060", "",
	"\u2066", "", "\u2067", "", "\u2068", "", "\u2069", "", "\ufeff", "")

// maxJudged: Classify reads this many bytes of a cue. Real cues are a few
// hundred characters; corrupt files can have megabyte "cues" that would make
// the regexes crawl. safeVerdict never ticks a longer one.
const maxJudged = 2000

// Classify decides what to do with one cue's text.
func Classify(text string) (Verdict, string) {
	if len(text) > maxJudged {
		text = text[:maxJudged]
	}
	t := plainText(text)
	if t == "" {
		return Keep, ""
	}
	// your own rules (rules.txt) come first
	if v, why, ok := customRules.Load().match(t); ok {
		return v, why
	}
	if !isASCII(t) {
		t = turkishI.Replace(t)
	}
	low := lowerFold(t)
	ru, ok, weak := firstMatch(promoRules, promoIndex, t, low)
	if ok {
		return Promo, ru.reason
	}
	if weak != "" {
		// an advert phrase without the link that real adverts carry: show it, do not remove it
		return Suspect, weak + " without a link"
	}
	// an e-mail address spoken or shown in the film is dialogue, not a link
	// worth checking; adverts with an address are caught by promoRules above
	if strings.IndexByte(t, '@') >= 0 {
		t = emailRe.ReplaceAllString(t, " ")
		low = lowerFold(t)
	}
	if ru, ok, _ := firstMatch(suspectRules, suspectIndex, t, low); ok {
		return Suspect, ru.reason
	}
	return Keep, ""
}

// lowerFold lower-cases text for the literal prefilter the same way (?i)
// treats it: the long s and the Kelvin sign fold to ASCII s and k.
var foldExtra = strings.NewReplacer("ſ", "s", "\u212a", "k")

func lowerFold(t string) string {
	if isASCII(t) {
		return strings.ToLower(t)
	}
	return foldExtra.Replace(strings.ToLower(t))
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// litIndex finds, in one pass over a cue, the rules that have one of their
// literals in it. Literals of one, two and more bytes have their own table;
// the tables only say where to look, the literal itself is then compared, so
// the answer is exact.
type litIndex struct {
	one   [256]uint64
	two   [1024]uint16 // number of a list in refs, 0 = none
	three [8192]uint16
	refs  [][]litRef
}

type litRef struct {
	lit   string
	rules uint64 // bit i: rule i has this literal
}

func slot2(a, b byte) int    { return (int(a)*33 ^ int(b)) & 1023 }
func slot3(a, b, c byte) int { return ((int(a)*31^int(b))*37 ^ int(c)) & 8191 }

func indexLits(rules []rule) *litIndex {
	if len(rules) > 64 {
		panic("litIndex holds 64 rules")
	}
	x := &litIndex{refs: make([][]litRef, 1)}
	add := func(slot *uint16, lit string, bit uint64) {
		if *slot == 0 {
			*slot = uint16(len(x.refs))
			x.refs = append(x.refs, nil)
		}
		list := x.refs[*slot]
		for i := range list {
			if list[i].lit == lit {
				list[i].rules |= bit
				return
			}
		}
		x.refs[*slot] = append(list, litRef{lit, bit})
	}
	for i, ru := range rules {
		bit := uint64(1) << i
		for _, l := range ru.lits {
			switch len(l) {
			case 0:
				panic("empty literal in rule " + ru.reason)
			case 1:
				x.one[l[0]] |= bit
			case 2:
				add(&x.two[slot2(l[0], l[1])], l, bit)
			default:
				add(&x.three[slot3(l[0], l[1], l[2])], l, bit)
			}
		}
	}
	return x
}

// rulesIn returns the rules with a literal in low; bit i stands for rule i.
func (x *litIndex) rulesIn(low string) (set uint64) {
	look := func(list uint16, at int) {
		for _, r := range x.refs[list] {
			if strings.HasPrefix(low[at:], r.lit) {
				set |= r.rules
			}
		}
	}
	for i := 0; i < len(low); i++ {
		set |= x.one[low[i]]
		if i+1 < len(low) {
			if l := x.two[slot2(low[i], low[i+1])]; l != 0 {
				look(l, i)
			}
			if i+2 < len(low) {
				if l := x.three[slot3(low[i], low[i+1], low[i+2])]; l != 0 {
					look(l, i)
				}
			}
		}
	}
	return set
}

var promoIndex, suspectIndex = indexLits(promoRules), indexLits(suspectRules)

// usePrefilter can be switched off by tests to compare against plain matching.
var usePrefilter = true

// firstMatch returns the first rule that fires. weak is the reason of the
// first rule whose phrase matched but whose need (a link) did not.
func firstMatch(rules []rule, x *litIndex, t, low string) (hit rule, ok bool, weak string) {
	set := x.rulesIn(low)
	if usePrefilter && set == 0 {
		return rule{}, false, ""
	}
	for i := range rules {
		ru := &rules[i]
		if usePrefilter && set&(1<<i) == 0 {
			continue
		}
		if !ru.re.MatchString(t) {
			continue
		}
		if ru.veto != nil && ru.veto.MatchString(t) {
			continue
		}
		if ru.need != nil && !ru.need.MatchString(t) {
			if weak == "" {
				weak = ru.reason
			}
			continue
		}
		return *ru, true, weak
	}
	return rule{}, false, weak
}
