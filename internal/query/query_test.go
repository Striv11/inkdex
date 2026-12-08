package query

import (
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		in   string
		want Query
	}{
		{"", Query{}},
		{"a b", Query{Should: []Clause{{Text: "a"}, {Text: "b"}}}},
		{"a OR b", Query{Should: []Clause{{Text: "a"}, {Text: "b"}}}},
		{`"red fox" jumps`, Query{Should: []Clause{{"red fox", true}, {"jumps", false}}}},
		{"cat -dog", Query{Should: []Clause{{Text: "cat"}}, MustNot: []Clause{{Text: "dog"}}}},
		{`cat -"big dog"`, Query{Should: []Clause{{Text: "cat"}}, MustNot: []Clause{{"big dog", true}}}},
		{"well-known", Query{Should: []Clause{{Text: "well-known"}}}},
		{"a - b", Query{Should: []Clause{{Text: "a"}, {Text: "b"}}}},
		{"OR", Query{}},
		{"-OR", Query{MustNot: []Clause{{Text: "OR"}}}},
	}
	for _, tc := range tests {
		got, err := Parse(tc.in)
		if err != nil {
			t.Fatalf("%q: %v", tc.in, err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got %+v want %+v", tc.in, got, tc.want)
		}
	}
}

func TestParseUnterminated(t *testing.T) {
	if _, err := Parse(`foo "bar baz`); err != ErrUnterminated {
		t.Fatalf("got %v", err)
	}
}
