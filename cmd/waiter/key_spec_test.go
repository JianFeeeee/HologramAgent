package main

import "testing"

func TestNormKeySpecPreservesKeysymCase(t *testing.T) {
	cases := map[string]string{
		"Ctrl+C":         "ctrl+c",
		"ctrl + c":       "ctrl+c",
		"CTRL-C":         "ctrl+c",
		"ctrl+a":         "ctrl+a",
		"Return":         "Return",
		"return":         "Return",
		"Enter":          "Return",
		"space":          "space",
		"Tab":            "Tab",
		"Escape":         "Escape",
		"BackSpace":      "BackSpace",
		"alt+F4":         "alt+F4",
		"ctrl+shift+s":   "ctrl+shift+s",
		"ctrl+Page_Down": "ctrl+Page_Down",
	}
	for in, want := range cases {
		if got := normKeySpec(in); got != want {
			t.Errorf("normKeySpec(%q) = %q, want %q", in, got, want)
		}
	}
}
