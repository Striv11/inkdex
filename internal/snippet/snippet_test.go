package snippet

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Striv11/inkdex/internal/query"
)

func parse(t *testing.T, s string) query.Query {
	t.Helper()
	q, err := query.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func TestHighlightsStemmedTermsAndKeepsCase(t *testing.T) {
	got := Make("The Quick fox was jumping over lazy dogs.", parse(t, "jumped dog"), Options{})
	want := "The Quick fox was [jumping] over lazy [dogs]."
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestPhraseHighlightedAsOneSpanWithStopwordGap(t *testing.T) {
	text := "the president of the united states spoke; united president"
	got := Make(text, parse(t, `"president of the united"`), Options{Pre: "<b>", Post: "</b>"})
	want := "the <b>president of the united</b> states spoke; united president"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	// Wrong order or a different gap does not match.
	if ms := Matches("united president", parse(t, `"president united"`)); len(ms) != 0 {
		t.Fatalf("unexpected matches %v", ms)
	}
	if ms := Matches("president of the united", parse(t, `"president united"`)); len(ms) != 0 {
		t.Fatalf("stopword gap must count: %v", ms)
	}
}

func TestExclusionsAreNotHighlighted(t *testing.T) {
	got := Make("alpha beta gamma", parse(t, "alpha -beta"), Options{})
	if got != "[alpha] beta gamma" {
		t.Fatalf("got %q", got)
	}
}

func TestWindowCentresOnDensestMatches(t *testing.T) {
	filler := strings.Repeat("lorem ipsum dolor sit amet consectetur ", 20)
	text := "needle " + filler + filler + " needle haystack needle " + filler
	got := Make(text, parse(t, "needle haystack"), Options{Width: 80})
	if strings.Count(got, "[") != 3 {
		t.Fatalf("expected the cluster of three matches, got %q", got)
	}
	if !strings.HasPrefix(got, ellipsis) || !strings.HasSuffix(got, ellipsis) {
		t.Fatalf("truncation not marked: %q", got)
	}
	if len(got) > 80+len(ellipsis)*2+3*2+40 {
		t.Fatalf("snippet too long (%d): %q", len(got), got)
	}
}

func TestShortTextNotTruncatedAndWhitespaceCollapsed(t *testing.T) {
	got := Make("one\n\n  two\tthree\n", parse(t, "two"), Options{})
	if got != "one [two] three" {
		t.Fatalf("got %q", got)
	}
}

func TestNoMatchReturnsLeadingText(t *testing.T) {
	got := Make("nothing relevant lives here "+strings.Repeat("x ", 200), parse(t, "zebra"), Options{Width: 30})
	if !strings.HasPrefix(got, "nothing relevant lives here") || strings.Contains(got, "[") || !strings.HasSuffix(got, ellipsis) {
		t.Fatalf("got %q", got)
	}
	if Make("", parse(t, "x"), Options{}) != "" {
		t.Fatal("empty text should give empty snippet")
	}
}

func TestUnicodeSafe(t *testing.T) {
	text := strings.Repeat("héllo wörld ", 30) + "naïve café " + strings.Repeat("日本語 テキスト ", 30)
	for w := 5; w < 60; w += 7 {
		got := Make(text, parse(t, "café"), Options{Width: w})
		if !utf8.ValidString(got) || !strings.Contains(got, "[café]") {
			t.Fatalf("width %d: %q", w, got)
		}
	}
}

func TestHighlightNeverSplit(t *testing.T) {
	text := strings.Repeat("a ", 50) + "supercalifragilistic " + strings.Repeat("b ", 50)
	for w := 10; w < 80; w++ {
		got := Make(text, parse(t, "supercalifragilistic"), Options{Width: w})
		if !strings.Contains(got, "[supercalifragilistic]") {
			t.Fatalf("width %d split the match: %q", w, got)
		}
	}
}
