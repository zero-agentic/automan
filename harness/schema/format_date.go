package schema

import (
	"regexp"
	"strconv"
)

var (
	days        = []int{0, 31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
	datePattern = regexp.MustCompile(`^(\d\d\d\d)-(\d\d)-(\d\d)$`)
)

func isLeapYear(year int) bool {
	return year%4 == 0 && (year%100 != 0 || year%400 == 0)
}

// isDate reports whether value is an RFC 3339 full-date: 2020-12-12.
func isDate(value string) bool {
	matches := datePattern.FindStringSubmatch(value)
	if matches == nil {
		return false
	}
	year, _ := strconv.Atoi(matches[1])
	month, _ := strconv.Atoi(matches[2])
	day, _ := strconv.Atoi(matches[3])
	if month < 1 || month > 12 || day < 1 {
		return false
	}
	if month == 2 && isLeapYear(year) {
		return day <= 29
	}
	return day <= days[month]
}
