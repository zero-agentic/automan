package tools

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"golang.org/x/text/unicode/norm"
)

const narrowNoBreakSpace = "\u202F"

var (
	unicodeSpaces = regexp.MustCompile("[\u00A0\u2000-\u200A\u202F\u205F\u3000]")
	amPm          = regexp.MustCompile(`(?i) (AM|PM)\.`)
	windowsShell  = regexp.MustCompile(`(?i)^/(?:mnt/|cygdrive/)?([a-z])(?:/(.*))?$`)
	fileURL       = regexp.MustCompile(`^file://`)
)

// tryMacOSScreenshotPath puts a narrow no-break space before AM or PM, as
// macOS names screenshots.
func tryMacOSScreenshotPath(path string) string {
	return amPm.ReplaceAllString(path, narrowNoBreakSpace+"$1.")
}

// tryNFDVariant is path decomposed, as HFS+ stores names.
func tryNFDVariant(path string) string { return norm.NFD.String(path) }

// tryCurlyQuoteVariant has U+2019 for each apostrophe, as macOS screenshot
// names have ("Capture d’écran").
func tryCurlyQuoteVariant(path string) string { return strings.ReplaceAll(path, "'", "\u2019") }

// pathExists reports whether path exists, a symlink by its target.
func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// normalizeWindowsShellPath turns Git Bash, MSYS, Cygwin and WSL drive
// paths into Windows ones: /c/x → C:\x.
func normalizeWindowsShellPath(path string) string {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.Contains(path, `\`) {
		return path
	}
	m := windowsShell.FindStringSubmatch(path)
	if m == nil {
		return path
	}
	return strings.ToUpper(m[1]) + `:\` + strings.ReplaceAll(m[2], "/", `\`)
}

// pathInputOptions say how normalizePath treats a path the model gave.
type pathInputOptions struct {
	normalizeUnicodeSpaces bool
	stripAtPrefix          bool
}

// normalizePath expands a path as the model may write it: Unicode spaces
// become spaces, a leading @ goes, ~ is the home folder and file:// URLs
// become paths.
func normalizePath(input string, o pathInputOptions) (string, error) {
	p := input
	if o.normalizeUnicodeSpaces {
		p = unicodeSpaces.ReplaceAllString(p, " ")
	}
	if o.stripAtPrefix {
		p = strings.TrimPrefix(p, "@")
	}
	if runtime.GOOS == "windows" {
		p = normalizeWindowsShellPath(p)
	}
	if p == "~" || strings.HasPrefix(p, "~/") || runtime.GOOS == "windows" && strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if p == "~" {
			return home, nil
		}
		return filepath.Join(home, p[2:]), nil
	}
	if fileURL.MatchString(p) {
		return fileURLToPath(p)
	}
	return p, nil
}

// fileURLToPath is Node's url.fileURLToPath.
func fileURLToPath(s string) (string, error) {
	u, err := url.Parse(s)
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		if strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") || strings.Contains(strings.ToLower(u.EscapedPath()), "%5c") {
			return "", errors.New(`File URL path must not include encoded \ or / characters`)
		}
		p := strings.ReplaceAll(u.Path, "/", `\`)
		if u.Host != "" && u.Host != "localhost" {
			return `\\` + u.Host + p, nil
		}
		if len(p) < 3 || p[2] != ':' {
			return "", errors.New("File URL path must be absolute")
		}
		return p[1:], nil
	}
	if u.Host != "" && u.Host != "localhost" {
		return "", errors.New(`File URL host must be "localhost" or empty on ` + runtime.GOOS)
	}
	if strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") {
		return "", errors.New("File URL path must not include encoded / characters")
	}
	return u.Path, nil
}

// resolvePath is input, normalized, made absolute against baseDir.
func resolvePath(input, baseDir string, o pathInputOptions) (string, error) {
	p, err := normalizePath(input, o)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(p) {
		base, err := normalizePath(baseDir, pathInputOptions{})
		if err != nil {
			return "", err
		}
		p = filepath.Join(base, p)
	}
	return filepath.Abs(p)
}

// ExpandPath is path as the model may write it, expanded: see
// ResolveToCwd.
func ExpandPath(path string) (string, error) {
	return normalizePath(path, pathInputOptions{normalizeUnicodeSpaces: true, stripAtPrefix: true})
}

// ResolveToCwd is the absolute path the model means by path, with cwd as
// the folder of relative ones. A leading @ goes, Unicode spaces become
// spaces, and ~ and file:// URLs are expanded.
func ResolveToCwd(path, cwd string) (string, error) {
	return resolvePath(path, cwd, pathInputOptions{normalizeUnicodeSpaces: true, stripAtPrefix: true})
}

// ResolveReadPath is ResolveToCwd, or, when that names nothing, the first
// macOS variant of it that exists: a narrow no-break space before AM or PM,
// decomposed accents, curly apostrophes, or both of the last two.
func ResolveReadPath(path, cwd string) (string, error) {
	resolved, err := ResolveToCwd(path, cwd)
	if err != nil || pathExists(resolved) {
		return resolved, err
	}
	nfd := tryNFDVariant(resolved)
	for _, v := range []string{tryMacOSScreenshotPath(resolved), nfd, tryCurlyQuoteVariant(resolved), tryCurlyQuoteVariant(nfd)} {
		if v != resolved && pathExists(v) {
			return v, nil
		}
	}
	return resolved, nil
}
