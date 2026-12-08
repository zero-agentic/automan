package schema

import (
	"regexp"
	"strconv"
)

var timePattern = regexp.MustCompile(`^(\d\d):(\d\d):(\d\d)(?:\.\d+)?(?:([Zz])|([+-])(\d\d):(\d\d))?$`)

// isTime reports whether value is an RFC 3339 full-time, with its time
// zone.
func isTime(value string) bool {
	matches := timePattern.FindStringSubmatch(value)
	if matches == nil {
		return false
	}
	// A time zone offset or Z is required.
	if matches[4] == "" && matches[5] == "" {
		return false
	}
	hr, _ := strconv.Atoi(matches[1])
	min, _ := strconv.Atoi(matches[2])
	sec, _ := strconv.Atoi(matches[3])
	if hr > 23 || min > 59 || sec > 60 {
		return false
	}
	tzH, _ := strconv.Atoi(matches[6])
	tzM, _ := strconv.Atoi(matches[7])
	if matches[5] != "" && (tzH > 23 || tzM > 59) {
		return false
	}
	if sec < 60 {
		return true
	}
	// A leap second is 23:59:60 UTC.
	tzSign := 1
	if matches[5] == "-" {
		tzSign = -1
	}
	totalUtcMin := hr*60 + min - tzSign*(tzH*60+tzM)
	return ((totalUtcMin%1440)+1440)%1440 == 1439
}
