package knowledgeplugin

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// asciiRunRe matches an ASCII identifier/word (separators may be . _ - /).
var asciiRunRe = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_.\-/]*`)

// identSepRe splits an identifier into its parts.
var identSepRe = regexp.MustCompile(`[_.\-/]+`)

// numRunRe matches version strings and multi-digit numbers.
var numRunRe = regexp.MustCompile(`\d+(?:\.\d+)+|\d{3,}`)

// identifierTokenizer produces lexical tokens for BM25.
// Chinese content words come from jieba POS tagging; ASCII identifiers are
// kept whole and also split on . _ - /; pure-ASCII single-character fragments
// and stop words are dropped. Multiplicity is preserved so term frequency is
// visible to the scorer (the old deduplicating path always produced tf=1).
func identifierTokenizer(text string) []string {
	out := make([]string, 0, 64)
	if x := kbJiebaInstance(); x != nil {
		for _, tagged := range x.Tag(CleanText(text)) {
			idx := strings.LastIndex(tagged, "/")
			if idx < 0 {
				continue
			}
			word, tag := strings.TrimSpace(tagged[:idx]), tagged[idx+1:]
			if word == "" || stopWords[word] || utf8.RuneCountInString(word) < 2 || !contentPOS[tag] {
				continue
			}
			if isPureASCII(word) {
				continue // ASCII identifiers are handled by asciiRunRe below
			}
			out = append(out, strings.ToLower(word))
		}
	}
	for _, run := range asciiRunRe.FindAllString(text, -1) {
		lower := strings.ToLower(run)
		if len(lower) >= 3 {
			out = append(out, lower)
		}
		parts := identSepRe.Split(lower, -1)
		if len(parts) < 2 {
			continue
		}
		for _, p := range parts {
			if len(p) >= 3 {
				out = append(out, p)
			}
		}
	}
	for _, n := range numRunRe.FindAllString(text, -1) {
		out = append(out, n)
	}
	return out
}

func isPureASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
