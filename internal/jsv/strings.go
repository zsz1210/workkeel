package jsv

import (
	"strings"
	"unicode"
)

// IsSpace reports whether r is JavaScript white space or a line terminator:
// the set String.prototype.trim removes and the regular expression \s matches.
func IsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

// Trim is String.prototype.trim.
func Trim(s string) string {
	start := 0
	for start < len(s) {
		r, size := DecodeRune(s[start:])
		if !IsSpace(r) {
			break
		}
		start += size
	}
	end := len(s)
	for end > start {
		i := end - 1
		for i > start && s[i]&0xC0 == 0x80 {
			i--
		}
		r, _ := DecodeRune(s[i:end])
		if !IsSpace(r) {
			break
		}
		end = i
	}
	return s[start:end]
}

// HasNonSpace reports whether the regular expression /\S/u matches s.
func HasNonSpace(s string) bool {
	for i := 0; i < len(s); {
		r, size := DecodeRune(s[i:])
		if !IsSpace(r) {
			return true
		}
		i += size
	}
	return false
}

// Len is the JavaScript string length in UTF-16 code units.
func Len(s string) int {
	n := 0
	for i := 0; i < len(s); {
		r, size := DecodeRune(s[i:])
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
		i += size
	}
	return n
}

// CodePoints is the number of Unicode code points, as Ajv's minLength and
// maxLength count them.
func CodePoints(s string) int {
	n := 0
	for i := 0; i < len(s); {
		_, size := DecodeRune(s[i:])
		n++
		i += size
	}
	return n
}

// ToLower is String.prototype.toLowerCase for the cases that differ from a
// plain rune mapping: U+0130 and the final form of capital sigma.
func ToLower(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		switch r {
		case 0x130:
			b.WriteString("i\u0307")
		case 0x3A3:
			before := i > 0 && unicode.IsLetter(runes[i-1])
			after := i+1 < len(runes) && unicode.IsLetter(runes[i+1])
			if before && !after {
				b.WriteRune(0x3C2)
			} else {
				b.WriteRune(0x3C3)
			}
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// UTF16 returns the UTF-16 code units of s.
func UTF16(s string) []uint16 {
	var out []uint16
	for i := 0; i < len(s); {
		r, size := DecodeRune(s[i:])
		if r > 0xFFFF {
			r -= 0x10000
			out = append(out, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF)))
		} else {
			out = append(out, uint16(r))
		}
		i += size
	}
	return out
}

// FromUTF16 converts code units back to a (WTF-8) string.
func FromUTF16(units []uint16) string {
	var b strings.Builder
	for i := 0; i < len(units); i++ {
		u := rune(units[i])
		if u >= 0xD800 && u < 0xDC00 && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] < 0xE000 {
			b.WriteRune(0x10000 + (u-0xD800)<<10 + (rune(units[i+1]) - 0xDC00))
			i++
			continue
		}
		writeWTF8(&b, u)
	}
	return b.String()
}

// Less is JavaScript string < (UTF-16 code unit order), as Array.prototype.sort
// orders strings by default.
func Less(a, b string) bool {
	ua, ub := UTF16(a), UTF16(b)
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return ua[i] < ub[i]
		}
	}
	return len(ua) < len(ub)
}
