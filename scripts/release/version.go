package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Version is a release version, MAJOR.MINOR.PATCH (semver without a
// pre-release or build part). The first release is 0.0.1.
//
// Each part is an integer without leading zeros and at most 65535, so a
// version fits a macOS bundle version (three integers) and a Windows
// version resource. 0.0.0 is not a release: development builds say
// 0.0.0-dev.
type Version struct {
	Major, Minor, Patch int
}

var versionRe = regexp.MustCompile(`^(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})$`)

// ParseVersion parses a release version, with or without the tag's "v".
func ParseVersion(s string) (Version, error) {
	m := versionRe.FindStringSubmatch(strings.TrimPrefix(s, "v"))
	if m == nil {
		return Version{}, fmt.Errorf("%q is not a release version (MAJOR.MINOR.PATCH, as 0.0.1)", s)
	}
	var parts [3]int
	for i := range parts {
		parts[i], _ = strconv.Atoi(m[i+1])
		if parts[i] > 65535 {
			return Version{}, fmt.Errorf("%q is not a release version: a Windows version part is at most 65535", s)
		}
	}
	v := Version{parts[0], parts[1], parts[2]}
	if v == (Version{}) {
		return Version{}, fmt.Errorf("%q is not a release version: the first release is 0.0.1", s)
	}
	return v, nil
}

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// Tag is the release's git tag.
func (v Version) Tag() string { return "v" + v.String() }

// Compare returns -1, 0 or 1 as a is older than, the same as or newer than b.
func Compare(a, b Version) int {
	for _, d := range [3]int{a.Major - b.Major, a.Minor - b.Minor, a.Patch - b.Patch} {
		if d < 0 {
			return -1
		}
		if d > 0 {
			return 1
		}
	}
	return 0
}

// Bumps are the parts of a version a release can raise.
const (
	BumpPatch = "patch"
	BumpMinor = "minor"
	BumpMajor = "major"
)

// Next returns the version of the next release, given the existing tags
// (as "v0.0.1"; others are ignored): the newest one with the part bump
// names raised and the parts after it zeroed. Without a release tag it
// raises 0.0.0, so the first release is 0.0.1 (0.1.0, 1.0.0).
func Next(tags []string, bump string) (Version, error) {
	var last Version
	for _, tag := range tags {
		if !strings.HasPrefix(tag, "v") {
			continue
		}
		if v, err := ParseVersion(tag); err == nil && Compare(v, last) > 0 {
			last = v
		}
	}
	switch bump {
	case BumpPatch:
		return Version{last.Major, last.Minor, last.Patch + 1}, nil
	case BumpMinor:
		return Version{last.Major, last.Minor + 1, 0}, nil
	case BumpMajor:
		return Version{last.Major + 1, 0, 0}, nil
	}
	return Version{}, fmt.Errorf("bump %q: want %s, %s or %s", bump, BumpPatch, BumpMinor, BumpMajor)
}

// shanghai is Asia/Shanghai's time. China has kept UTC+8 without daylight
// saving time since 1991, so a fixed zone gives the same dates without a
// time zone database, which Windows and slim containers lack.
var shanghai = time.FixedZone("Asia/Shanghai", 8*60*60)

// releaseDate returns the date a release made at t gets in CHANGELOG.md,
// in Asia/Shanghai (2026-12-01).
func releaseDate(t time.Time) string { return t.In(shanghai).Format(time.DateOnly) }
