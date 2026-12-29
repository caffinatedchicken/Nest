package main

import (
	"strings"
	"testing"
)

// Every text must exist in both languages with the same blanks to fill.
func TestTexts(t *testing.T) {
	same := func(a, b words, name string) {
		for k, v := range a {
			w, ok := b[k]
			if !ok {
				t.Errorf("%s: %q is missing", name, k)
			} else if strings.Count(v, "%") != strings.Count(w, "%") {
				t.Errorf("%s: %q has other blanks", name, k)
			}
		}
	}
	same(da, en, "en")
	same(en, da, "da")
	same(plainDa, da, "da")
	same(plainEn, en, "en")
	same(plainDa, plainEn, "plain")
	if len(plainDa) != len(plainEn) {
		t.Error("plain")
	}
	for k, v := range plainDa {
		if strings.Contains(strings.ToLower(v+plainEn[k]), "yoink") || strings.Contains(v+plainEn[k], "GROG") {
			t.Error("still geeky:", k)
		}
	}
}

func TestShareName(t *testing.T) {
	for in, want := range map[string]string{`/x/Min Musik (2)`: "min-musik-2", "/x/æøå": "æøå", "/x/!!!": "stuff", "/x/a.b": "a-b"} {
		if got := shareName(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}
