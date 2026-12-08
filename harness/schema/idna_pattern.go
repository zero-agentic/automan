package schema

import (
	"strings"
	"unicode"
)

// The character classes of IDNA labels (RFC 5891, RFC 5892, RFC 5893).

// ruleHyphenPlacement: no hyphen first or last, and no line terminator.
func ruleHyphenPlacement(value string) bool {
	return !strings.HasPrefix(value, "-") && !strings.HasSuffix(value, "-") && !strings.ContainsAny(value, "\n\r\u2028\u2029")
}

// ruleNotReservedACE: no hyphens in the third and fourth places.
func ruleNotReservedACE(value string) bool {
	r := []rune(value)
	return len(r) < 4 || r[2] != '-' || r[3] != '-'
}

func isASCIILDH(value string) bool {
	for i := 0; i < len(value); i++ {
		c := value[i]
		if !isASCIILetter(c) && !(c >= '0' && c <= '9') && c != '-' {
			return false
		}
	}
	return true
}

func hasNonASCII(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] >= 0x80 {
			return true
		}
	}
	return false
}

func isArabicIndicDigit(r rune) bool { return r >= 0x0660 && r <= 0x0669 }

func isExtArabicIndicDigit(r rune) bool { return r >= 0x06f0 && r <= 0x06f9 }

func isCommonSeparator(r rune) bool { return r == '.' || r == ',' || r == ':' || r == '/' }

func isEuropeanSeparator(r rune) bool { return r == '-' || r == '+' }

func isCombiningMark(r rune) bool { return unicode.In(r, unicode.Mn, unicode.Mc, unicode.Me) }

func isScriptJapanese(r rune) bool {
	return unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Han)
}

func isScriptArabicLetter(r rune) bool {
	return unicode.In(r, unicode.Arabic, unicode.Syriac, unicode.Thaana, unicode.Mandaic)
}

func isVirama(r rune) bool {
	switch r {
	case 0x094d, 0x09cd, 0x0a4d, 0x0acd, 0x0b4d, 0x0bcd, 0x0c4d, 0x0ccd, 0x0d3b, 0x0d3c, 0x0d4d, 0x0dca, 0x1b44,
		0x1baa, 0x1bab, 0xa9c0, 0x11046, 0x1107f, 0x110b9, 0x11133, 0x11134, 0x111c0, 0x11235, 0x1134d, 0x11442,
		0x114c2, 0x115bf, 0x1163f, 0x116b6, 0x11c3f, 0x11d44, 0x11d45:
		return true
	}
	return false
}

func isRFC5892Disallowed(r rune) bool {
	switch r {
	case 0x0640, 0x07fa, 0x302e, 0x302f, 0x3031, 0x3032, 0x3033, 0x3034, 0x3035, 0x303b:
		return true
	}
	return false
}

func isContextOException(r rune) bool {
	switch r {
	case 0x00b7, 0x0375, 0x05f3, 0x05f4, 0x200c, 0x200d, 0x30fb:
		return true
	}
	return false
}

func isPValidException(r rune) bool {
	switch r {
	case 0x00df, 0x03c2, 0x06fd, 0x06fe, 0x0f0b, 0x3007:
		return true
	}
	return false
}

func isEuropeanNumber(r rune) bool { return r >= '0' && r <= '9' || isExtArabicIndicDigit(r) }

func isPermittedCategory(r rune) bool {
	return unicode.IsLetter(r) || isEuropeanSeparator(r) || isCommonSeparator(r) || unicode.Is(unicode.Nd, r) ||
		unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || isContextOException(r) || isPValidException(r)
}
