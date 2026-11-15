package main

// Deterministic pre-filter — runs before any AI call so obvious cases cost
// nothing. A hit never rejects or deletes a confession: the caller sends it to
// the admin chat with the hit's label, and no AI credits are spent on it.
//
// Matching is done on normalized words: accents folded, lower-cased, common
// leet digits mapped to letters, punctuation removed and repeated letters
// collapsed ("bodooooh" and "RAWRRRRRR" still match).

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Highest priority first — this is the order labels show up in the admin DM.
var hitLabels = []struct{ category, label string }{
	{"self_harm", "🚨 SELF-HARM / CRISIS"},
	{"racism", "⚠️ RACE / HATE WORD"},
	{"curse", "🤬 CURSE WORD"},
	{"contact", "🔗 LINK / PHONE / HANDLE"},
	{"admin_word", "📌 ADMIN KEYWORD"},
}

// ── Word lists (edit freely; plain lowercase, no need to add spelling variants) ──

var selfHarmWords = []string{
	"bunuh diri", "nak mati", "taknak hidup", "tak nak hidup", "malas hidup",
	"potong nadi", "suicide", "suicidal", "kill myself", "end my life", "self harm",
}

var racismWords = []string{
	"indian", "negro", "nigga", "nigger", "chinese", "melayu", "malay", "cina",
	"keling", "pendatang", "bangla",
}

var curseWords = []string{
	"bodoh", "bodo", "bengap", "bangang", "bahlol", "tolol", "sial", "celaka",
	"bangsat", "babi", "anjing", "haram jadah", "kepala hotak", "puki", "pukimak",
	"cibai", "lancau", "pantat", "kontol", "fuck", "shit", "bitch", "bastard",
	"asshole", "motherfucker", "cunt", "dick",
}

// Matched as whole words only, and no Malay suffixes (so "oku" is not "ok").
var adminWords = []string{"aqil imut", "rawrrrrrr", "okay", "ok"}

// Malay/English endings allowed after a harmful word ("bodohnya", "sialah").
var wordSuffixes = []string{"nya", "lah", "la", "kah", "ku", "mu", "s", "es"}

// ── Normalization ─────────────────────────────────────────────────────────────

var leet = map[rune]rune{'0': 'o', '1': 'i', '3': 'e', '4': 'a', '5': 's', '7': 't', '@': 'a', '$': 's'}

var accentFold = func() map[rune]rune {
	m := map[rune]rune{}
	for _, group := range []string{
		"aàáâãäåāăą", "cçćč", "eèéêëēėęě", "iìíîïīį", "nñńň",
		"oòóôõöøō", "uùúûüūů", "yýÿ", "sśšş", "zźżž",
	} {
		base := rune(group[0])
		for _, r := range group[1:] {
			m[r] = base
		}
	}
	return m
}()

func normalizeWords(s string) []string {
	var b strings.Builder
	last := rune(-1)
	for _, r := range s {
		r = unicode.ToLower(r)
		if f, ok := accentFold[r]; ok {
			r = f
		}
		if l, ok := leet[r]; ok {
			r = l
		}
		if r < 'a' || r > 'z' {
			r = ' '
		}
		if r == last {
			continue // collapses repeated letters (and runs of spaces)
		}
		last = r
		b.WriteRune(r)
	}
	return strings.Fields(b.String())
}

type wordRule struct {
	term     string   // as written in the list, shown to the admin
	words    []string // normalized
	suffixes bool
}

type ruleSet struct {
	category string
	rules    []wordRule
}

func compileWords(terms []string, suffixes bool) []wordRule {
	out := make([]wordRule, 0, len(terms))
	for _, t := range terms {
		out = append(out, wordRule{term: t, words: normalizeWords(t), suffixes: suffixes})
	}
	return out
}

var wordRuleSets = []ruleSet{
	{"self_harm", compileWords(selfHarmWords, true)},
	{"racism", compileWords(racismWords, true)},
	{"curse", compileWords(curseWords, true)},
	{"admin_word", compileWords(adminWords, false)},
}

var normSuffixes = func() []string {
	out := make([]string, len(wordSuffixes))
	for i, s := range wordSuffixes {
		out[i] = strings.Join(normalizeWords(s), "")
	}
	return out
}()

func (r wordRule) matchAt(words []string, i int) bool {
	n := len(r.words)
	for j := 0; j < n-1; j++ {
		if words[i+j] != r.words[j] {
			return false
		}
	}
	w, t := words[i+n-1], r.words[n-1]
	if w == t {
		return true
	}
	return r.suffixes && strings.HasPrefix(w, t) && slices.Contains(normSuffixes, w[len(t):])
}

func (r wordRule) match(words []string) bool {
	for i := 0; i+len(r.words) <= len(words); i++ {
		if r.matchAt(words, i) {
			return true
		}
	}
	return false
}

// ── Links / phone numbers / handles (checked on the raw text) ────────────────

var contactPatterns = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"link", regexp.MustCompile(`(?i)\b(?:https?://|www\.|t\.me/)\S+`)},
	{"link", regexp.MustCompile(`(?i)\b[a-z0-9-]+\.(?:com|net|org|io|me|my|gg|ly|co|app|xyz|tk|link)\b`)},
	{"email", regexp.MustCompile(`[\w.+-]+@[\w-]+\.\w+`)},
	{"phone", regexp.MustCompile(`\+?\d(?:[\s().-]?\d){8,}`)},
	{"handle", regexp.MustCompile(`(?:^|[^\w.])@[A-Za-z0-9_.]{3,}`)},
	{"handle", regexp.MustCompile(`(?i)\b(?:ig|insta(?:gram)?|tele(?:gram)?|tg|wa|wasap|whatsapp|snap(?:chat)?|tiktok)\s*[:@]\s*\S+`)},
}

type hit struct {
	category string // key into hitLabels
	detail   string // the rule/term that matched
}

func (h hit) String() string {
	for _, l := range hitLabels {
		if l.category == h.category {
			return l.label + ": " + h.detail
		}
	}
	return h.detail
}

// prefilter returns every rule the text trips, highest-priority category first.
func prefilter(text string) []hit {
	var hits []hit
	words := normalizeWords(text)
	for _, set := range wordRuleSets {
		for _, r := range set.rules {
			if r.match(words) {
				hits = append(hits, hit{set.category, r.term})
			}
		}
	}
	for _, p := range contactPatterns {
		h := hit{"contact", p.kind}
		// The same contact kind can match two patterns — keep it once.
		if p.re.MatchString(text) && !slices.Contains(hits, h) {
			hits = append(hits, h)
		}
	}
	rank := func(h hit) int {
		return slices.IndexFunc(hitLabels, func(l struct{ category, label string }) bool { return l.category == h.category })
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return rank(a) - rank(b) })
	return hits
}
