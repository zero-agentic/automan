package schema

import (
	"net/netip"
	"strconv"
	"strings"
)

// canParseURL is URL.canParse(input, base) of the WHATWG URL standard, as
// far as whether it parses: a scheme (or a base for a relative reference),
// and for a special scheme a valid host and port.
func canParseURL(input, base string) bool {
	s := strings.TrimFunc(input, func(r rune) bool { return r <= 0x20 })
	s = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(s)
	scheme, rest, ok := splitScheme(s)
	if !ok {
		if base == "" {
			return false
		}
		if strings.HasPrefix(s, "//") || strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, `/\`) || strings.HasPrefix(s, `\/`) {
			return validAuthority(authorityOf(s[2:], true), true)
		}
		return true
	}
	scheme = strings.ToLower(scheme)
	if scheme == "file" {
		return true
	}
	if special[scheme] {
		return validAuthority(authorityOf(strings.TrimLeft(rest, `/\`), true), true)
	}
	if strings.HasPrefix(rest, "//") {
		return validAuthority(authorityOf(rest[2:], false), false)
	}
	return true
}

// splitScheme splits a URL at the colon after its scheme.
func splitScheme(s string) (string, string, bool) {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case isASCIILetter(c):
		case i > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'):
		case i > 0 && c == ':':
			return s[:i], s[i+1:], true
		default:
			return "", "", false
		}
	}
	return "", "", false
}

// authorityOf is the authority at the start of s: up to a path, a query or
// a fragment.
func authorityOf(s string, special bool) string {
	end := "/?#"
	if special {
		end += `\`
	}
	if i := strings.IndexAny(s, end); i >= 0 {
		return s[:i]
	}
	return s
}

func validAuthority(authority string, special bool) bool {
	if i := strings.LastIndexByte(authority, '@'); i >= 0 {
		authority = authority[i+1:]
	}
	host, port := authority, ""
	if strings.HasPrefix(host, "[") {
		end := strings.IndexByte(host, ']')
		if end < 0 {
			return false
		}
		host, port = authority[:end+1], authority[end+1:]
		if port != "" && port[0] != ':' {
			return false
		}
		port = strings.TrimPrefix(port, ":")
	} else if i := strings.LastIndexByte(host, ':'); i >= 0 {
		host, port = authority[:i], authority[i+1:]
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 0 || n > 65535 || strings.TrimLeft(port, "0123456789") != "" {
			return false
		}
	}
	if strings.HasPrefix(host, "[") {
		addr, err := netip.ParseAddr(host[1 : len(host)-1])
		return err == nil && addr.Is6() && addr.Zone() == ""
	}
	if special && host == "" {
		return false
	}
	forbidden := " #/:<>?@[\\]^|"
	if special {
		forbidden += "%"
	}
	for _, r := range host {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(forbidden, r) {
			return false
		}
	}
	return true
}
