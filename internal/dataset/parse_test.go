package dataset

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"github.com/zero-agentic/automan/internal/secret"
)

// grid is the header and the cells of a table as one list of rows.
func grid(t Table) [][]string {
	header := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		header[i] = c.Name
	}
	return append([][]string{header}, t.Cells...)
}

func rows(r ...string) [][]string {
	out := make([][]string, len(r))
	for i, line := range r {
		out[i] = strings.Split(line, "|")
	}
	return out
}

func TestParse(t *testing.T) {
	const bom = "\uFEFF"
	tests := []struct {
		name, file, in string
		want           [][]string
		title          string
	}{
		{"quotes and newlines", "people.csv", "Name,Note\n\"Li, Na\",\"said \"\"hi\"\"\nand left\"\nBo,ok\n",
			rows("Name|Note", "Li, Na|said \"hi\"\nand left", "Bo|ok"), "people"},
		{"byte order mark and CRLF", "a.csv", bom + "Email,City\r\nli@x.test,Oslo\r\n", rows("Email|City", "li@x.test|Oslo"), "a"},
		{"semicolons", "a.csv", "Email;City\nli@x.test;Oslo\n", rows("Email|City", "li@x.test|Oslo"), "a"},
		{"tabs", "a.tsv", "Email\tCity\nli@x.test\tOslo, Norway\n", rows("Email|City", "li@x.test|Oslo, Norway"), "a"},
		{"comma in a quoted header", "a.csv", "\"A;B\",C\n1,2\n", rows("A;B|C", "1|2"), "a"},
		{"short row padded, blank rows dropped", "a.csv", "A,B,C\n1\n\n,,\n4,5,6\n", rows("A|B|C", "1||", "4|5|6"), "a"},
		{"blank header named by position", "a.csv", "A,,C\n1,2,3\n", rows("A|Column 2|C", "1|2|3"), "a"},
		{"header only", "a.csv", "A,B\n", rows("A|B"), "a"},
		{"folders and case of the name", `C:\Users\x\Leads.CSV`, "A\n1\n", rows("A", "1"), "Leads"},
		{"pasted text", "", "A\tB\n1\t2\n", rows("A|B", "1|2"), ""},
		{"json objects in the order written", "a.json", `[{"Name":"Li","Age":30,"Admin":true,"Note":null},{"Name":"Bo","City":"Oslo"}]`,
			rows("Name|Age|Admin|Note|City", "Li|30|true||", "Bo||||Oslo"), "a"},
		{"json arrays under a header", "a.json", `[["Name","Age"],["Li",30],["Bo"]]`, rows("Name|Age", "Li|30", "Bo|"), "a"},
		{"pasted json", "", ` [{"A":"1"}]`, rows("A", "1"), ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseText(tc.file, []byte(tc.in))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(grid(got), tc.want) || got.Rows != len(tc.want)-1 || got.Name != tc.title {
				t.Errorf("got %q (%d rows) named %q, want %q named %q", grid(got), got.Rows, got.Name, tc.want, tc.title)
			}
		})
	}
}

func TestParseRefuses(t *testing.T) {
	long := func(n int) string { return strings.Repeat("x", n) }
	many := func(n int) string { return "A\n" + strings.Repeat("1\n", n) }
	header := func(n int) string {
		cols := make([]string, n)
		for i := range cols {
			cols[i] = fmt.Sprint("c", i)
		}
		return strings.Join(cols, ",") + "\n"
	}
	tests := []struct {
		name, file, in string
		want           error
	}{
		{"a NUL", "a.csv", "A\n1\x002\n", ErrBinary},
		{"invalid UTF-8", "a.csv", "A\n\xff\xfe\n", ErrBinary},
		{"nothing", "a.csv", "", ErrEmpty},
		{"nothing in JSON", "a.json", "[]", ErrEmpty},
		{"rows over the limit", "a.csv", many(MaxRows + 1), ErrTooManyRows},
		{"json rows over the limit", "a.json", "[" + strings.Repeat(`{"A":"1"},`, MaxRows) + `{"A":"1"}]`, ErrTooManyRows},
		{"columns over the limit", "a.csv", header(MaxColumns + 1), ErrTooManyColumns},
		{"a cell over the limit", "a.csv", "A\n" + long(MaxCell+1) + "\n", ErrCell},
		{"a column name over the limit", "a.csv", long(MaxColumnName+1) + "\n1\n", ErrColumnName},
		{"a column name with braces", "a.csv", "{{A}}\n1\n", ErrColumnName},
		{"two columns of one name", "a.csv", "A,a\n1,2\n", ErrDuplicateColumn},
		{"a row longer than the header", "a.csv", "A\n1,2\n", ErrRagged},
		{"json arrays, a row longer than the header", "a.json", `[["A"],[1,2]]`, ErrRagged},
		{"a nested value", "a.json", `[{"A":{"b":1}}]`, ErrFormat},
		{"json that is no array", "a.json", `{"A":1}`, ErrFormat},
		{"json that is cut", "a.json", `[{"A":1}`, ErrFormat},
		{"json of mixed items", "a.json", `[{"A":1},[1]]`, ErrFormat},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseText(tc.file, []byte(tc.in))
			if !errors.Is(err, tc.want) {
				t.Fatalf("error %v, want %v", err, tc.want)
			}
			if err != nil && got.Cells != nil {
				t.Errorf("a refused file gave cells")
			}
		})
	}
}

func TestParseTakesTheLimits(t *testing.T) {
	got, err := ParseText("a.csv", []byte("A\n"+strings.Repeat("1\n", MaxRows)))
	if err != nil || got.Rows != MaxRows {
		t.Errorf("%d rows, %v", got.Rows, err)
	}
	got, err = ParseText("a.csv", []byte("A\n"+strings.Repeat("x", MaxCell)+"\n"))
	if err != nil || len([]rune(got.Cells[0][0])) != MaxCell {
		t.Errorf("a cell at the limit: %v", err)
	}
	if _, err := ParseText("a.csv", make([]byte, MaxFileBytes+1)); !errors.Is(err, ErrTooBig) {
		t.Errorf("a file too big: %v", err)
	}
}

// An xlsx file is its first sheet, under the header in its first row.
func TestParseXLSX(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	for i, row := range [][]any{{"Email", "Age", "API Token"}, {"li@x.test", 30, "tok-123"}, nil, {"bo@x.test"}} {
		if row != nil {
			f.SetSheetRow("Sheet1", fmt.Sprintf("A%d", i+1), &row)
		}
	}
	f.NewSheet("Other")
	f.SetCellValue("Other", "A1", "not this")
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseText("People.xlsx", buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if want := rows("Email|Age|API Token", "li@x.test|30|tok-123", "bo@x.test||"); !reflect.DeepEqual(grid(got), want) || got.Name != "People" || len(got.RowIDs) != 2 {
		t.Errorf("got %q named %q, ids %q", grid(got), got.Name, got.RowIDs)
	}
	if _, err := ParseText("a.xlsx", []byte("A,B\n1,2\n")); !errors.Is(err, ErrFormat) {
		t.Errorf("text named xlsx: %v", err)
	}
}

// A column whose header looks secret is read as text, short values and all.
func TestParseKeepsSecretLookingColumnsAsText(t *testing.T) {
	got, err := ParseText("accounts.csv", []byte("Email,API Token,PIN\nli@x.test,abc,123\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := rows("Email|API Token|PIN", "li@x.test|abc|123"); !reflect.DeepEqual(grid(got), want) || got.HasSecret() {
		t.Errorf("table %q %+v", grid(got), got.Columns)
	}
}

// parseSecret is ParseText with the columns whose header looks secret made
// secret.
func parseSecret(t *testing.T, name, in string) Table {
	t.Helper()
	tb, err := ParseText(name, []byte(in))
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range tb.Columns {
		if LooksSecret(c.Name) {
			if tb, err = tb.SetKind(i, KindSecret); err != nil {
				t.Fatal(err)
			}
		}
	}
	return tb
}

// opens reports whether the value's text is text.
func opens(v secret.Value, text string) bool {
	got := ""
	v.Open(func(p string) error { got = p; return nil })
	return got == text
}

func TestLooksSecret(t *testing.T) {
	tests := map[string]bool{
		"Password": true, "password": true, "PASSWORD": true, "Passwords": true, "api_key": true, "apiKey": true, "APIToken": true,
		"API Token": true, "Verification code": true, "login-pin": true, "Cookie": true, "OTP": true, "pwd": true,
		"密码": true, "登录密钥": true, "令牌": true, "パスワード": true,
		"Email": false, "Name": false, "Monkey": false, "Keyword": false, "Shipping": false, "Spin": false, "Encoded": false,
		"Region": false, "Opinion": false, "": false,
	}
	for header, want := range tests {
		if got := LooksSecret(header); got != want {
			t.Errorf("LooksSecret(%q) = %v", header, got)
		}
	}
}

func TestCSVParsesBack(t *testing.T) {
	tb := Table{Info: Info{Name: "x", Columns: []Column{{Name: "A"}, {Name: "B, with comma"}, {Name: "C"}}},
		Cells: rows("a|b\"q\"|c", "line\nbreak||日本語", "  spaced  |;|\t")}
	tb.Rows = len(tb.Cells)
	got, err := ParseText("x.csv", tb.CSV())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(grid(got), grid(tb)) {
		t.Errorf("got %q, want %q", grid(got), grid(tb))
	}
}

// A cell a spreadsheet would run as a formula is written with an apostrophe
// before it, and ParseText takes off that one apostrophe and no other.
func TestCSVGuardsFormulas(t *testing.T) {
	cells := []string{"=SUM(A1)", "+1", "-5", "@user", "\tx", "\rx", "'=x", "''-1", "'quoted", "it's", "a=b", "x-y", "-", ""}
	tb := Table{Info: Info{Name: "x", Columns: []Column{{Name: "=Total"}, {Name: "B"}}}}
	for i := 0; i < len(cells); i += 2 {
		tb.Cells = append(tb.Cells, []string{cells[i], cells[i+1]})
	}
	tb.Rows = len(tb.Cells)
	out := strings.TrimPrefix(string(tb.CSV()), "\uFEFF")
	for _, formula := range []string{"=Total", "=SUM", "+1", "-5", "@user"} {
		if strings.Contains(out, "\n"+formula) || strings.Contains(out, ","+formula) || strings.HasPrefix(out, formula) {
			t.Errorf("%s is written bare:\n%s", formula, out)
		}
	}
	for _, guarded := range []string{"'=Total", "'=SUM(A1)", "'+1", "'-5", "'@user", "''=x", "'''-1"} {
		if !strings.Contains(out, guarded) {
			t.Errorf("no %s in:\n%s", guarded, out)
		}
	}
	for _, plain := range []string{"'quoted", "it's", "a=b", "x-y"} {
		if !strings.Contains(out, plain) {
			t.Errorf("%s is changed in:\n%s", plain, out)
		}
	}
	got, err := ParseText("x.csv", tb.CSV())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(grid(got), grid(tb)) {
		t.Errorf("got %q, want %q", grid(got), grid(tb))
	}
	// A file from elsewhere with an apostrophe before a formula loses it.
	if got, _ := ParseText("x.tsv", []byte("A\n'=1\n'2\n")); !reflect.DeepEqual(got.Cells, rows("=1", "'2")) {
		t.Errorf("tsv: %q", got.Cells)
	}
}
