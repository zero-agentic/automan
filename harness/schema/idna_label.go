package schema

import (
	"strings"
	"unicode"
)

// isASCIILabel reports whether value is an ASCII LDH label (RFC 5891
// §4.2.3.1).
func isASCIILabel(value string) bool {
	return ruleHyphenPlacement(value) && ruleNotReservedACE(value) && isASCIILDH(value)
}

// isPunyLabel reports whether value is an A-label whose U-label is valid.
func isPunyLabel(value string) bool {
	if !isAcePrefixed(value) {
		return false
	}
	body := strings.ToLower(value[4:])
	// A payload of only a hyphen, or starting with the delimiter, has no
	// basic characters before it and is malformed.
	if strings.LastIndexByte(body, '-') == 0 {
		return false
	}
	decoded, err := punycodeDecode(body)
	// RFC 5890 §2.3.2.1: a U-label holds at least one non-ASCII character.
	if err != nil || !hasNonASCII(decoded) {
		return false
	}
	return isUnicodeLabel(decoded)
}

// exceedsMaxALabelLength: an A-label (xn-- and the Punycode) must not
// exceed 63 octets (RFC 5890 §2.3.2.1).
func exceedsMaxALabelLength(value string) bool {
	return hasNonASCII(value) && len(punycodeEncode(value))+4 > 63
}

// hasInvalidHyphens: a label must not start or end with a hyphen, nor have
// hyphens in its third and fourth code points (RFC 5891 §4.2.3.2).
func hasInvalidHyphens(chars []rune) bool {
	if chars[0] == '-' || chars[len(chars)-1] == '-' {
		return true
	}
	return len(chars) >= 4 && chars[2] == '-' && chars[3] == '-'
}

// isUnicodeLabel reports whether value is a valid U-label.
func isUnicodeLabel(value string) bool {
	if exceedsMaxALabelLength(value) {
		return false
	}
	// RFC 5893: the Bidi Rule applies whenever this label is RTL.
	if hasRightToLeftCharacters(value) && !satisfiesBidiRule(value) {
		return false
	}
	chars := []rune(value)
	if hasInvalidHyphens(chars) {
		return false
	}
	// RFC 5891 §4.2.3.2: no combining mark first.
	if isCombiningMark(chars[0]) {
		return false
	}
	hasJapanese := false
	for i, r := range chars {
		prev, next := rune(-1), rune(-1)
		if i > 0 {
			prev = chars[i-1]
		}
		if i+1 < len(chars) {
			next = chars[i+1]
		}
		if isRFC5892Disallowed(r) || !isPermittedCategory(r) {
			return false
		}
		if isScriptJapanese(r) {
			hasJapanese = true
		}
		// CONTEXTO and CONTEXTJ rules.
		switch r {
		case 0x00b7: // MIDDLE DOT (Catalan)
			if prev != 'l' || next != 'l' {
				return false
			}
		case 0x0375: // Greek KERAIA
			if next <= 0 || !unicode.Is(unicode.Greek, next) {
				return false
			}
		case 0x05f3, 0x05f4: // Hebrew GERESH and GERSHAYIM
			if prev <= 0 || !unicode.Is(unicode.Hebrew, prev) {
				return false
			}
		case 0x200c: // ZWNJ, RFC 5892 Appendix A.1: rejected only after ASCII, which never satisfies its rules
			if prev <= 0 || (prev < 0x80 && !isVirama(prev)) {
				return false
			}
		case 0x200d: // ZWJ, RFC 5892 Appendix A.2
			if prev <= 0 || !isVirama(prev) {
				return false
			}
		}
	}
	// RFC 5892 Appendix A.7: KATAKANA MIDDLE DOT needs Japanese.
	return !strings.ContainsRune(value, 0x30fb) || hasJapanese
}
