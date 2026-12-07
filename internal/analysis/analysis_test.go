package analysis

import (
	"reflect"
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
