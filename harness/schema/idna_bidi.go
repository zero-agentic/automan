package schema

import (
	"strings"
	"unicode"
)

// hasBidiChars reports whether a label, decoded when it is Punycode, is an
// RTL label (RFC 5893 §1.4).
func hasBidiChars(value string) bool {
	if isAcePrefixed(value) {
		decoded, err := punycodeDecode(strings.ToLower(value[4:]))
		return err == nil && hasRightToLeftCharacters(decoded)
	}
	return hasRightToLeftCharacters(value)
}

func bidiClass(r rune) string {
	switch {
	case isEuropeanNumber(r):
		return "EN"
	case isArabicIndicDigit(r):
		return "AN"
	case unicode.Is(unicode.Mn, r):
		return "NSM"
	case unicode.Is(unicode.Hebrew, r):
		return "R"
	case isScriptArabicLetter(r):
		return "AL"
	case unicode.IsLetter(r):
		return "L"
	}
	return "ON"
}

// hasRightToLeftCharacters: an RTL label holds at least one character of
// type R, AL or AN (RFC 5893 §1.4).
func hasRightToLeftCharacters(value string) bool {
	for _, r := range value {
		switch bidiClass(r) {
		case "R", "AL", "AN":
			return true
		}
	}
	return false
}

var (
	rtlAllowed = map[string]bool{"R": true, "AL": true, "AN": true, "EN": true, "ES": true, "CS": true, "ET": true, "ON": true, "BN": true, "NSM": true}
	ltrAllowed = map[string]bool{"L": true, "EN": true, "ES": true, "CS": true, "ET": true, "ON": true, "BN": true, "NSM": true}
)

// satisfiesBidiRule is RFC 5893's Bidi Rule, as far as TypeBox checks it.
func satisfiesBidiRule(value string) bool {
	isRtl := false
	allowed := ltrAllowed
	sawEN, sawAN := false, false
	first := true
	for _, r := range value {
		class := bidiClass(r)
		if first {
			// The first character is L, R or AL.
			if class != "L" && class != "R" && class != "AL" {
				return false
			}
			isRtl = class == "R" || class == "AL"
			if isRtl {
				allowed = rtlAllowed
			}
			first = false
		}
		if !allowed[class] {
			return false
		}
		switch class {
		case "EN":
			sawEN = true
		case "AN":
			sawAN = true
		}
	}
	return !(isRtl && sawEN && sawAN)
}
