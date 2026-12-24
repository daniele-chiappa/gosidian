package index

import (
	"strings"
	"unicode/utf8"
)

// The unicode61 tokenizer of notes_fts (remove_diacritics 2), in Go: the
// tokens of a text, and the words they are in the index. SQLite's Unicode
// tables are older than Go's and its folding is its own (a kana keeps its
// voiced mark, a Hangul syllable stays whole, only the common diacritics
// are dropped), so they are read from SQLite: unicode61_table.go.

// foldRange is a run of token characters, lo to hi, that fold the same way.
type foldRange struct {
	lo, hi rune
	how    foldKind
	to     rune
}

type foldKind uint8

const (
	foldAdd  foldKind = iota // each to itself plus to
	foldPair                 // lo, lo+2, … each to the next one, the others to themselves
	foldTo                   // all to one character; to 0 drops a diacritic, which cannot start a token
)

// foldRune is the character a non-ASCII one is in the index, 0 for a
// dropped diacritic; ok is false for a separator.
func foldRune(c rune) (folded rune, ok bool) {
	lo, hi := 0, len(foldRanges)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if foldRanges[mid].hi < c {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo == len(foldRanges) || c < foldRanges[lo].lo {
		return 0, false
	}
	switch r := &foldRanges[lo]; r.how {
	case foldPair:
		return c + 1 - (c-r.lo)&1, true
	case foldTo:
		return r.to, true
	default:
		return c + r.to, true
	}
}

// decodeRune reads the non-ASCII character at text[k:] as FTS5 does, which
// reads what is not UTF-8 all the same: a stray byte as the character of
// its value, and a first byte with every continuation byte after it.
func decodeRune(text string, k int) (c rune, size int) {
	if c, size = utf8.DecodeRuneInString(text[k:]); size > 1 &&
		(k+size == len(text) || text[k+size]&0xC0 != 0x80) {
		return c, size
	}
	b := text[k]
	if b < 0xC0 {
		return rune(b), 1
	}
	var u uint32
	switch {
	case b < 0xE0:
		u = uint32(b & 0x1F)
	case b < 0xF0:
		u = uint32(b & 0x0F)
	case b < 0xF8:
		u = uint32(b & 0x07)
	case b < 0xFC:
		u = uint32(b & 0x03)
	case b < 0xFE:
		u = uint32(b & 0x01)
	}
	size = 1
	for k+size < len(text) && text[k+size]&0xC0 == 0x80 {
		u = u<<6 | uint32(text[k+size]&0x3F)
		size++
	}
	if u < 0x80 || u&^0x7FF == 0xD800 {
		return utf8.RuneError, size
	}
	return rune(min(u, utf8.MaxRune)), size
}

// Classes of a byte: a separator, an ASCII letter or digit, or part of a
// character beyond ASCII.
const (
	byteSep = iota
	byteToken
	byteWide
)

var byteClass = func() (t [256]uint8) {
	for c := range t {
		switch {
		case c >= utf8.RuneSelf:
			t[c] = byteWide
		case '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z':
			t[c] = byteToken
		}
	}
	return t
}()

// nextToken returns the first token of text at or after k, text[start:end];
// start is len(text) when there is none.
func nextToken(text string, k int) (start, end int) {
	for ; k < len(text); k++ {
		class := byteClass[text[k]]
		if class == byteSep {
			continue
		}
		size := 1
		if class == byteWide {
			var c rune
			c, size = decodeRune(text, k)
			if folded, ok := foldRune(c); !ok || folded == 0 {
				k += size - 1
				continue
			}
		}
		start, k = k, k+size
		for k < len(text) {
			class := byteClass[text[k]]
			if class == byteSep {
				break
			}
			size := 1
			if class == byteWide {
				var c rune
				c, size = decodeRune(text, k)
				if _, ok := foldRune(c); !ok {
					break
				}
			}
			k += size
		}
		return start, k
	}
	return len(text), len(text)
}

// foldToken is the word the token tok is in the index.
func foldToken(tok string) string {
	var b strings.Builder
	for k := 0; k < len(tok); {
		c := tok[k]
		if c < utf8.RuneSelf {
			b.WriteByte(lowerASCII(c))
			k++
			continue
		}
		r, size := decodeRune(tok, k)
		if folded, _ := foldRune(r); folded != 0 {
			b.WriteRune(folded)
		}
		k += size
	}
	return b.String()
}

func lowerASCII(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		c += 'a' - 'A'
	}
	return c
}

// tokenIs reports whether the token tok is word in the index, or with
// prefix starts with it, without folding tok whole.
func tokenIs(tok, word string, prefix bool) bool {
	k := 0
	for k < len(tok) {
		c := tok[k]
		if c < utf8.RuneSelf {
			if word == "" {
				return prefix
			}
			if lowerASCII(c) != word[0] {
				return false
			}
			word = word[1:]
			k++
			continue
		}
		r, size := decodeRune(tok, k)
		k += size
		folded, _ := foldRune(r)
		if folded == 0 {
			continue
		}
		if word == "" {
			return prefix
		}
		w, n := utf8.DecodeRuneInString(word)
		if w != folded {
			return false
		}
		word = word[n:]
	}
	return word == ""
}
