package schema

import (
	"strings"
	"unicode/utf16"

	"golang.org/x/text/unicode/norm"
)

// isHostname reports whether value is a hostname (RFC 1123, RFC 5891,
// RFC 5892).
func isHostname(value string) bool {
	if len(value) == 0 || utf16Len(value) > 253 {
		return false
	}
	if value[len(value)-1] == '.' {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if !isValidLabelLength(label) || !(isPunyLabel(label) || isASCIILabel(label)) {
			return false
		}
	}
	return true
}

// isIdnHostname reports whether value is an internationalized hostname
// (RFC 3490, RFC 5891, RFC 5892, RFC 5893).
func isIdnHostname(value string) bool {
	if len(value) == 0 || strings.Contains(value, " ") {
		return false
	}
	normalized := normalizeHostname(value)
	if utf16Len(normalized) > 253 {
		return false
	}
	labels := strings.Split(normalized, ".")
	hasBidi := false
	for _, label := range labels {
		if hasBidiChars(label) {
			hasBidi = true
		}
	}
	for _, label := range labels {
		if !isValidLabelLength(label) || !(isPunyLabel(label) || isUnicodeLabel(label)) {
			return false
		}
		if hasBidi && !satisfiesBidiRule(label) {
			return false
		}
	}
	return true
}

func isValidLabelLength(value string) bool {
	n := utf16Len(value)
	return n > 0 && n <= 63
}

// normalizeHostname normalizes a hostname for label validation: fullwidth
// code points become their ASCII equivalent ('ａ' U+FF41 is 'a'), then NFC,
// then code points IDNA mapping ignores go and full stop variants become '.'.
func normalizeHostname(value string) string {
	value = strings.Map(func(r rune) rune {
		if r >= 0xff01 && r <= 0xff5e {
			return r - 0xfee0
		}
		return r
	}, value)
	return strings.Map(func(r rune) rune {
		switch {
		case r == 0x00ad || r == 0x034f || r >= 0x180b && r <= 0x180d || r == 0x200b ||
			r >= 0xfe00 && r <= 0xfe0f || r >= 0xe0100 && r <= 0xe01ef:
			return -1
		case r == 0x3002 || r == 0xff0e || r == 0xff61:
			return '.'
		}
		return r
	}, norm.NFC.String(value))
}

// utf16Len is the length of s in UTF-16 code units, JavaScript's length.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}
