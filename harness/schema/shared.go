package schema

import (
	"fmt"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"weak"
)

// Regular expressions shared across all compiled schemas while one still
// uses them: tool schemas repeat a few patterns many times. The cache holds
// its values weakly and drops an entry once its Regexp is collected, so it
// keeps nothing alive.

var regexes = struct {
	sync.Mutex
	m map[string]weak.Pointer[regexp.Regexp]
}{m: map[string]weak.Pointer[regexp.Regexp]{}}

// sharedRegex is the regular expression of a pattern source, shared by
// source. Patterns are ECMAScript regular expressions with the u flag; a
// source that is invalid with it (some older schemas escape characters u
// rejects) compiles without it. They run as RE2 (ecmaRegexp): a pattern
// that needs what RE2 lacks (lookaround, backreferences) fails the compile.
func sharedRegex(source string) *regexp.Regexp {
	regexes.Lock()
	defer regexes.Unlock()
	if hit := regexes.m[source].Value(); hit != nil {
		return hit
	}
	re, err := ecmaRegexp(source, true)
	if err != nil {
		re, err = ecmaRegexp(source, false)
	}
	if err != nil {
		throw("Invalid regular expression: /%s/: %v", source, err)
	}
	regexes.m[source] = weak.Make(re)
	runtime.AddCleanup(re, dropRegex, source)
	return re
}

func dropRegex(source string) {
	regexes.Lock()
	defer regexes.Unlock()
	if regexes.m[source].Value() == nil {
		delete(regexes.m, source)
	}
}

// sharedRegexCount is the number of cached regular expressions (for tests).
func sharedRegexCount() int {
	regexes.Lock()
	defer regexes.Unlock()
	return len(regexes.m)
}

// ecmaRegexp compiles an ECMAScript pattern, with the u flag when unicode
// is set, as RE2: \uXXXX, \u{X}, \cX, \s, \S, ., [], [^] and the long names
// of \p{…} become RE2's, and what ECMAScript rejects fails (an unknown
// escape with u, Python's (?P, inline flags). What RE2 lacks stays as it
// is, and fails.
func ecmaRegexp(source string, unicode bool) (*regexp.Regexp, error) {
	var b strings.Builder
	inClass := false
	for i := 0; i < len(source); {
		c := source[i]
		switch {
		case c == '\\' && i+1 < len(source):
			n := source[i+1]
			size := ecmaEscape(&b, source[i:], inClass, unicode)
			if size == 0 {
				return nil, fmt.Errorf("invalid escape \\%c", n)
			}
			i += size
		case c == '[' && !inClass:
			switch {
			case strings.HasPrefix(source[i:], "[]"):
				b.WriteString(`[^\x00-\x{10ffff}]`)
				i += 2
			case strings.HasPrefix(source[i:], "[^]"):
				b.WriteString(`[\x00-\x{10ffff}]`)
				i += 3
			default:
				inClass = true
				b.WriteByte(c)
				i++
			}
		case c == ']' && inClass:
			inClass = false
			b.WriteByte(c)
			i++
		case c == '(' && !inClass && strings.HasPrefix(source[i:], "(?") && !ecmaGroup(source[i+2:]):
			return nil, fmt.Errorf("invalid group %s", source[i:min(i+4, len(source))])
		case c == '.' && !inClass:
			b.WriteString(`[^\n\r\x{2028}\x{2029}]`)
			i++
		default:
			b.WriteByte(c)
			i++
		}
	}
	return regexp.Compile(b.String())
}

// ecmaEscape writes the escape at the start of s as RE2 and returns the
// bytes it took, 0 for an escape ECMAScript rejects.
func ecmaEscape(b *strings.Builder, s string, inClass, unicode bool) int {
	n := s[1]
	switch n {
	case 'u':
		if r, size, ok := unicodeEscape(s, unicode); ok {
			fmt.Fprintf(b, `\x{%x}`, r)
			return size
		}
	case 'c':
		if len(s) > 2 && isASCIILetter(s[2]) {
			fmt.Fprintf(b, `\x{%x}`, s[2]%32)
			return 3
		}
	case 'x':
		if len(s) > 3 && isHex(s[2]) && isHex(s[3]) {
			b.WriteString(s[:4])
			return 4
		}
	case 's':
		if inClass {
			b.WriteString(jsSpaces)
		} else {
			b.WriteString("[" + jsSpaces + "]")
		}
		return 2
	case 'S':
		if !inClass {
			b.WriteString("[^" + jsSpaces + "]")
			return 2
		}
		b.WriteString(s[:2])
		return 2
	case 'p', 'P':
		if end := strings.IndexByte(s, '}'); unicode && len(s) > 2 && s[2] == '{' && end > 0 {
			b.WriteString(propertyEscape(n, s[3:end]))
			return end + 1
		}
	case 'd', 'D', 'w', 'W', 'b', 'B', 'f', 'n', 'r', 't', 'v', 'k', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		b.WriteString(s[:2])
		return 2
	}
	if strings.IndexByte(`^$\.*+?()[]{}|/`, n) >= 0 || n == '-' && inClass {
		b.WriteString(s[:2])
		return 2
	}
	if unicode || n >= 0x80 {
		return 0
	}
	// Without u, any other escaped character is itself.
	b.WriteString(regexp.QuoteMeta(string(n)))
	return 2
}

// ecmaGroup reports whether what follows "(?" opens a group ECMAScript
// knows: (?:, (?=, (?!, (?<=, (?<!, (?<name>, and modifiers such as (?i:.
func ecmaGroup(s string) bool {
	if s == "" {
		return false
	}
	switch s[0] {
	case ':', '=', '!', '<':
		return true
	}
	end := strings.IndexByte(s, ':')
	return end > 0 && strings.Trim(s[:end], "ims-") == ""
}

// jsSpaces are \s in ECMAScript: WhiteSpace and LineTerminator, as a class
// body.
const jsSpaces = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

func isASCIILetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// unicodeEscape reads \uXXXX (with u, a surrogate pair of two as one code
// point) or, with u, \u{X…} at the start of s: the code point and the
// bytes it took.
func unicodeEscape(s string, unicode bool) (rune, int, bool) {
	if len(s) > 3 && s[2] == '{' && unicode {
		end := strings.IndexByte(s, '}')
		if end < 4 {
			return 0, 0, false
		}
		r, err := strconv.ParseUint(s[3:end], 16, 32)
		if err != nil || r > 0x10ffff {
			return 0, 0, false
		}
		return rune(r), end + 1, true
	}
	if len(s) < 6 {
		return 0, 0, false
	}
	hi, err := strconv.ParseUint(s[2:6], 16, 32)
	if err != nil {
		return 0, 0, false
	}
	if hi >= 0xd800 && hi <= 0xdbff && len(s) >= 12 && s[6] == '\\' && s[7] == 'u' {
		if lo, err := strconv.ParseUint(s[8:12], 16, 32); err == nil && lo >= 0xdc00 && lo <= 0xdfff {
			return rune((hi-0xd800)<<10 + (lo - 0xdc00) + 0x10000), 12, true
		}
	}
	return rune(hi), 6, true
}

// propertyEscape is \p{name} (or \P) in RE2's names: General_Category's
// long names and aliases, Script= and sc=.
func propertyEscape(p byte, name string) string {
	if k, v, ok := strings.Cut(name, "="); ok {
		switch k {
		case "General_Category", "gc":
			name = v
		case "Script", "sc", "Script_Extensions", "scx":
			return `\` + string(p) + "{" + v + "}"
		}
	}
	if name == "ASCII" {
		if p == 'P' {
			return `[^\x00-\x7f]`
		}
		return `[\x00-\x7f]`
	}
	if short, ok := generalCategories[name]; ok {
		name = short
	}
	return `\` + string(p) + "{" + name + "}"
}

var generalCategories = map[string]string{
	"Letter": "L", "Uppercase_Letter": "Lu", "Lowercase_Letter": "Ll", "Titlecase_Letter": "Lt",
	"Modifier_Letter": "Lm", "Other_Letter": "Lo",
	"Mark": "M", "Combining_Mark": "M", "Nonspacing_Mark": "Mn", "Spacing_Mark": "Mc", "Enclosing_Mark": "Me",
	"Number": "N", "Decimal_Number": "Nd", "digit": "Nd", "Letter_Number": "Nl", "Other_Number": "No",
	"Punctuation": "P", "punct": "P", "Connector_Punctuation": "Pc", "Dash_Punctuation": "Pd",
	"Open_Punctuation": "Ps", "Close_Punctuation": "Pe", "Initial_Punctuation": "Pi",
	"Final_Punctuation": "Pf", "Other_Punctuation": "Po",
	"Symbol": "S", "Math_Symbol": "Sm", "Currency_Symbol": "Sc", "Modifier_Symbol": "Sk", "Other_Symbol": "So",
	"Separator": "Z", "Space_Separator": "Zs", "Line_Separator": "Zl", "Paragraph_Separator": "Zp",
	"Other": "C", "Control": "Cc", "cntrl": "Cc", "Format": "Cf", "Surrogate": "Cs", "Private_Use": "Co",
}
