package schema

import (
	"regexp"

	"golang.org/x/text/unicode/norm"
)

var (
	durationPattern = regexp.MustCompile(`^P((\d+Y(\d+M(\d+D)?)?|\d+M(\d+D)?|\d+D)(T(\d+H(\d+M(\d+S)?)?|\d+M(\d+S)?|\d+S))?|T(\d+H(\d+M(\d+S)?)?|\d+M(\d+S)?|\d+S)|\d+W)$`)
	emailPattern    = regexp.MustCompile("(?i)^(?:[a-z0-9!#$%&'*+/=?^_`{|}~-]+(?:\\.[a-z0-9!#$%&'*+/=?^_`{|}~-]+)*|\"(?:[^\"\\\\]|\\\\[\\x20-\\x7e])*\")@(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*|\\[(?:IPv6:[a-f0-9:]+|(?:25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9])(?:\\.(?:25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9])){3})\\])$")
	// A label is [\p{L}\p{N}](?:[\p{L}\p{N}-]{0,62})(?<!-), written without
	// the lookbehind RE2 lacks.
	idnEmailPattern               = regexp.MustCompile("(?i)^(?:[A-Za-z0-9!#$%&'*+/=?^_`{|}~\\x{0080}-\\x{10FFFF}-]+(?:\\.[A-Za-z0-9!#$%&'*+/=?^_`{|}~\\x{0080}-\\x{10FFFF}-]+)*|\"(?:[^\"\\\\]|\\\\.)*\")@[\\p{L}\\p{N}](?:[\\p{L}\\p{N}-]{0,61}[\\p{L}\\p{N}])?(?:\\.[\\p{L}\\p{N}](?:[\\p{L}\\p{N}-]{0,61}[\\p{L}\\p{N}])?)*$")
	ipv4Pattern                   = regexp.MustCompile(`^(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)$`)
	ipv6Pattern                   = regexp.MustCompile(`(?i)^(?:(?:(?:[0-9a-f]{1,4}:){6}|::(?:[0-9a-f]{1,4}:){5}|(?:[0-9a-f]{1,4})?::(?:[0-9a-f]{1,4}:){4}|(?:(?:[0-9a-f]{1,4}:)?[0-9a-f]{1,4})?::(?:[0-9a-f]{1,4}:){3}|(?:(?:[0-9a-f]{1,4}:){0,2}[0-9a-f]{1,4})?::(?:[0-9a-f]{1,4}:){2}|(?:(?:[0-9a-f]{1,4}:){0,3}[0-9a-f]{1,4})?::[0-9a-f]{1,4}:|(?:(?:[0-9a-f]{1,4}:){0,4}[0-9a-f]{1,4})?::)(?:[0-9a-f]{1,4}:[0-9a-f]{1,4}|(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d))|(?:(?:[0-9a-f]{1,4}:){0,5}[0-9a-f]{1,4})?::[0-9a-f]{1,4}|(?:(?:[0-9a-f]{1,4}:){0,6}[0-9a-f]{1,4})?::)$`)
	jsonPointerPattern            = regexp.MustCompile(`^(?:\/(?:[^~/]|~0|~1)*)*$`)
	jsonPointerUriFragmentPattern = regexp.MustCompile(`(?i)^#(?:\/(?:[a-z0-9_\-.!$&'()*+,;:=@]|%[0-9a-f]{2}|~0|~1)*)*$`)
	relativeJsonPointerPattern    = regexp.MustCompile(`^(?:0|[1-9][0-9]*)(?:#|(?:\/(?:[^~/]|~0|~1)*)*)$`)
	uriTemplatePattern            = regexp.MustCompile("(?i)^(?:(?:[^\\x00-\\x20\"<>%\\\\^`{|}\\x7f]|%[0-9a-f]{2})|\\{[+#./;?&=,!@|]?(?:[a-z0-9_]|%[0-9a-f]{2})+(?:\\.(?:[a-z0-9_]|%[0-9a-f]{2})+)*(?::[1-9]\\d{0,3}|\\*)?(?:,(?:[a-z0-9_]|%[0-9a-f]{2})+(?:\\.(?:[a-z0-9_]|%[0-9a-f]{2})+)*(?::[1-9]\\d{0,3}|\\*)?)*\\})*$")
	uuidPattern                   = regexp.MustCompile(`(?i)^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$`)
	invalidIriChars               = regexp.MustCompile("[\\x00-\\x20<>^`{|}\\\\]")
	ipvFutureMatch                = regexp.MustCompile(`\[[vV][0-9a-fA-F]+\.[^\]]+\]`)
	invalidIriReferenceChars      = regexp.MustCompile(`[\x00-\x20\x7F\\]`)
	malformedScheme               = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+\-.]*\/\/`)
	ipvFutureMatchMaxLength       = 2048
)

// isDuration reports whether value is an ISO 8601 duration.
func isDuration(value string) bool { return durationPattern.MatchString(value) }

// isEmail reports whether value is an email address (RFC 5322).
func isEmail(value string) bool { return emailPattern.MatchString(value) }

// isIdnEmail reports whether value is an internationalized email address
// (RFC 6531).
func isIdnEmail(value string) bool { return idnEmailPattern.MatchString(norm.NFC.String(value)) }

// isIPv4 reports whether value is an IPv4 address.
func isIPv4(value string) bool { return ipv4Pattern.MatchString(value) }

// isIPv6 reports whether value is an IPv6 address.
func isIPv6(value string) bool { return ipv6Pattern.MatchString(value) }

// isJsonPointer reports whether value is a JSON Pointer (RFC 6901).
func isJsonPointer(value string) bool { return jsonPointerPattern.MatchString(value) }

// isJsonPointerUriFragment reports whether value is a JSON Pointer as a URI
// fragment.
func isJsonPointerUriFragment(value string) bool {
	return jsonPointerUriFragmentPattern.MatchString(value)
}

// isRelativeJsonPointer reports whether value is a relative JSON Pointer.
func isRelativeJsonPointer(value string) bool {
	return relativeJsonPointerPattern.MatchString(value)
}

// isUriTemplate reports whether value is a URI template (RFC 6570).
func isUriTemplate(value string) bool { return uriTemplatePattern.MatchString(value) }

// isUuid reports whether value is a UUID.
func isUuid(value string) bool { return uuidPattern.MatchString(value) }

// isRegex reports whether value is an ECMAScript regular expression (u
// flag) that compiles.
func isRegex(value string) bool {
	_, err := ecmaRegexp(value, true)
	return err == nil
}

// invalidPercentEncoding reports a % not followed by two hex digits.
func invalidPercentEncoding(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] == '%' && (i+2 >= len(value) || !isHex(value[i+1]) || !isHex(value[i+2])) {
			return true
		}
	}
	return false
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// narrowIpvFuture puts an IPv6 loopback address ([::1]) in place of an
// IPvFuture address, which the URL parser rejects though RFC 3987 allows
// it; only below a length, as the substitution is costly on large strings.
func narrowIpvFuture(value string) string {
	if len(value) >= ipvFutureMatchMaxLength {
		return value
	}
	loc := ipvFutureMatch.FindStringIndex(value)
	if loc == nil {
		return value
	}
	return value[:loc[0]] + "[::1]" + value[loc[1]:]
}

// isIri reports whether value is an Internationalized Resource Identifier
// (RFC 3987).
func isIri(value string) bool {
	if invalidIriChars.MatchString(value) || invalidPercentEncoding(value) {
		return false
	}
	return canParseURL(narrowIpvFuture(value), "")
}

// isIriReference reports whether value is an IRI reference (RFC 3987).
func isIriReference(value string) bool {
	return !invalidIriReferenceChars.MatchString(value) && !invalidPercentEncoding(value) &&
		!malformedScheme.MatchString(value) && canParseURL(value, "http://example.com")
}

// isUrl reports whether value is a URL.
func isUrl(value string) bool { return canParseURL(value, "") }
