package main

import "testing"

func TestBindNeedsToken(t *testing.T) {
	cases := []struct {
		addr string
		want bool
		ok   bool
	}{
		{"127.0.0.1:8742", false, true},
		{"localhost:8742", false, true},
		{"[::1]:8742", false, true},
		{":8742", true, true},
		{"0.0.0.0:8742", true, true},
		{"192.168.1.5:8742", true, true},
		{"selo.example.com:8742", true, true},
		{"not-an-address", false, false},
		{"127.0.0.1", false, false},
	}
	for _, c := range cases {
		got, err := bindNeedsToken(c.addr)
		if c.ok && err != nil {
			t.Errorf("%q: unexpected error: %v", c.addr, err)
			continue
		}
		if !c.ok && err == nil {
			t.Errorf("%q: expected an error", c.addr)
			continue
		}
		if c.ok && got != c.want {
			t.Errorf("%q: needsToken=%v, want %v", c.addr, got, c.want)
		}
	}
}
