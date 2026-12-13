package ui

import (
	"testing"
)

func TestLowerFirst(t *testing.T) {
	for in, want := range map[string]string{
		"":                                     "",
		"Sign in to Dinely":                    "sign in to Dinely",
		"A":                                    "a",
		"USB debugging is off":                 "USB debugging is off", // an acronym
		"iPhone asks to trust":                 "iPhone asks to trust",
		"42 files":                             "42 files",
		"\u00c9cole":                           "\u00e9cole",                           // Ecole with an acute accent
		"\u00c9COLE":                           "\u00c9COLE",                           // an acronym, accented
		"\u041f\u0440\u0438":                   "\u043f\u0440\u0438",                   // Russian
		"\u4f60\u63a5\u7ba1\u4e86\u624b\u673a": "\u4f60\u63a5\u7ba1\u4e86\u624b\u673a", // Chinese has no case
		"\u30c6\u30b9\u30c8":                   "\u30c6\u30b9\u30c8",                   // Japanese
		"\xff\xfe":                             "\xff\xfe",                             // not UTF-8: left alone
	} {
		if got := lowerFirst(in); got != want {
			t.Errorf("lowerFirst(%q) = %q, want %q", in, got, want)
		}
	}
}
