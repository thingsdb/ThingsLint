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
