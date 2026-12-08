package schema

import "regexp"

var dateTimeSeparator = regexp.MustCompile(`(?i)T`)

// isDateTime reports whether value is an RFC 3339 date-time:
// 2020-12-12T20:20:40+00:00.
func isDateTime(value string) bool {
	dateTime := dateTimeSeparator.Split(value, -1)
	return len(dateTime) == 2 && isDate(dateTime[0]) && isTime(dateTime[1])
}
