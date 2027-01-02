package parser

import (
	"fmt"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/lexer"
)

type Error struct {
	Line    int
	Col     int
	Message string
}

type ClosureParam struct {
	Name            string
	TypeExpr        string // empty if untyped; e.g. "User", "thing", "list<User>"
	HasExplicitType bool
	Line            int
	Col             int
}

type CallArg struct {
	Type          string
	Literal       string
	ClosureArity  int
	ClosureReturn string
	HasListLen    bool
	ListLen       int
	StringItems   []string
	ClosureParams []ClosureParam
}

type Call struct {
	Name        string
	VarType     string
	Line        int
	Col         int
	IsMethod    bool
	Receiver    string
	HasBang     bool
	Args        []CallArg
	FirstStrArg string
	InFuture    bool // true when inside a future(|| { ... }) callback
	IsChained   bool // true when called on a property/chain like .users.push() or t.arr.push()
}

type ReturnCheck struct {
	Line     int
	Col      int
	Got      string
	Expected string
}

type PropAccess struct {
	Receiver  string
	Name      string
	Line      int
	Col       int
	IsAssign  bool
	ValueType string
	Optional  bool
}

type TypeInstKey struct {
	Name      string
	Line      int
	Col       int
	ValueType string
}

type TypeInst struct {
	Name       string
	Line       int
	Col        int
	Keys       []TypeInstKey
	ReturnType string
}

type BinOp struct {
	Op    string
	Left  string // inferred type of left operand (e.g. "int", "str", "any")
	Right string // inferred type of right operand
	Line  int
	Col   int
}

type UnknownVar struct {
	Name string
	Line int
	Col  int
}

type Regex struct {
	Pattern string
	Flags   string
	Line    int
	Col     int
}

type StorageState uint8

const (
	StorageUnknown  StorageState = iota // .id() -> (nil | int)
	StorageUnstored                     // .id() -> nil
	StorageStored                       // .id() -> int
)

func (e Error) String() string {
	return fmt.Sprintf("%d:%d: %s", e.Line, e.Col, e.Message)
}

type Parser struct {
	toks               []lexer.Token
	pos                int
	Errors             []Error
	Calls              []Call
	Props              []PropAccess
	BinOps             []BinOp
	TypeInsts          []TypeInst
	ReturnChecks       []ReturnCheck
	UnknownVars        []UnknownVar
	StubModules        map[string]bool
	Regexes            []Regex
	scopes             []map[string]string
	storageScopes      []map[string]StorageState
	lastStorage        StorageState
	returnStack        []string
	returnTypeFn       func(name string) string
	methodReturnTypeFn func(recv, name string) string
	propTypeFn         func(recv, prop string) string
	isCustomTypeFn     func(name string) bool
	rootType           string
	inFuture           int
	closureDefaults    []string
	modules            map[string]bool
	pathTypes          map[string]string
}

func ParseWithTypes(src string, returnTypeFn func(name string) string) (*Parser, error) {
	toks, err := lexer.Tokenize(src)
	p := &Parser{
		toks:          toks,
		scopes:        []map[string]string{{}}, // root scope
		storageScopes: []map[string]StorageState{{}},
		returnTypeFn:  returnTypeFn,
	}
	if err != nil {
		if len(toks) > 0 {
			last := toks[len(toks)-1]
			p.errorf(last.Line, last.Col, "%s", last.Literal)
		}
		return p, err
	}
	p.parseProgram()
	return p, nil
}

func ParseWithMethodTypes(
	src string,
	returnTypeFn func(name string) string,
	methodReturnTypeFn func(recv, name string) string,
) (*Parser, error) {
	toks, err := lexer.Tokenize(src)
	p := &Parser{
		toks:               toks,
		scopes:             []map[string]string{{}},
		storageScopes:      []map[string]StorageState{{}},
		returnTypeFn:       returnTypeFn,
		methodReturnTypeFn: methodReturnTypeFn,
	}
	if err != nil {
		if len(toks) > 0 {
			last := toks[len(toks)-1]
			p.errorf(last.Line, last.Col, "%s", last.Literal)
		}
		return p, err
	}
	p.parseProgram()
	return p, nil
}

type Options struct {
	ReturnTypeFn       func(name string) string
	MethodReturnTypeFn func(recv, name string) string
	PropTypeFn         func(recv, prop string) string
	IsCustomTypeFn     func(name string) bool
	ExpectedReturn     string
	InitialVars        map[string]string
	Modules            map[string]bool
	StubModules        map[string]bool
	RootType           string
	ClosureDefaults    []string
}

func ParseWithOptions(src string, opts Options) (*Parser, error) {
	toks, err := lexer.Tokenize(src)
	p := &Parser{
		toks:          toks,
		scopes:        []map[string]string{{}},
		storageScopes: []map[string]StorageState{{}},

		returnTypeFn:       opts.ReturnTypeFn,
		methodReturnTypeFn: opts.MethodReturnTypeFn,
		propTypeFn:         opts.PropTypeFn,
		isCustomTypeFn:     opts.IsCustomTypeFn,
		rootType:           opts.RootType,
		closureDefaults:    opts.ClosureDefaults,
		modules:            opts.Modules,
		StubModules:        opts.StubModules,
	}
	for name, typ := range opts.InitialVars {
		p.setVar(name, typ)
	}
	if opts.ExpectedReturn != "" {
		p.returnStack = []string{opts.ExpectedReturn}
	}
	if err != nil {
		if len(toks) > 0 {
			last := toks[len(toks)-1]
			p.errorf(last.Line, last.Col, "%s", last.Literal)
		}
		return p, err
	}
	p.parseProgram()
	return p, nil
}

func (p *Parser) pushScope() {
	p.scopes = append(p.scopes, map[string]string{})
	p.storageScopes = append(p.storageScopes, map[string]StorageState{})
}

func (p *Parser) popScope() {
	if len(p.scopes) > 1 {
		p.scopes = p.scopes[:len(p.scopes)-1]
	}
	if len(p.storageScopes) > 1 {
		p.storageScopes = p.storageScopes[:len(p.storageScopes)-1]
	}
}

func (p *Parser) setVar(name, typ string) {
	if typ == "" {
		return
	}
	p.scopes[len(p.scopes)-1][name] = typ
}

func (p *Parser) lookupVar(name string) string {
	for i := len(p.scopes) - 1; i >= 0; i-- {
		if typ, ok := p.scopes[i][name]; ok {
			return typ
		}
	}
	return ""
}

func (p *Parser) setStorage(name string, state StorageState) {
	if name == "" || len(p.storageScopes) == 0 {
		return
	}
	p.storageScopes[len(p.storageScopes)-1][name] = state
}

func (p *Parser) lookupStorage(name string) StorageState {
	for i := len(p.storageScopes) - 1; i >= 0; i-- {
		if state, ok := p.storageScopes[i][name]; ok {
			return state
		}
	}
	return StorageUnknown
}

func (p *Parser) peek() lexer.Token {
	if p.pos >= len(p.toks) {
		return lexer.Token{Kind: lexer.EOF}
	}
	return p.toks[p.pos]
}

func (p *Parser) advance() lexer.Token {
	t := p.peek()
	if p.pos < len(p.toks) {
		p.pos++
	}
	return t
}

func (p *Parser) prev() lexer.Token {
	if p.pos <= 0 || len(p.toks) == 0 {
		return lexer.Token{}
	}
	if p.pos > len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[p.pos-1]
}

func (p *Parser) match(kinds ...lexer.Kind) bool {
	k := p.peek().Kind
	for _, want := range kinds {
		if k == want {
			p.pos++
			return true
		}
	}
	return false
}

func (p *Parser) expect(kind lexer.Kind, msg string) (lexer.Token, bool) {
	t := p.peek()
	if t.Kind == kind {
		p.pos++
		return t, true
	}
	p.errorf(t.Line, t.Col, "%s (got %q)", msg, t.Literal)
	return t, false
}

func (p *Parser) errorf(line, col int, format string, args ...any) {
	p.Errors = append(p.Errors, Error{
		Line:    line,
		Col:     col,
		Message: fmt.Sprintf(format, args...),
	})
}

// syncStatement skips tokens until the next ';', '}', or EOF.
func (p *Parser) syncStatement() {
	for p.peek().Kind != lexer.EOF {
		if p.peek().Kind == lexer.Semi || p.peek().Kind == lexer.RBrace {
			return
		}
		p.advance()
	}
}

type typeNarrowing struct {
	varName    string
	stripTypes []string
	negated    bool
	exactMatch bool
	narrowTo   bool
}

type typeGuard struct {
	types      []string
	exactMatch bool // true: negative branch may strip these types; false: refinement only (e.g. is_email, is_nan)
}

var typeGuardMap = map[string]typeGuard{
	// Exact type guards (safe to strip in the negated/else branch)
	"is_array":    {types: []string{"list", "tuple"}, exactMatch: true},
	"is_bool":     {types: []string{"bool"}, exactMatch: true},
	"is_bytes":    {types: []string{"bytes"}, exactMatch: true},
	"is_closure":  {types: []string{"closure"}, exactMatch: true},
	"is_datetime": {types: []string{"datetime"}, exactMatch: true},
	"is_enum":     {types: []string{"enum"}, exactMatch: true},
	"is_err":      {types: []string{"error"}, exactMatch: true},
	"is_float":    {types: []string{"float"}, exactMatch: true},
	"is_future":   {types: []string{"future"}, exactMatch: true},
	"is_int":      {types: []string{"int"}, exactMatch: true},
	"is_list":     {types: []string{"list"}, exactMatch: true},
	"is_module":   {types: []string{"module"}, exactMatch: true},
	"is_mpdata":   {types: []string{"mpdata"}, exactMatch: true},
	"is_nil":      {types: []string{"nil"}, exactMatch: true},
	"is_raw":      {types: []string{"str", "bytes", "mpdata"}, exactMatch: true},
	"is_regex":    {types: []string{"regex"}, exactMatch: true},
	"is_room":     {types: []string{"room"}, exactMatch: true},
	"is_set":      {types: []string{"set"}, exactMatch: true},
	"is_str":      {types: []string{"str"}, exactMatch: true},
	"is_task":     {types: []string{"task"}, exactMatch: true},
	"is_template": {types: []string{"template"}, exactMatch: true},
	"is_thing":    {types: []string{"thing"}, exactMatch: true},
	"is_timeval":  {types: []string{"timeval"}, exactMatch: true},
	"is_tuple":    {types: []string{"tuple"}, exactMatch: true},

	// Refinement guards (narrow positive branch, don't strip in negative/else branch)
	"is_ascii":     {types: []string{"str"}, exactMatch: false},
	"is_email":     {types: []string{"str"}, exactMatch: false},
	"is_inf":       {types: []string{"float"}, exactMatch: false},
	"is_nan":       {types: []string{"float"}, exactMatch: false},
	"is_tel":       {types: []string{"str"}, exactMatch: false},
	"is_time_zone": {types: []string{"str"}, exactMatch: false},
	"is_url":       {types: []string{"str"}, exactMatch: false},
	"is_utf8":      {types: []string{"str"}, exactMatch: false},
}

func (p *Parser) peekGuardPath(off int) (path string, nextOff int, ok bool) {
	tok := p.peekAt(off)
	if tok.Kind != lexer.Ident {
		return "", off, false
	}
	path = tok.Literal
	off++
	for p.peekAt(off).Kind == lexer.Dot && p.peekAt(off+1).Kind == lexer.Ident {
		path += "." + p.peekAt(off+1).Literal
		off += 2
	}
	return path, off, true
}

func (p *Parser) peekTypeGuard() (typeNarrowing, bool) {
	off := 0
	negated := false
	if p.peekAt(off).Kind == lexer.Bang {
		negated = true
		off++
	}
	fn := p.peekAt(off)

	// Handle `'TypeName' == type(x)` and `'TypeName' != type(x)` (including dotted paths like `t.x`)
	if fn.Kind == lexer.String && !negated {
		if (p.peekAt(off+1).Kind == lexer.Eq || p.peekAt(off+1).Kind == lexer.NotEq) &&
			p.peekAt(off+2).Kind == lexer.Ident && p.peekAt(off+2).Literal == "type" &&
			p.peekAt(off+3).Kind == lexer.LParen {
			if path, nextOff, ok := p.peekGuardPath(off + 4); ok &&
				p.peekAt(nextOff).Kind == lexer.RParen &&
				isGuardEnd(p.peekAt(nextOff+1).Kind) {
				return typeNarrowing{
					varName:    path,
					stripTypes: []string{strings.Trim(fn.Literal, `'"`)},
					negated:    p.peekAt(off+1).Kind == lexer.NotEq,
					exactMatch: true,
				}, true
			}
		}
		return typeNarrowing{}, false
	}

	if fn.Kind != lexer.Ident {
		return typeNarrowing{}, false
	}

	// Handle `type(x) == 'TypeName'` and `type(x) != 'TypeName'` (including dotted paths like `t.x`)
	if fn.Literal == "type" && !negated {
		if p.peekAt(off+1).Kind == lexer.LParen {
			if path, nextOff, ok := p.peekGuardPath(off + 2); ok &&
				p.peekAt(nextOff).Kind == lexer.RParen &&
				(p.peekAt(nextOff+1).Kind == lexer.Eq || p.peekAt(nextOff+1).Kind == lexer.NotEq) &&
				p.peekAt(nextOff+2).Kind == lexer.String &&
				isGuardEnd(p.peekAt(nextOff+3).Kind) {
				return typeNarrowing{
					varName:    path,
					stripTypes: []string{strings.Trim(p.peekAt(nextOff+2).Literal, `'"`)},
					negated:    p.peekAt(nextOff+1).Kind == lexer.NotEq,
					exactMatch: true,
				}, true
			}
		}
		return typeNarrowing{}, false
	}

	guardType, ok := typeGuardMap[fn.Literal]
	if !ok {
		return typeNarrowing{}, false
	}
	if p.peekAt(off+1).Kind != lexer.LParen {
		return typeNarrowing{}, false
	}
	path, nextOff, ok := p.peekGuardPath(off + 2)
	if !ok || p.peekAt(nextOff).Kind != lexer.RParen {
		return typeNarrowing{}, false
	}
	// Make sure the guard is the entire condition, not `is_nil(x) || ...`
	if !isGuardEnd(p.peekAt(nextOff + 1).Kind) {
		return typeNarrowing{}, false
	}

	return typeNarrowing{
		varName:    path,
		stripTypes: guardType.types,
		negated:    negated,
		exactMatch: guardType.exactMatch,
	}, true
}

func isGuardEnd(k lexer.Kind) bool {
	return k == lexer.RParen || k == lexer.Comma
}

func (p *Parser) peekTypeAssert() (typeNarrowing, bool) {
	// Expect: ( <path> , ...
	if p.peekAt(0).Kind != lexer.LParen {
		return typeNarrowing{}, false
	}
	varName, off, ok := p.peekGuardPath(1)
	if !ok || p.peekAt(off).Kind != lexer.Comma {
		return typeNarrowing{}, false
	}
	off++ // past ','

	// Form 1: type_assert(t.x, 'User') or type_assert(t.x, 'User', 'msg')
	if p.peekAt(off).Kind == lexer.String {
		return typeNarrowing{
			varName:    varName,
			stripTypes: []string{strings.Trim(p.peekAt(off).Literal, `'"`)},
			exactMatch: true,
		}, true
	}

	// Form 2: type_assert(t.x, ['int', 'float']) or type_assert(t.x, ['int', 'float'], 'msg')
	if p.peekAt(off).Kind == lexer.LBracket {
		var types []string
		off++ // past '['
		for {
			tok := p.peekAt(off)
			if tok.Kind == lexer.RBracket {
				break
			}
			if tok.Kind != lexer.String {
				return typeNarrowing{}, false
			}
			types = append(types, strings.Trim(tok.Literal, `'"`))
			off++
			if p.peekAt(off).Kind == lexer.Comma {
				off++
				continue
			}
			if p.peekAt(off).Kind == lexer.RBracket {
				break
			}
			return typeNarrowing{}, false
		}
		if len(types) == 0 {
			return typeNarrowing{}, false
		}
		return typeNarrowing{
			varName:    varName,
			stripTypes: types,
			exactMatch: true,
		}, true
	}

	return typeNarrowing{}, false
}

func (p *Parser) peekAssertGuard() (typeNarrowing, bool) {
	if p.peekAt(0).Kind != lexer.LParen {
		return typeNarrowing{}, false
	}
	savedPos := p.pos
	p.advance() // '('
	guard, ok := p.peekTypeGuard()
	p.pos = savedPos
	return guard, ok
}

func (p *Parser) peekBinOpGuard() (typeNarrowing, bool) {
	off := 0
	negated := false
	if p.peekAt(off).Kind == lexer.Bang {
		negated = true
		off++
	}
	tok := p.peekAt(off)

	// `'T' == type(path)` or `'T' != type(path)`
	if tok.Kind == lexer.String && !negated {
		op := p.peekAt(off + 1)
		if (op.Kind == lexer.Eq || op.Kind == lexer.NotEq) &&
			p.peekAt(off+2).Kind == lexer.Ident && p.peekAt(off+2).Literal == "type" &&
			p.peekAt(off+3).Kind == lexer.LParen {
			if path, nextOff, ok := p.peekGuardPath(off + 4); ok &&
				p.peekAt(nextOff).Kind == lexer.RParen {
				return typeNarrowing{
					varName:    path,
					stripTypes: []string{unquoteTypeLiteral(tok.Literal)},
					negated:    op.Kind == lexer.NotEq,
					exactMatch: true,
					narrowTo:   true,
				}, true
			}
		}
		return typeNarrowing{}, false
	}

	if tok.Kind != lexer.Ident {
		return typeNarrowing{}, false
	}

	// `type(path) == 'T'` or `type(path) != 'T'`
	if tok.Literal == "type" && !negated {
		if p.peekAt(off+1).Kind == lexer.LParen {
			if path, nextOff, ok := p.peekGuardPath(off + 2); ok &&
				p.peekAt(nextOff).Kind == lexer.RParen {
				op := p.peekAt(nextOff + 1)
				lit := p.peekAt(nextOff + 2)
				if (op.Kind == lexer.Eq || op.Kind == lexer.NotEq) && lit.Kind == lexer.String {
					return typeNarrowing{
						varName:    path,
						stripTypes: []string{unquoteTypeLiteral(lit.Literal)},
						negated:    op.Kind == lexer.NotEq,
						exactMatch: true,
						narrowTo:   true,
					}, true
				}
			}
		}
		return typeNarrowing{}, false
	}

	guardType, ok := typeGuardMap[tok.Literal]
	if !ok {
		return typeNarrowing{}, false
	}
	if p.peekAt(off+1).Kind != lexer.LParen {
		return typeNarrowing{}, false
	}
	path, nextOff, ok := p.peekGuardPath(off + 2)
	if !ok || p.peekAt(nextOff).Kind != lexer.RParen {
		return typeNarrowing{}, false
	}
	return typeNarrowing{
		varName:    path,
		negated:    negated,
		stripTypes: guardType.types,
		exactMatch: guardType.exactMatch,
	}, true
}

func (p *Parser) joinTokens(start, end int) string {
	s := ""
	for i := start; i < end; i++ {
		s += p.toks[i].Literal
	}
	return s
}

func (p *Parser) peekAt(offset int) lexer.Token {
	if p.pos+offset >= len(p.toks) {
		return lexer.Token{Kind: lexer.EOF}
	}
	return p.toks[p.pos+offset]
}

func (p *Parser) peekNext() lexer.Token {
	if p.pos+1 >= len(p.toks) {
		return lexer.Token{Kind: lexer.EOF}
	}
	return p.toks[p.pos+1]
}

// peekListLiteralStrings returns the string literal elements of a flat list
// literal `[...]` starting at p.pos, returning (items, true) only when the
// entire argument is a list literal composed solely of string literals.
func (p *Parser) peekListLiteralStrings() ([]string, bool) {
	if p.peekAt(0).Kind != lexer.LBracket {
		return nil, false
	}
	var items []string
	expectItem := true
	for off := 1; ; off++ {
		tok := p.peekAt(off)
		if tok.Kind == lexer.EOF {
			return nil, false
		}
		if tok.Kind == lexer.RBracket {
			next := p.peekAt(off + 1).Kind
			if next != lexer.Comma && next != lexer.RParen {
				return nil, false
			}
			return items, true
		}
		if expectItem {
			if tok.Kind != lexer.String {
				return nil, false
			}
			items = append(items, strings.Trim(tok.Literal, `'"`))
			expectItem = false
			continue
		}
		if tok.Kind != lexer.Comma {
			return nil, false
		}
		expectItem = true
	}
}

func (p *Parser) setPathType(path, typ string) {
	if typ == "" {
		return
	}
	if p.pathTypes == nil {
		p.pathTypes = make(map[string]string)
	}
	p.pathTypes[path] = typ
}

func (p *Parser) lookupPathType(path string) (string, bool) {
	if p.pathTypes == nil {
		return "", false
	}
	t, ok := p.pathTypes[path]
	return t, ok
}

func (p *Parser) restorePathType(path, prev string, existed bool) {
	if p.pathTypes == nil {
		return
	}
	if existed {
		p.pathTypes[path] = prev
	} else {
		delete(p.pathTypes, path)
	}
}

func (p *Parser) lookupVarOrPath(path string) string {
	if t, ok := p.lookupPathType(path); ok && t != "" {
		return t
	}
	if t := p.lookupVar(path); t != "" {
		return t
	}
	dot := strings.IndexByte(path, '.')
	if dot < 0 || p.propTypeFn == nil {
		return ""
	}
	typ := p.lookupVar(path[:dot])
	if typ == "" {
		return ""
	}
	for _, seg := range strings.Split(path[dot+1:], ".") {
		typ = p.propTypeFn(typ, seg)
		if typ == "" {
			return ""
		}
	}
	return typ
}
