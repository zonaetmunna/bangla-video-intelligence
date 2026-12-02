// Package normalize is the Bangla text normaliser (DESIGN.md section 3.2).
//
// It is the Go twin of evals/bvi_evals/normalize.py. Both must give the same
// output for every case in contracts/normalize/cases.json. Rules, in order:
//
//  1. Unicode NFC.
//  2. Nukta forms: U+09DC, U+09DD, U+09DF become base letter + U+09BC (NFC already does this).
//  3. Khanda ta: U+09A4 U+09CD U+200D becomes U+09CE.
//  4. Invisible characters are removed in both modes: U+200B, U+2060, U+FEFF, soft hyphen
//     U+00AD, LRM U+200E and RLM U+200F. ZWJ and ZWNJ are removed in strict mode only.
//  5. Strict: apostrophes are removed; every other Unicode punctuation rune, and "|" (often
//     typed as a dari), becomes a space.
//  6. Strict: ASCII digits become Bangla digits.
//  7. Strict: lowercase.
//  8. Both: whitespace runs become one space; trim both ends. NFC is applied once more at the end.
package normalize

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const (
	nukta    = "\u09BC"
	zwj      = "\u200D"
	zwnj     = "\u200C"
	khandaTa = "\u09CE"
)

var (
	nuktaFix = strings.NewReplacer(
		"\u09DC", "\u09A1"+nukta,
		"\u09DD", "\u09A2"+nukta,
		"\u09DF", "\u09AF"+nukta,
	)
	khandaFix = strings.NewReplacer("\u09A4\u09CD"+zwj, khandaTa)
	invisible = strings.NewReplacer(
		"\u200B", "", "\u2060", "", "\uFEFF", "", "\u00AD", "", "\u200E", "", "\u200F", "",
	)
	zeroWidth   = strings.NewReplacer(zwj, "", zwnj, "")
	apostrophes = map[rune]bool{'\'': true, '’': true, 'ʼ': true}
)

// Display is the light form used for subtitles: punctuation, digits and case are kept.
func Display(s string) string {
	return norm.NFC.String(collapseSpace(common(s)))
}

// Strict is the form used for search and WER.
func Strict(s string) string {
	s = zeroWidth.Replace(common(s))
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case apostrophes[r]:
			continue
		case r == '|' || unicode.IsPunct(r):
			b.WriteRune(' ')
		case r >= '0' && r <= '9':
			b.WriteRune('\u09E6' + (r - '0'))
		default:
			b.WriteRune(r)
		}
	}
	return norm.NFC.String(collapseSpace(strings.ToLower(b.String())))
}

func common(s string) string {
	s = norm.NFC.String(s)
	s = nuktaFix.Replace(s)
	s = khandaFix.Replace(s)
	return invisible.Replace(s)
}

func collapseSpace(s string) string {
	return strings.Join(strings.FieldsFunc(s, unicode.IsSpace), " ")
}

// Lang tags a line as "bn", "en" or "mixed" by script (CONTRACTS.md section 1, rule 6).
// A line with no letters at all counts as "bn".
func Lang(s string) string {
	var bn, en bool
	for _, r := range s {
		switch {
		case r >= '\u0980' && r <= '\u09FF':
			bn = true
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= 'À' && r <= 'ɏ'):
			en = true
		}
	}
	switch {
	case bn && en:
		return "mixed"
	case en:
		return "en"
	default:
		return "bn"
	}
}
