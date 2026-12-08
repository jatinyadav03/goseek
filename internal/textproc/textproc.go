// Package textproc turns raw text into index terms.
//
// Pipeline: split on non letter/digit -> lowercase -> drop stopwords -> stem.
// The SAME pipeline must run at index time and at query time, otherwise a
// query for "Running" would never match a document containing "runs".
package textproc

import (
	"strings"
	"unicode"
)

// stopwords are very common words that carry almost no meaning for ranking.
// Dropping them shrinks the index and stops them from dominating scores.
var stopwords = map[string]struct{}{}

func init() {
	for _, w := range strings.Fields(`a an and are as at be but by for from has have he
		her his i if in into is it its me my no not of on or our she so such than that
		the their them then there these they this to was we were what when where which
		who whom why will with you your can do does did been being had would should could
		also any all more most other some only own same too very just about over after
		before up down out off again further once here both each few nor`) {
		stopwords[w] = struct{}{}
	}
}

// IsStopword reports whether w (already lowercased) is a stopword.
func IsStopword(w string) bool {
	_, ok := stopwords[w]
	return ok
}

// Words splits text into lowercase words without stopword removal or stemming.
// Useful for autocomplete, where we want the user's real words.
func Words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// Tokenize runs the full pipeline and returns index terms in order.
func Tokenize(text string) []string {
	words := Words(text)
	out := words[:0] // reuse the backing array: no extra allocation
	for _, w := range words {
		if len(w) < 2 || len(w) > 40 || IsStopword(w) {
			continue
		}
		out = append(out, Stem(w))
	}
	return out
}

// Stem is a small rule-based English stemmer (a simplified Porter stemmer).
// It maps plural and -ed/-ing forms to a common root:
//
//	ponies -> pony, caresses -> caress, searches -> search, cats -> cat,
//	running -> run, jumped -> jump, cache/caches/cached -> cach
//
// A stem does not need to be a real word; it only needs to be the SAME for
// related words. A full Porter stemmer has ~60 rules; this covers the forms
// that matter most and is easy to explain. Trade-off: some over/under-stemming
// (e.g. "hope" and "hop" collide).
func Stem(w string) string {
	if len(w) <= 3 {
		return w
	}
	switch {
	case strings.HasSuffix(w, "sses"):
		w = w[:len(w)-2] // caresses -> caress
	case strings.HasSuffix(w, "ches") || strings.HasSuffix(w, "shes") ||
		strings.HasSuffix(w, "xes") || strings.HasSuffix(w, "zes"):
		w = w[:len(w)-2] // searches -> search, boxes -> box
	case strings.HasSuffix(w, "ies") && len(w) > 4:
		w = w[:len(w)-3] + "y" // ponies -> pony
	case strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") &&
		!strings.HasSuffix(w, "us") && !strings.HasSuffix(w, "is"):
		w = w[:len(w)-1] // cats -> cat
	}
	for _, suf := range []string{"ing", "ed"} {
		if strings.HasSuffix(w, suf) {
			root := w[:len(w)-len(suf)]
			if len(root) >= 3 && hasVowel(root) {
				w = undouble(root)
			}
			break
		}
	}
	// Drop a final silent "e" so cache / caches / cached / caching agree.
	if len(w) > 3 && strings.HasSuffix(w, "e") && !strings.HasSuffix(w, "ee") {
		w = w[:len(w)-1]
	}
	return w
}

func hasVowel(s string) bool { return strings.ContainsAny(s, "aeiouy") }

// undouble turns "runn" into "run" and "stopp" into "stop", but keeps
// "fall", "miss", "buzz" (l, s, z doubles are part of the real root).
func undouble(s string) string {
	n := len(s)
	if n >= 2 && s[n-1] == s[n-2] && !strings.ContainsRune("lsz", rune(s[n-1])) &&
		!strings.ContainsRune("aeiou", rune(s[n-1])) {
		return s[:n-1]
	}
	return s
}
