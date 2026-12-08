package tools

import (
	"reflect"
	"slices"
	"testing"
)

// diffCases hold the results of jsdiff 8.0.4 for the same inputs.
var diffCases = []struct {
	name           string
	oldStr, newStr string
	context        int
	changes        []change
	hunks          []hunk
	patch          string
}{
	{
		name:    "both empty",
		oldStr:  "",
		newStr:  "",
		context: 4,
		patch:   "--- f.txt\n+++ f.txt\n",
	},
	{
		name:    "empty old",
		oldStr:  "",
		newStr:  "a\nb\n",
		context: 4,
		changes: []change{
			{value: "a\nb\n", count: 2, added: true},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 0, newStart: 1, newLines: 2, lines: []string{
				"+a",
				"+b",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -0,0 +1,2 @@\n" +
			"+a\n" +
			"+b\n",
	},
	{
		name:    "empty new",
		oldStr:  "a\nb\n",
		newStr:  "",
		context: 4,
		changes: []change{
			{value: "a\nb\n", count: 2, removed: true},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 2, newStart: 1, newLines: 0, lines: []string{
				"-a",
				"-b",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,2 +0,0 @@\n" +
			"-a\n" +
			"-b\n",
	},
	{
		name:    "no change",
		oldStr:  "a\nb\nc\n",
		newStr:  "a\nb\nc\n",
		context: 4,
		changes: []change{
			{value: "a\nb\nc\n", count: 3},
		},
		patch: "--- f.txt\n+++ f.txt\n",
	},
	{
		name:    "no change without final newline",
		oldStr:  "a\nb",
		newStr:  "a\nb",
		context: 4,
		changes: []change{
			{value: "a\nb", count: 2},
		},
		patch: "--- f.txt\n+++ f.txt\n",
	},
	{
		name:    "old lacks final newline",
		oldStr:  "a\nb",
		newStr:  "a\nb\n",
		context: 4,
		changes: []change{
			{value: "a\n", count: 1},
			{value: "b", count: 1, removed: true},
			{value: "b\n", count: 1, added: true},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 2, newStart: 1, newLines: 2, lines: []string{
				" a",
				"-b",
				"\\ No newline at end of file",
				"+b",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,2 +1,2 @@\n" +
			" a\n" +
			"-b\n" +
			"\\ No newline at end of file\n" +
			"+b\n",
	},
	{
		name:    "new lacks final newline",
		oldStr:  "a\nb\n",
		newStr:  "a\nb",
		context: 4,
		changes: []change{
			{value: "a\n", count: 1},
			{value: "b\n", count: 1, removed: true},
			{value: "b", count: 1, added: true},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 2, newStart: 1, newLines: 2, lines: []string{
				" a",
				"-b",
				"+b",
				"\\ No newline at end of file",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,2 +1,2 @@\n" +
			" a\n" +
			"-b\n" +
			"+b\n" +
			"\\ No newline at end of file\n",
	},
	{
		name:    "both lack final newline, last line changed",
		oldStr:  "a\nb",
		newStr:  "a\nc",
		context: 4,
		changes: []change{
			{value: "a\n", count: 1},
			{value: "b", count: 1, removed: true},
			{value: "c", count: 1, added: true},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 2, newStart: 1, newLines: 2, lines: []string{
				" a",
				"-b",
				"\\ No newline at end of file",
				"+c",
				"\\ No newline at end of file",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,2 +1,2 @@\n" +
			" a\n" +
			"-b\n" +
			"\\ No newline at end of file\n" +
			"+c\n" +
			"\\ No newline at end of file\n",
	},
	{
		name:    "empty old, new lacks final newline",
		oldStr:  "",
		newStr:  "x",
		context: 4,
		changes: []change{
			{value: "x", count: 1, added: true},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 0, newStart: 1, newLines: 1, lines: []string{
				"+x",
				"\\ No newline at end of file",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -0,0 +1,1 @@\n" +
			"+x\n" +
			"\\ No newline at end of file\n",
	},
	{
		name:    "crlf line changed",
		oldStr:  "a\r\nb\r\nc\r\n",
		newStr:  "a\r\nB\r\nc\r\n",
		context: 4,
		changes: []change{
			{value: "a\r\n", count: 1},
			{value: "b\r\n", count: 1, removed: true},
			{value: "B\r\n", count: 1, added: true},
			{value: "c\r\n", count: 1},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 3, newStart: 1, newLines: 3, lines: []string{
				" a\r",
				"-b\r",
				"+B\r",
				" c\r",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,3 +1,3 @@\n" +
			" a\r\n" +
			"-b\r\n" +
			"+B\r\n" +
			" c\r\n",
	},
	{
		name:    "crlf against lf",
		oldStr:  "a\r\nb\r\n",
		newStr:  "a\nb\n",
		context: 4,
		changes: []change{
			{value: "a\r\nb\r\n", count: 2, removed: true},
			{value: "a\nb\n", count: 2, added: true},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 2, newStart: 1, newLines: 2, lines: []string{
				"-a\r",
				"-b\r",
				"+a",
				"+b",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,2 +1,2 @@\n" +
			"-a\r\n" +
			"-b\r\n" +
			"+a\n" +
			"+b\n",
	},
	{
		name:   "insert at start",
		oldStr: "b\nc\nd\n",
		newStr: "a\n" +
			"b\n" +
			"c\n" +
			"d\n",
		context: 4,
		changes: []change{
			{value: "a\n", count: 1, added: true},
			{value: "b\nc\nd\n", count: 3},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 3, newStart: 1, newLines: 4, lines: []string{
				"+a",
				" b",
				" c",
				" d",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,3 +1,4 @@\n" +
			"+a\n" +
			" b\n" +
			" c\n" +
			" d\n",
	},
	{
		name:   "insert at end",
		oldStr: "a\nb\nc\n",
		newStr: "a\n" +
			"b\n" +
			"c\n" +
			"d\n",
		context: 4,
		changes: []change{
			{value: "a\nb\nc\n", count: 3},
			{value: "d\n", count: 1, added: true},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 3, newStart: 1, newLines: 4, lines: []string{
				" a",
				" b",
				" c",
				"+d",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,3 +1,4 @@\n" +
			" a\n" +
			" b\n" +
			" c\n" +
			"+d\n",
	},
	{
		name: "delete in middle",
		oldStr: "a\n" +
			"b\n" +
			"c\n" +
			"d\n" +
			"e\n",
		newStr: "a\n" +
			"b\n" +
			"d\n" +
			"e\n",
		context: 4,
		changes: []change{
			{value: "a\nb\n", count: 2},
			{value: "c\n", count: 1, removed: true},
			{value: "d\ne\n", count: 2},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 5, newStart: 1, newLines: 4, lines: []string{
				" a",
				" b",
				"-c",
				" d",
				" e",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,5 +1,4 @@\n" +
			" a\n" +
			" b\n" +
			"-c\n" +
			" d\n" +
			" e\n",
	},
	{
		name: "replace in middle",
		oldStr: "1\n" +
			"2\n" +
			"3\n" +
			"4\n" +
			"5\n" +
			"6\n" +
			"7\n" +
			"8\n" +
			"9\n" +
			"10\n" +
			"11\n",
		newStr: "1\n" +
			"2\n" +
			"3\n" +
			"4\n" +
			"5\n" +
			"six\n" +
			"7\n" +
			"8\n" +
			"9\n" +
			"10\n" +
			"11\n",
		context: 4,
		changes: []change{
			{value: "1\n2\n3\n4\n5\n", count: 5},
			{value: "6\n", count: 1, removed: true},
			{value: "six\n", count: 1, added: true},
			{value: "7\n8\n9\n10\n11\n", count: 5},
		},
		hunks: []hunk{
			{oldStart: 2, oldLines: 9, newStart: 2, newLines: 9, lines: []string{
				" 2",
				" 3",
				" 4",
				" 5",
				"-6",
				"+six",
				" 7",
				" 8",
				" 9",
				" 10",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -2,9 +2,9 @@\n" +
			" 2\n" +
			" 3\n" +
			" 4\n" +
			" 5\n" +
			"-6\n" +
			"+six\n" +
			" 7\n" +
			" 8\n" +
			" 9\n" +
			" 10\n",
	},
	{
		name: "two changes merged at context 4",
		oldStr: "1\n" +
			"2\n" +
			"3\n" +
			"4\n" +
			"5\n" +
			"6\n" +
			"7\n" +
			"8\n" +
			"9\n" +
			"10\n" +
			"11\n" +
			"12\n" +
			"13\n" +
			"14\n",
		newStr: "1\n" +
			"2\n" +
			"x\n" +
			"4\n" +
			"5\n" +
			"6\n" +
			"7\n" +
			"8\n" +
			"9\n" +
			"10\n" +
			"y\n" +
			"12\n" +
			"13\n" +
			"14\n",
		context: 4,
		changes: []change{
			{value: "1\n2\n", count: 2},
			{value: "3\n", count: 1, removed: true},
			{value: "x\n", count: 1, added: true},
			{value: "4\n5\n6\n7\n8\n9\n10\n", count: 7},
			{value: "11\n", count: 1, removed: true},
			{value: "y\n", count: 1, added: true},
			{value: "12\n13\n14\n", count: 3},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 14, newStart: 1, newLines: 14, lines: []string{
				" 1",
				" 2",
				"-3",
				"+x",
				" 4",
				" 5",
				" 6",
				" 7",
				" 8",
				" 9",
				" 10",
				"-11",
				"+y",
				" 12",
				" 13",
				" 14",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,14 +1,14 @@\n" +
			" 1\n" +
			" 2\n" +
			"-3\n" +
			"+x\n" +
			" 4\n" +
			" 5\n" +
			" 6\n" +
			" 7\n" +
			" 8\n" +
			" 9\n" +
			" 10\n" +
			"-11\n" +
			"+y\n" +
			" 12\n" +
			" 13\n" +
			" 14\n",
	},
	{
		name: "two changes not merged at context 4",
		oldStr: "1\n" +
			"2\n" +
			"3\n" +
			"4\n" +
			"5\n" +
			"6\n" +
			"7\n" +
			"8\n" +
			"9\n" +
			"10\n" +
			"11\n" +
			"12\n" +
			"13\n" +
			"14\n" +
			"15\n" +
			"16\n" +
			"17\n" +
			"18\n" +
			"19\n" +
			"20\n",
		newStr: "1\n" +
			"x\n" +
			"3\n" +
			"4\n" +
			"5\n" +
			"6\n" +
			"7\n" +
			"8\n" +
			"9\n" +
			"10\n" +
			"11\n" +
			"12\n" +
			"13\n" +
			"14\n" +
			"15\n" +
			"16\n" +
			"17\n" +
			"18\n" +
			"y\n" +
			"20\n",
		context: 4,
		changes: []change{
			{value: "1\n", count: 1},
			{value: "2\n", count: 1, removed: true},
			{value: "x\n", count: 1, added: true},
			{value: "3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n15\n16\n17\n18\n", count: 16},
			{value: "19\n", count: 1, removed: true},
			{value: "y\n", count: 1, added: true},
			{value: "20\n", count: 1},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 6, newStart: 1, newLines: 6, lines: []string{
				" 1",
				"-2",
				"+x",
				" 3",
				" 4",
				" 5",
				" 6",
			}},
			{oldStart: 15, oldLines: 6, newStart: 15, newLines: 6, lines: []string{
				" 15",
				" 16",
				" 17",
				" 18",
				"-19",
				"+y",
				" 20",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,6 +1,6 @@\n" +
			" 1\n" +
			"-2\n" +
			"+x\n" +
			" 3\n" +
			" 4\n" +
			" 5\n" +
			" 6\n" +
			"@@ -15,6 +15,6 @@\n" +
			" 15\n" +
			" 16\n" +
			" 17\n" +
			" 18\n" +
			"-19\n" +
			"+y\n" +
			" 20\n",
	},
	{
		name: "two changes at context 0",
		oldStr: "1\n" +
			"2\n" +
			"3\n" +
			"4\n" +
			"5\n" +
			"6\n",
		newStr: "1\n" +
			"x\n" +
			"3\n" +
			"4\n" +
			"y\n" +
			"6\n",
		context: 0,
		changes: []change{
			{value: "1\n", count: 1},
			{value: "2\n", count: 1, removed: true},
			{value: "x\n", count: 1, added: true},
			{value: "3\n4\n", count: 2},
			{value: "5\n", count: 1, removed: true},
			{value: "y\n", count: 1, added: true},
			{value: "6\n", count: 1},
		},
		hunks: []hunk{
			{oldStart: 2, oldLines: 1, newStart: 2, newLines: 1, lines: []string{
				"-2",
				"+x",
			}},
			{oldStart: 5, oldLines: 1, newStart: 5, newLines: 1, lines: []string{
				"-5",
				"+y",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -2,1 +2,1 @@\n" +
			"-2\n" +
			"+x\n" +
			"@@ -5,1 +5,1 @@\n" +
			"-5\n" +
			"+y\n",
	},
	{
		name:   "insertion at context 0",
		oldStr: "1\n2\n3\n",
		newStr: "1\n" +
			"2\n" +
			"new\n" +
			"3\n",
		context: 0,
		changes: []change{
			{value: "1\n2\n", count: 2},
			{value: "new\n", count: 1, added: true},
			{value: "3\n", count: 1},
		},
		hunks: []hunk{
			{oldStart: 3, oldLines: 0, newStart: 3, newLines: 1, lines: []string{
				"+new",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -2,0 +3,1 @@\n" +
			"+new\n",
	},
	{
		name:    "deletion at context 0",
		oldStr:  "1\n2\n3\n",
		newStr:  "1\n3\n",
		context: 0,
		changes: []change{
			{value: "1\n", count: 1},
			{value: "2\n", count: 1, removed: true},
			{value: "3\n", count: 1},
		},
		hunks: []hunk{
			{oldStart: 2, oldLines: 1, newStart: 2, newLines: 0, lines: []string{
				"-2",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -2,1 +1,0 @@\n" +
			"-2\n",
	},
	{
		name: "changes two apart at context 1",
		oldStr: "1\n" +
			"2\n" +
			"3\n" +
			"4\n" +
			"5\n" +
			"6\n" +
			"7\n",
		newStr: "1\n" +
			"x\n" +
			"3\n" +
			"4\n" +
			"y\n" +
			"6\n" +
			"7\n",
		context: 1,
		changes: []change{
			{value: "1\n", count: 1},
			{value: "2\n", count: 1, removed: true},
			{value: "x\n", count: 1, added: true},
			{value: "3\n4\n", count: 2},
			{value: "5\n", count: 1, removed: true},
			{value: "y\n", count: 1, added: true},
			{value: "6\n7\n", count: 2},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 6, newStart: 1, newLines: 6, lines: []string{
				" 1",
				"-2",
				"+x",
				" 3",
				" 4",
				"-5",
				"+y",
				" 6",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,6 +1,6 @@\n" +
			" 1\n" +
			"-2\n" +
			"+x\n" +
			" 3\n" +
			" 4\n" +
			"-5\n" +
			"+y\n" +
			" 6\n",
	},
	{
		name: "changes three apart at context 1",
		oldStr: "1\n" +
			"2\n" +
			"3\n" +
			"4\n" +
			"5\n" +
			"6\n" +
			"7\n" +
			"8\n",
		newStr: "1\n" +
			"x\n" +
			"3\n" +
			"4\n" +
			"5\n" +
			"y\n" +
			"7\n" +
			"8\n",
		context: 1,
		changes: []change{
			{value: "1\n", count: 1},
			{value: "2\n", count: 1, removed: true},
			{value: "x\n", count: 1, added: true},
			{value: "3\n4\n5\n", count: 3},
			{value: "6\n", count: 1, removed: true},
			{value: "y\n", count: 1, added: true},
			{value: "7\n8\n", count: 2},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 3, newStart: 1, newLines: 3, lines: []string{
				" 1",
				"-2",
				"+x",
				" 3",
			}},
			{oldStart: 5, oldLines: 3, newStart: 5, newLines: 3, lines: []string{
				" 5",
				"-6",
				"+y",
				" 7",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,3 +1,3 @@\n" +
			" 1\n" +
			"-2\n" +
			"+x\n" +
			" 3\n" +
			"@@ -5,3 +5,3 @@\n" +
			" 5\n" +
			"-6\n" +
			"+y\n" +
			" 7\n",
	},
	{
		name: "repeated lines",
		oldStr: "a\n" +
			"b\n" +
			"a\n" +
			"b\n" +
			"a\n",
		newStr: "b\n" +
			"a\n" +
			"b\n" +
			"a\n" +
			"b\n",
		context: 4,
		changes: []change{
			{value: "a\n", count: 1, removed: true},
			{value: "b\na\nb\na\n", count: 4},
			{value: "b\n", count: 1, added: true},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 5, newStart: 1, newLines: 5, lines: []string{
				"-a",
				" b",
				" a",
				" b",
				" a",
				"+b",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,5 +1,5 @@\n" +
			"-a\n" +
			" b\n" +
			" a\n" +
			" b\n" +
			" a\n" +
			"+b\n",
	},
	{
		name: "repeated blank lines",
		oldStr: "x\n" +
			"\n" +
			"\n" +
			"y\n" +
			"\n" +
			"z\n",
		newStr: "x\n" +
			"\n" +
			"y\n" +
			"\n" +
			"\n" +
			"\n" +
			"z\n",
		context: 4,
		changes: []change{
			{value: "x\n\n", count: 2},
			{value: "\n", count: 1, removed: true},
			{value: "y\n\n", count: 2},
			{value: "\n\n", count: 2, added: true},
			{value: "z\n", count: 1},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 6, newStart: 1, newLines: 7, lines: []string{
				" x",
				" ",
				"-",
				" y",
				" ",
				"+",
				"+",
				" z",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,6 +1,7 @@\n" +
			" x\n" +
			" \n" +
			"-\n" +
			" y\n" +
			" \n" +
			"+\n" +
			"+\n" +
			" z\n",
	},
	{
		name:   "unicode lines",
		oldStr: "héllo\n日本語\n😀 emoji\n",
		newStr: "héllo\n" +
			"日本\n" +
			"😀 emoji\n" +
			"ünïcode\n",
		context: 4,
		changes: []change{
			{value: "héllo\n", count: 1},
			{value: "日本語\n", count: 1, removed: true},
			{value: "日本\n", count: 1, added: true},
			{value: "😀 emoji\n", count: 1},
			{value: "ünïcode\n", count: 1, added: true},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 3, newStart: 1, newLines: 4, lines: []string{
				" héllo",
				"-日本語",
				"+日本",
				" 😀 emoji",
				"+ünïcode",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,3 +1,4 @@\n" +
			" héllo\n" +
			"-日本語\n" +
			"+日本\n" +
			" 😀 emoji\n" +
			"+ünïcode\n",
	},
	{
		name: "larger file at context 4",
		oldStr: "line 1\n" +
			"line 2\n" +
			"line 3\n" +
			"line 4\n" +
			"line 5\n" +
			"line 6\n" +
			"line 7\n" +
			"line 8\n" +
			"line 9\n" +
			"line 10\n" +
			"line 11\n" +
			"line 12\n" +
			"line 13\n" +
			"line 14\n" +
			"line 15\n" +
			"line 16\n" +
			"line 17\n" +
			"line 18\n" +
			"line 19\n" +
			"line 20\n" +
			"line 21\n" +
			"line 22\n" +
			"line 23\n" +
			"line 24\n" +
			"line 25\n" +
			"line 26\n" +
			"line 27\n" +
			"line 28\n" +
			"line 29\n" +
			"line 30\n",
		newStr: "line 1\n" +
			"line 2\n" +
			"line 3 changed\n" +
			"line 4\n" +
			"line 5\n" +
			"line 6\n" +
			"line 7\n" +
			"line 8\n" +
			"line 9\n" +
			"line 10\n" +
			"line 13\n" +
			"line 14\n" +
			"line 15\n" +
			"line 16\n" +
			"line 17\n" +
			"line 18\n" +
			"line 19\n" +
			"line 20\n" +
			"line 21\n" +
			"line 22\n" +
			"inserted a\n" +
			"inserted b\n" +
			"line 23\n" +
			"line 24\n" +
			"line 25\n" +
			"line 26\n" +
			"line 27 changed\n" +
			"line 28\n" +
			"line 29\n" +
			"last line changed\n",
		context: 4,
		changes: []change{
			{value: "line 1\nline 2\n", count: 2},
			{value: "line 3\n", count: 1, removed: true},
			{value: "line 3 changed\n", count: 1, added: true},
			{value: "line 4\nline 5\nline 6\nline 7\nline 8\nline 9\nline 10\n", count: 7},
			{value: "line 11\nline 12\n", count: 2, removed: true},
			{value: "line 13\nline 14\nline 15\nline 16\nline 17\nline 18\nline 19\nline 20\nline 21\nline 22\n", count: 10},
			{value: "inserted a\ninserted b\n", count: 2, added: true},
			{value: "line 23\nline 24\nline 25\nline 26\n", count: 4},
			{value: "line 27\n", count: 1, removed: true},
			{value: "line 27 changed\n", count: 1, added: true},
			{value: "line 28\nline 29\n", count: 2},
			{value: "line 30\n", count: 1, removed: true},
			{value: "last line changed\n", count: 1, added: true},
		},
		hunks: []hunk{
			{oldStart: 1, oldLines: 16, newStart: 1, newLines: 14, lines: []string{
				" line 1",
				" line 2",
				"-line 3",
				"+line 3 changed",
				" line 4",
				" line 5",
				" line 6",
				" line 7",
				" line 8",
				" line 9",
				" line 10",
				"-line 11",
				"-line 12",
				" line 13",
				" line 14",
				" line 15",
				" line 16",
			}},
			{oldStart: 19, oldLines: 12, newStart: 17, newLines: 14, lines: []string{
				" line 19",
				" line 20",
				" line 21",
				" line 22",
				"+inserted a",
				"+inserted b",
				" line 23",
				" line 24",
				" line 25",
				" line 26",
				"-line 27",
				"+line 27 changed",
				" line 28",
				" line 29",
				"-line 30",
				"+last line changed",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -1,16 +1,14 @@\n" +
			" line 1\n" +
			" line 2\n" +
			"-line 3\n" +
			"+line 3 changed\n" +
			" line 4\n" +
			" line 5\n" +
			" line 6\n" +
			" line 7\n" +
			" line 8\n" +
			" line 9\n" +
			" line 10\n" +
			"-line 11\n" +
			"-line 12\n" +
			" line 13\n" +
			" line 14\n" +
			" line 15\n" +
			" line 16\n" +
			"@@ -19,12 +17,14 @@\n" +
			" line 19\n" +
			" line 20\n" +
			" line 21\n" +
			" line 22\n" +
			"+inserted a\n" +
			"+inserted b\n" +
			" line 23\n" +
			" line 24\n" +
			" line 25\n" +
			" line 26\n" +
			"-line 27\n" +
			"+line 27 changed\n" +
			" line 28\n" +
			" line 29\n" +
			"-line 30\n" +
			"+last line changed\n",
	},
	{
		name: "larger file at context 1",
		oldStr: "line 1\n" +
			"line 2\n" +
			"line 3\n" +
			"line 4\n" +
			"line 5\n" +
			"line 6\n" +
			"line 7\n" +
			"line 8\n" +
			"line 9\n" +
			"line 10\n" +
			"line 11\n" +
			"line 12\n" +
			"line 13\n" +
			"line 14\n" +
			"line 15\n" +
			"line 16\n" +
			"line 17\n" +
			"line 18\n" +
			"line 19\n" +
			"line 20\n" +
			"line 21\n" +
			"line 22\n" +
			"line 23\n" +
			"line 24\n" +
			"line 25\n" +
			"line 26\n" +
			"line 27\n" +
			"line 28\n" +
			"line 29\n" +
			"line 30\n",
		newStr: "line 1\n" +
			"line 2\n" +
			"line 3 changed\n" +
			"line 4\n" +
			"line 5\n" +
			"line 6\n" +
			"line 7\n" +
			"line 8\n" +
			"line 9\n" +
			"line 10\n" +
			"line 13\n" +
			"line 14\n" +
			"line 15\n" +
			"line 16\n" +
			"line 17\n" +
			"line 18\n" +
			"line 19\n" +
			"line 20\n" +
			"line 21\n" +
			"line 22\n" +
			"inserted a\n" +
			"inserted b\n" +
			"line 23\n" +
			"line 24\n" +
			"line 25\n" +
			"line 26\n" +
			"line 27 changed\n" +
			"line 28\n" +
			"line 29\n" +
			"last line changed\n",
		context: 1,
		changes: []change{
			{value: "line 1\nline 2\n", count: 2},
			{value: "line 3\n", count: 1, removed: true},
			{value: "line 3 changed\n", count: 1, added: true},
			{value: "line 4\nline 5\nline 6\nline 7\nline 8\nline 9\nline 10\n", count: 7},
			{value: "line 11\nline 12\n", count: 2, removed: true},
			{value: "line 13\nline 14\nline 15\nline 16\nline 17\nline 18\nline 19\nline 20\nline 21\nline 22\n", count: 10},
			{value: "inserted a\ninserted b\n", count: 2, added: true},
			{value: "line 23\nline 24\nline 25\nline 26\n", count: 4},
			{value: "line 27\n", count: 1, removed: true},
			{value: "line 27 changed\n", count: 1, added: true},
			{value: "line 28\nline 29\n", count: 2},
			{value: "line 30\n", count: 1, removed: true},
			{value: "last line changed\n", count: 1, added: true},
		},
		hunks: []hunk{
			{oldStart: 2, oldLines: 3, newStart: 2, newLines: 3, lines: []string{
				" line 2",
				"-line 3",
				"+line 3 changed",
				" line 4",
			}},
			{oldStart: 10, oldLines: 4, newStart: 10, newLines: 2, lines: []string{
				" line 10",
				"-line 11",
				"-line 12",
				" line 13",
			}},
			{oldStart: 22, oldLines: 2, newStart: 20, newLines: 4, lines: []string{
				" line 22",
				"+inserted a",
				"+inserted b",
				" line 23",
			}},
			{oldStart: 26, oldLines: 5, newStart: 26, newLines: 5, lines: []string{
				" line 26",
				"-line 27",
				"+line 27 changed",
				" line 28",
				" line 29",
				"-line 30",
				"+last line changed",
			}},
		},
		patch: "--- f.txt\n" +
			"+++ f.txt\n" +
			"@@ -2,3 +2,3 @@\n" +
			" line 2\n" +
			"-line 3\n" +
			"+line 3 changed\n" +
			" line 4\n" +
			"@@ -10,4 +10,2 @@\n" +
			" line 10\n" +
			"-line 11\n" +
			"-line 12\n" +
			" line 13\n" +
			"@@ -22,2 +20,4 @@\n" +
			" line 22\n" +
			"+inserted a\n" +
			"+inserted b\n" +
			" line 23\n" +
			"@@ -26,5 +26,5 @@\n" +
			" line 26\n" +
			"-line 27\n" +
			"+line 27 changed\n" +
			" line 28\n" +
			" line 29\n" +
			"-line 30\n" +
			"+last line changed\n",
	},
}

func TestDiffMatchesJsdiff(t *testing.T) {
	for _, tc := range diffCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := diffLines(tc.oldStr, tc.newStr); !slices.Equal(got, tc.changes) {
				t.Errorf("diffLines = %+v, want %+v", got, tc.changes)
			}
			p := structuredPatch("f.txt", "f.txt", tc.oldStr, tc.newStr, tc.context)
			if !reflect.DeepEqual(p.hunks, tc.hunks) {
				t.Errorf("structuredPatch hunks = %+v, want %+v", p.hunks, tc.hunks)
			}
			if got := formatPatch(p); got != tc.patch {
				t.Errorf("formatPatch = %q, want %q", got, tc.patch)
			}
			if got := createTwoFilesPatch("f.txt", "f.txt", tc.oldStr, tc.newStr, tc.context); got != tc.patch {
				t.Errorf("createTwoFilesPatch = %q, want %q", got, tc.patch)
			}
		})
	}
}
