package parser

import (
	"testing"
)

func TestParseCallArgTypes(t *testing.T) {
	src := `f('hi', 42, -5, +3.14, true, nil, x);`
	p, err := ParseWithTypes(src, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	if len(p.Calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(p.Calls))
	}

	call := p.Calls[0]
	if call.Name != "f" {
		t.Fatalf("expected call name 'f', got %q", call.Name)
	}

	want := []string{"str", "int", "int", "float", "bool", "nil", ""}
	if len(call.Args) != len(want) {
		t.Fatalf("expected %d args, got %d", len(want), len(call.Args))
	}
	for i, w := range want {
		if call.Args[i].Type != w {
			t.Errorf("arg[%d]: got type %q, want %q", i, call.Args[i].Type, w)
		}
	}
}

func TestParseMissingSemicolon(t *testing.T) {
	src := "a = 1\nb = 2;"
	p, err := ParseWithTypes(src, nil)
	if err != nil {
		t.Fatalf("unexpected lexer error: %v", err)
	}
	if len(p.Errors) != 1 {
		t.Fatalf("expected 1 parse error, got %d: %v", len(p.Errors), p.Errors)
	}
	if p.Errors[0].Line != 2 || p.Errors[0].Col != 1 {
		t.Errorf("expected error at 2:1, got %d:%d (%s)", p.Errors[0].Line, p.Errors[0].Col, p.Errors[0].Message)
	}
}

func TestParseScopedVariables(t *testing.T) {
	src := `
		a = 1;
		b = a;
		has_var(b);
		c = |x: str| {
			has_var(x);
		};
		has_var(x);
	`
	p, err := ParseWithTypes(src, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	if len(p.Calls) != 3 {
		t.Fatalf("expected 3 calls, got %d", len(p.Calls))
	}
	if got := p.Calls[0].Args[0].Type; got != "int" {
		t.Errorf("call 0 (b): got %q, want \"int\"", got)
	}
	if got := p.Calls[1].Args[0].Type; got != "str" {
		t.Errorf("call 1 (closure x): got %q, want \"str\"", got)
	}
	if got := p.Calls[2].Args[0].Type; got != "" {
		t.Errorf("call 2 (outer x): got %q, want \"\"", got)
	}
}

func TestParseCallReturnTypeInference(t *testing.T) {
	src := `
		b = bool(1);
		has_var(b);
	`
	retTypes := func(name string) string {
		if name == "bool" {
			return "bool"
		}
		return ""
	}

	p, err := ParseWithTypes(src, retTypes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	if len(p.Calls) != 2 {
		t.Fatalf("expected 2 calls, got %d", len(p.Calls))
	}
	if got := p.Calls[1].Args[0].Type; got != "bool" {
		t.Errorf("has_var arg 0 (b): got %q, want \"bool\"", got)
	}
}

func TestParseDirectCallArgReturnType(t *testing.T) {
	src := `has_var(bool(1));`
	retTypes := func(name string) string {
		if name == "bool" {
			return "bool"
		}
		return ""
	}

	p, err := ParseWithTypes(src, retTypes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	if len(p.Calls) != 2 {
		t.Fatalf("expected 2 calls, got %d", len(p.Calls))
	}
	// p.Calls[0] is bool(1), p.Calls[1] is has_var(...)
	if got := p.Calls[1].Args[0].Type; got != "bool" {
		t.Errorf("has_var arg 0 (bool(1)): got %q, want \"bool\"", got)
	}
}

func TestParseBlockArgType(t *testing.T) {
	src := `
		has_var({bool(1)});
		x = { a = 1; 'hi' };
		has_var(x);
		if (1) { 'Hi!'; };
	`
	retTypes := func(name string) string {
		if name == "bool" {
			return "bool"
		}
		return ""
	}

	p, err := ParseWithTypes(src, retTypes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	// p.Calls[0] = bool(1), p.Calls[1] = has_var({bool(1)}), p.Calls[2] = has_var(x)
	if got := p.Calls[1].Args[0].Type; got != "bool" {
		t.Errorf("has_var({bool(1)}): got %q, want \"bool\"", got)
	}
	if got := p.Calls[2].Args[0].Type; got != "str" {
		t.Errorf("has_var(x): got %q, want \"str\"", got)
	}
}

func TestParseParenthesizedAndStrayBrace(t *testing.T) {
	src := `
		has_var((bool(1)));
		has_var({(bool(1))});
	`
	retTypes := func(name string) string {
		if name == "bool" {
			return "bool"
		}
		return ""
	}

	p, err := ParseWithTypes(src, retTypes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	// Calls: [0]=bool(1), [1]=has_var, [2]=bool(1), [3]=has_var
	if got := p.Calls[1].Args[0].Type; got != "bool" {
		t.Errorf("has_var((bool(1))): got %q, want \"bool\"", got)
	}
	if got := p.Calls[3].Args[0].Type; got != "bool" {
		t.Errorf("has_var({(bool(1))}): got %q, want \"bool\"", got)
	}
}

func TestParseMethodReceiver(t *testing.T) {
	src := `
		s = 'hello';
		s.upper();
		[1, 2].push(3);
	`
	p, err := ParseWithTypes(src, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	if len(p.Calls) != 2 {
		t.Fatalf("expected 2 method calls, got %d", len(p.Calls))
	}
	if p.Calls[0].Receiver != "str" || p.Calls[0].Name != "upper" {
		t.Errorf("call[0]: got %s.%s, want str.upper", p.Calls[0].Receiver, p.Calls[0].Name)
	}
	if p.Calls[1].Receiver != "list<int>" || p.Calls[1].Name != "push" {
		t.Errorf("call[1]: got %s.%s, want list.push", p.Calls[1].Receiver, p.Calls[1].Name)
	}
}

func TestParseChainedMethodReturnTypes(t *testing.T) {
	src := `
		s = 'hello';
		n = s.upper().len();
		has_var(n);
	`
	methodRet := func(recv, name string) string {
		if recv == "str" && name == "upper" {
			return "str"
		}
		if recv == "str" && name == "len" {
			return "int"
		}
		return ""
	}

	p, err := ParseWithMethodTypes(src, nil, methodRet)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	// Calls: [0]=s.upper(), [1]=.len(), [2]=has_var(n)
	if p.Calls[1].Receiver != "str" || p.Calls[1].Name != "len" {
		t.Errorf("call[1]: got %s.%s, want str.len", p.Calls[1].Receiver, p.Calls[1].Name)
	}
	if got := p.Calls[2].Args[0].Type; got != "int" {
		t.Errorf("has_var(n): got %q, want \"int\"", got)
	}
}

func TestParseBinaryOperatorTypes(t *testing.T) {
	src := `
		has_var(1 + 2);
		has_var(1 + 2.5);
		has_var('a' + 'b');
		has_var(1 == 2);
		has_var(1 <=> 2);
		has_var(1 < 2 ? 'yes' : 'no');
	`
	p, err := ParseWithTypes(src, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}

	want := []string{"int", "float", "str", "bool", "int", "str"}
	if len(p.Calls) != len(want) {
		t.Fatalf("expected %d calls, got %d", len(want), len(p.Calls))
	}
	for i, w := range want {
		if got := p.Calls[i].Args[0].Type; got != w {
			t.Errorf("call[%d]: got %q, want %q", i, got, w)
		}
	}
}

func TestParseClosureReturnHint(t *testing.T) {
	src := `
		f = |x: int| -> (str) {
			if (x > 0) {
				return x;
			};
			'ok';
		};
	`
	p, err := ParseWithTypes(src, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	if len(p.ReturnChecks) != 2 {
		t.Fatalf("expected 2 return checks, got %d: %+v", len(p.ReturnChecks), p.ReturnChecks)
	}
	if p.ReturnChecks[0].Got != "int" || p.ReturnChecks[0].Expected != "(str)" {
		t.Errorf("check[0]: got %+v, want Got=int Expected=(str)", p.ReturnChecks[0])
	}
	if p.ReturnChecks[1].Got != "str" || p.ReturnChecks[1].Expected != "(str)" {
		t.Errorf("check[1]: got %+v, want Got=str Expected=(str)", p.ReturnChecks[1])
	}
}

func TestParsePropertyChain(t *testing.T) {
	src := `
		u = User{name: 'Alice'};
		u.name.upper();
	`
	opts := Options{
		PropTypeFn: func(recv, prop string) string {
			if recv == "User" && prop == "name" {
				return "str"
			}
			return ""
		},
	}

	p, err := ParseWithOptions(src, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	if len(p.Props) != 1 || p.Props[0].Receiver != "User" || p.Props[0].Name != "name" {
		t.Fatalf("expected 1 prop access User.name, got %+v", p.Props)
	}
	if len(p.Calls) != 1 || p.Calls[0].Receiver != "str" || p.Calls[0].Name != "upper" {
		t.Fatalf("expected 1 call str.upper, got %+v", p.Calls)
	}
}

func TestParseTopLevelExpectedReturn(t *testing.T) {
	src := `
		if (1) {
			return 42;
		};
		'ok';
	`
	p, err := ParseWithOptions(src, Options{ExpectedReturn: "str"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	if len(p.ReturnChecks) != 2 {
		t.Fatalf("expected 2 return checks, got %d: %+v", len(p.ReturnChecks), p.ReturnChecks)
	}
	if p.ReturnChecks[0].Got != "int" || p.ReturnChecks[0].Expected != "str" {
		t.Errorf("check[0]: got %+v, want Got=int Expected=str", p.ReturnChecks[0])
	}
	if p.ReturnChecks[1].Got != "str" || p.ReturnChecks[1].Expected != "str" {
		t.Errorf("check[1]: got %+v, want Got=str Expected=str", p.ReturnChecks[1])
	}
}

func TestParseInitialVars(t *testing.T) {
	src := `
		this.name.upper();
		has_var(count);
	`
	opts := Options{
		InitialVars: map[string]string{
			"this":  "User",
			"count": "int",
		},
		PropTypeFn: func(recv, prop string) string {
			if recv == "User" && prop == "name" {
				return "str"
			}
			return ""
		},
	}

	p, err := ParseWithOptions(src, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	if len(p.Props) != 1 || p.Props[0].Receiver != "User" || p.Props[0].Name != "name" {
		t.Errorf("expected prop User.name, got %+v", p.Props)
	}
	if len(p.Calls) != 2 {
		t.Fatalf("expected 2 calls, got %d", len(p.Calls))
	}
	if p.Calls[0].Receiver != "str" || p.Calls[0].Name != "upper" {
		t.Errorf("call[0]: got %s.%s, want str.upper", p.Calls[0].Receiver, p.Calls[0].Name)
	}
	if p.Calls[1].Args[0].Type != "int" {
		t.Errorf("call[1] arg 0 (count): got %q, want \"int\"", p.Calls[1].Args[0].Type)
	}
}

func TestParse_ThingLiteralsAndShorthand(t *testing.T) {
	tests := []struct {
		name    string
		code    string
		wantErr bool
	}{
		{
			name: "thing literal inside array",
			code: `arr = [{
				x: 1
			}];`,
			wantErr: false,
		},
		{
			name:    "empty thing literal inside array",
			code:    `arr = [{}];`,
			wantErr: false,
		},
		{
			name: "mixed key-value and shorthand with trailing comma",
			code: `
				y = 123;
				arr = [{
					x: 1,
					y:,
				}];
			`,
			wantErr: false,
		},
		{
			name:    "shorthand only with comma",
			code:    `y = 1; arr = [{ y:, }];`,
			wantErr: false,
		},
		{
			name:    "shorthand without comma",
			code:    `arr = [{ y: }];`,
			wantErr: false,
		},
		{
			name:    "typed instantiation shorthand with comma is valid",
			code:    `y = 1; T{ y:, };`,
			wantErr: false,
		},
		{
			name:    "typed instantiation shorthand with comma is valid",
			code:    `T{ y: };`,
			wantErr: false,
		},
		{
			name: "regular block still parses as block",
			code: `{
				x = 1;
				x + 2
			};`,
			wantErr: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := ParseWithTypes(tc.code, nil)
			if err != nil {
				t.Fatalf("unexpected lexer error: %v", err)
			}
			gotErr := len(p.Errors) > 0
			if gotErr != tc.wantErr {
				t.Fatalf("wantErr=%v, got errors=%v", tc.wantErr, p.Errors)
			}
		})
	}
}

func TestIndexElemType(t *testing.T) {
	tests := []struct {
		recv string
		idx  int
		want string
	}{
		{"([str, int])", 0, "str"},
		{"([str, int])", 1, "int"},
		{"[str, int]", 0, "str"},
		{"([str, int])", 2, "any"},  // out of bounds
		{"([str, int])", -1, "any"}, // dynamic / non-literal index
		{"list<User>", 0, "User"},
		{"dict<str:int>", 0, "int"},
		{"str", 0, ""},
	}

	for _, tc := range tests {
		got := indexElemType(tc.recv, tc.idx)
		if got != tc.want {
			t.Errorf("indexElemType(%q, %d) = %q, want %q", tc.recv, tc.idx, got, tc.want)
		}
	}
}

func TestUnwrapUnion(t *testing.T) {
	tests := []struct {
		name   string
		in     string
		want   []string
		wantOK bool
	}{
		{
			name:   "simple parenthesized union",
			in:     "(int | float | str | bytes | thing | typed)",
			want:   []string{"int", "float", "str", "bytes", "thing", "typed"},
			wantOK: true,
		},
		{
			name:   "nested union is flattened",
			in:     "((thing | typed) | nil)",
			want:   []string{"thing", "typed", "nil"},
			wantOK: true,
		},
		{
			name:   "duplicate members are deduplicated",
			in:     "((nil | int) | nil)",
			want:   []string{"nil", "int"},
			wantOK: true,
		},
		{
			name:   "nested generics and unions",
			in:     "(list<(int | str)> | dict<str:int> | nil)",
			want:   []string{"list<(int | str)>", "dict<str:int>", "nil"},
			wantOK: true,
		},
		{
			name:   "object field union stays intact",
			in:     "({a: (int | nil)} | nil)",
			want:   []string{"{a: (int | nil)}", "nil"},
			wantOK: true,
		},
		{
			name:   "single parenthesized type is not a union",
			in:     "(User)",
			wantOK: false,
		},
		{
			name:   "plain type",
			in:     "str",
			wantOK: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := UnwrapUnion(tc.in)
			if ok != tc.wantOK {
				t.Fatalf("UnwrapUnion(%q) ok = %v, want %v (got %v)", tc.in, ok, tc.wantOK, got)
			}
			if !ok {
				return
			}
			if len(got) != len(tc.want) {
				t.Fatalf("UnwrapUnion(%q) = %v, want %v", tc.in, got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("UnwrapUnion(%q)[%d] = %q, want %q", tc.in, i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestIterTypes_InlineThing(t *testing.T) {
	tests := []struct {
		name       string
		iterType   string
		wantFirst  string
		wantSecond string
		wantOK     bool
	}{
		{
			name:       "inline thing with same value types",
			iterType:   "{a: int, b: int}",
			wantFirst:  "str",
			wantSecond: "int",
			wantOK:     true,
		},
		{
			name:       "inline thing with mixed value types",
			iterType:   "{a: int, b: str}",
			wantFirst:  "str",
			wantSecond: "(int | str)",
			wantOK:     true,
		},
		{
			name:       "empty inline thing",
			iterType:   "{}",
			wantFirst:  "str",
			wantSecond: "any",
			wantOK:     true,
		},
		{
			name:       "parenthesized inline thing",
			iterType:   "({a: int, b: bool})",
			wantFirst:  "str",
			wantSecond: "(bool | int)",
			wantOK:     true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			first, second, ok := IterTypes(tc.iterType)
			if ok != tc.wantOK {
				t.Fatalf("IterTypes(%q) ok = %v, want %v", tc.iterType, ok, tc.wantOK)
			}
			if first != tc.wantFirst || second != tc.wantSecond {
				t.Fatalf("IterTypes(%q) = (%q, %q), want (%q, %q)",
					tc.iterType, first, second, tc.wantFirst, tc.wantSecond)
			}
		})
	}
}
