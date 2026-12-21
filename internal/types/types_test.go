package types

import "testing"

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
