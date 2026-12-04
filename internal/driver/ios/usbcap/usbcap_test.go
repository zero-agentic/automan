package usbcap

import "testing"

func TestPick(t *testing.T) {
	a, b, c := Device{"1", "Sam's iPhone"}, Device{"2", "iPad"}, Device{"3", "Sam's iPhone"}
	for _, tc := range []struct {
		ds   []Device
		name string
		want string
	}{
		{[]Device{a, b}, "Sam's iPhone", "1"},
		{[]Device{b}, "Sam's iPhone", "2"},
		{[]Device{a, b}, "Other", ""},
		{[]Device{a, c}, "Sam's iPhone", ""},
		{nil, "Sam's iPhone", ""},
	} {
		d, ok := Pick(tc.ds, tc.name)
		if ok != (tc.want != "") || d.ID != tc.want {
			t.Errorf("Pick(%v, %q) = %v, %v; want %q", tc.ds, tc.name, d, ok, tc.want)
		}
	}
}
