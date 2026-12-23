package main

import "testing"

func TestOpenAtStart(t *testing.T) {
	for _, c := range []struct {
		name                            string
		minimized, background, accepted bool
		want                            bool
	}{
		{"normal, accepted", false, false, true, true},
		{"normal, not accepted", false, false, false, true},
		{"minimized, accepted", true, false, true, false},
		{"minimized, not accepted", true, false, false, true},
		{"background, accepted", false, true, true, false},
		{"background, not accepted", false, true, false, false},
		{"minimized and background, not accepted", true, true, false, false},
	} {
		if got := openAtStart(c.minimized, c.background, c.accepted); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
