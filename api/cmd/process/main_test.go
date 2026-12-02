package main

import "testing"

func TestIsSlug(t *testing.T) {
	for s, want := range map[string]bool{
		"smoke-lecture": true, "a": true, "loop2": true,
		"": false, "-x": false, "Upper": false, "a_b": false, "a/b": false,
	} {
		if got := isSlug(s); got != want {
			t.Errorf("isSlug(%q) = %v, want %v", s, got, want)
		}
	}
}
