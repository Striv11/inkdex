package analysis

import (
	"reflect"
	"strings"
	"testing"
)

func TestAnalyzeBasic(t *testing.T) {
	got := Terms("The Quick, brown foxes are JUMPING over lazy dogs!")
	want := []string{"quick", "brown", "foxe", "jump", "over", "lazy", "dog"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestPositionsIncludeStopwords(t *testing.T) {
	toks := Analyze("cat of the hat")
	if len(toks) != 2 || toks[0].Pos != 0 || toks[1].Pos != 3 {
		t.Fatalf("unexpected tokens %+v", toks)
	}
}

func TestUnicodeAndDigits(t *testing.T) {
	got := Terms("Café 42-go ÜBER")
	want := []string{"café", "42", "go", "über"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestStem(t *testing.T) {
	cases := map[string]string{
		"queries": "query", "classes": "class", "class": "class", "bus": "bus",
		"running": "runn", "jumped": "jump", "sing": "sing", "is": "is",
	}
	for in, want := range cases {
		if got := Stem(in); got != want {
			t.Errorf("Stem(%q)=%q want %q", in, got, want)
		}
	}
}

func TestAnalyzeSpans(t *testing.T) {
	text := "The Quick, foxes! héllo"
	spans := AnalyzeSpans(text)
	want := []string{"quick", "foxe", "héllo"}
	if len(spans) != len(want) {
		t.Fatalf("got %+v", spans)
	}
	for i, sp := range spans {
		if sp.Term != want[i] {
			t.Errorf("term %d = %q, want %q", i, sp.Term, want[i])
		}
		if got := Stem(strings.ToLower(text[sp.Start:sp.End])); got != sp.Term {
			t.Errorf("span %d covers %q which stems to %q, not %q", i, text[sp.Start:sp.End], got, sp.Term)
		}
	}
	if spans[0].Pos != 1 || spans[2].Pos != 3 {
		t.Errorf("positions should count the stopword: %+v", spans)
	}
	if got := Analyze(text); len(got) != 3 || got[0] != spans[0].Token {
		t.Errorf("Analyze disagrees with AnalyzeSpans: %+v", got)
	}
}
