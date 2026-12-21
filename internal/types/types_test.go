package types

import (
	"testing"

	"github.com/thingsdb/ThingsLint/internal/parser"
)

func TestParseHints(t *testing.T) {
	cases := []string{
		"int",
		"str",
		"(str | nil)",
		"(list<int> | nil)",
		"list<str>",
		"set<int>",
		"dict<str:any>",
		"thing<User>",
		"wrap<User:UserPublic>",
		"{name: str, age: int}",
		"[int, str]",
	}
	for _, c := range cases {
		if _, err := Parse(c); err != nil {
			t.Errorf("Parse(%q) failed: %v", c, err)
		}
	}
}

func TestIsCompatible(t *testing.T) {
	cases := []struct {
		got      string
		expected string
		want     bool
	}{
		{"str", "str", true},
		{"int", "str", false},
		{"int", "any", true},
		{"nil", "(str | nil)", true},
		{"int", "(str | nil)", false},
		{"list", "list<int>", true},
		{"list<int>", "(list<int> | nil)", true},
		{"list<str>", "list<int>", false},
		{"dict<str:int>", "dict<str:any>", true},
	}
	for _, tc := range cases {
		if got := IsCompatible(tc.got, tc.expected); got != tc.want {
			t.Errorf("IsCompatible(%q, %q) = %v, want %v", tc.got, tc.expected, got, tc.want)
		}
	}
}

func TestSubstituteSelf(t *testing.T) {
	tests := []struct {
		name     string
		typeExpr string
		selfType string
		want     string
	}{
		{
			name:     "bare self",
			typeExpr: "self",
			selfType: "User",
			want:     "User",
		},
		{
			name:     "union with self",
			typeExpr: "(self | nil)",
			selfType: "User",
			want:     "(User | nil)",
		},
		{
			name:     "tuple with self",
			typeExpr: "[self, int]",
			selfType: "User",
			want:     "[User, int]",
		},
		{
			name:     "generic with self",
			typeExpr: "list<self>",
			selfType: "Order",
			want:     "list<Order>",
		},
		{
			name:     "does not touch identifier containing self",
			typeExpr: "(myself | selfie | self)",
			selfType: "User",
			want:     "(myself | selfie | User)",
		},
		{
			name:     "empty selfType leaves expression unchanged",
			typeExpr: "self",
			selfType: "",
			want:     "self",
		},
		{
			name:     "no self in expression",
			typeExpr: "list<str>",
			selfType: "User",
			want:     "list<str>",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SubstituteSelf(tc.typeExpr, tc.selfType)
			if got != tc.want {
				t.Fatalf("SubstituteSelf(%q, %q) = %q, want %q", tc.typeExpr, tc.selfType, got, tc.want)
			}
		})
	}
}

func TestSplitTopLevel(t *testing.T) {
	tests := []struct {
		name string
		s    string
		sep  byte
		want []string
	}{
		{
			name: "union with inline thing shape",
			s:    "int | {day: int, gmt_offset: int, hour: int}",
			sep:  '|',
			want: []string{"int", "{day: int, gmt_offset: int, hour: int}"},
		},
		{
			name: "inline thing fields with nested union and generic",
			s:    "day: int, meta: (str | nil), tags: list<str>",
			sep:  ',',
			want: []string{"day: int", "meta: (str | nil)", "tags: list<str>"},
		},
		{
			name: "empty string returns nil",
			s:    "",
			sep:  '|',
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parser.SplitOnTopLevel(tc.s, tc.sep)
			if len(got) != len(tc.want) {
				t.Fatalf("SplitOnTopLevel(%q, %q) = %#v, want %#v", tc.s, tc.sep, got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("SplitOnTopLevel(%q, %q)[%d] = %q, want %q", tc.s, tc.sep, i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestIsCompatible_InlineThingShapes(t *testing.T) {
	tests := []struct {
		name     string
		got      string
		expected string
		want     bool
	}{
		{
			name:     "int matches datetime.extract union",
			got:      "int",
			expected: "(int | {day: int, gmt_offset: int, hour: int, minute: int, month: int, second: int, year: int})",
			want:     true,
		},
		{
			name:     "generic thing matches datetime.extract union",
			got:      "thing",
			expected: "(int | {day: int, gmt_offset: int, hour: int, minute: int, month: int, second: int, year: int})",
			want:     true,
		},
		{
			name:     "str rejected by datetime.extract union",
			got:      "str",
			expected: "(int | {day: int, gmt_offset: int, hour: int, minute: int, month: int, second: int, year: int})",
			want:     false,
		},
		{
			name:     "inline thing matches generic thing",
			got:      "{day: int, hour: int}",
			expected: "thing",
			want:     true,
		},
		{
			name:     "superset inline thing matches subset expected shape",
			got:      "{day: int, hour: int, minute: int}",
			expected: "{day: int, hour: int}",
			want:     true,
		},
		{
			name:     "inline thing missing required field fails",
			got:      "{day: int}",
			expected: "{day: int, hour: int}",
			want:     false,
		},
		{
			name:     "inline thing with wrong field type fails",
			got:      "{day: str}",
			expected: "{day: int}",
			want:     false,
		},
		{
			name:     "nested inline thing shape matches",
			got:      "{pos: {x: int, y: int}}",
			expected: "{pos: {x: int}}",
			want:     true,
		},
		{
			name:     "union got where all branches match inline shape",
			got:      "(int | {day: int})",
			expected: "(int | {day: int, hour: int})",
			want:     false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := IsCompatible(tc.got, tc.expected)
			if got != tc.want {
				t.Fatalf("IsCompatible(%q, %q) = %v, want %v", tc.got, tc.expected, got, tc.want)
			}
		})
	}
}
