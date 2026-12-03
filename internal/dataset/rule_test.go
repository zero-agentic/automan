package dataset

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestRuleApplyReadsBackAsTyped(t *testing.T) {
	text := "我的账号列表\n\n" +
		"App Store账号密码：cinnamon.1973@hotmail.com----密码：ddND5859\r\n" +
		"App Store账号密码： li@x.test----密码：=a,\"b\"c \n" +
		"备注：明天再加\n"
	r := Rule{Columns: []string{"账号", "密码"}, Pattern: `App Store账号密码：(.+?)----密码：(.+)`, Skip: 1}
	out, missed, err := r.Apply(text)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{5}; !reflect.DeepEqual(missed, want) {
		t.Errorf("missed %v, want %v", missed, want)
	}
	tbl, left, err := Parse("", []byte(out), false)
	if err != nil {
		t.Fatal(err)
	}
	want := rows("账号", "cinnamon.1973@hotmail.com", "li@x.test")
	if got := grid(tbl); !reflect.DeepEqual(got, want) {
		t.Errorf("table %q, want %q", got, want)
	}
	if len(left) != 1 || left[0].Column != "密码" {
		t.Errorf("left %v, want the password column", left)
	}
	tbl, _, err = Parse("", []byte(out), true)
	if err != nil {
		t.Fatal(err)
	}
	defer tbl.Close()
	if tbl.Columns[1].Kind != KindSecret {
		t.Fatalf("password column is %q", tbl.Columns[1].Kind)
	}
	var got []string
	for row := 1; row <= 2; row++ {
		v, _ := tbl.secrets.Value(row, "密码")
		v.Open(func(p string) error { got = append(got, p); return nil })
	}
	if want := []string{"ddND5859", `=a,"b"c`}; !reflect.DeepEqual(got, want) {
		t.Errorf("passwords %q, want %q", got, want)
	}
}

func TestRuleApplyRefuses(t *testing.T) {
	tests := []struct {
		name string
		r    Rule
		want error
	}{
		{"fewer groups than columns", Rule{Columns: []string{"A", "B"}, Pattern: `(\w+) \w+`}, ErrRule},
		{"no pattern of Go's", Rule{Columns: []string{"A"}, Pattern: `(?<=x)(\w+)`}, ErrRule},
		{"no columns", Rule{Pattern: `.*`}, ErrNoColumns},
		{"a column name with braces", Rule{Columns: []string{"{{A}}"}, Pattern: `(.*)`}, ErrColumnName},
		{"one name twice", Rule{Columns: []string{"A", "a"}, Pattern: `(.*) (.*)`}, ErrDuplicateColumn},
		{"no line fits", Rule{Columns: []string{"A"}, Pattern: `x(\d+)`}, ErrNoMatch},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := tt.r.Apply("a b\nc d\n"); !errors.Is(err, tt.want) {
				t.Errorf("err %v, want %v", err, tt.want)
			}
		})
	}
}

func TestSample(t *testing.T) {
	text := "\n" + strings.Repeat("x\r\n\n", SampleLines+3)
	if got, want := Sample(text), strings.TrimSuffix(strings.Repeat("x\n", SampleLines), "\n"); got != want {
		t.Errorf("Sample %q, want %q", got, want)
	}
}
