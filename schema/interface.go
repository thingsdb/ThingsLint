package schema

const SupportedSchemaVersion = 1

type Interfaces struct {
	Schema     uint8                 `msgpack:"schema"`
	Version    string                `msgpack:"version"`
	Scope      string                `msgpack:"scope"`
	Root       *Root                 `msgpack:"root,omitempty"`
	Types      map[string]*TypeDef   `msgpack:"types,omitempty"`
	WPONames   []string              `msgpack:"wpo_names,omitempty"`
	Enums      map[string]*EnumDef   `msgpack:"enums,omitempty"`
	Funcs      map[string]*Callable  `msgpack:"funcs,omitempty"`
	Procedures map[string]*Callable  `msgpack:"procedures,omitempty"`
	Modules    map[string]*ModuleDef `msgpack:"modules,omitempty" json:"modules,omitempty"`
	Builtins   *Builtins             `msgpack:"builtins,omitempty"`
}

type Root struct {
	Kind string            `msgpack:"kind"`           // "thing" or "type"
	Name string            `msgpack:"name,omitempty"` // when kind == "type"
	Type string            `msgpack:"type,omitempty"` // when restricted thing
	Keys map[string]string `msgpack:"keys,omitempty"` // when plain thing
}

type TypeDef struct {
	Kind     string               `msgpack:"kind"`
	Name     string               `msgpack:"name"`
	Fields   map[string]string    `msgpack:"fields,omitempty"`
	ROFields []string             `msgpack:"ro_fields,omitempty"`
	IDField  string               `msgpack:"id_field,omitempty"`
	Methods  map[string]*Callable `msgpack:"methods,omitempty"`
}

type EnumDef struct {
	Kind    string               `msgpack:"kind"` // "enum"
	Name    string               `msgpack:"name"`
	Type    string               `msgpack:"type"`
	Default string               `msgpack:"default"`
	Members map[string]any       `msgpack:"members"`
	Methods map[string]*Callable `msgpack:"methods"`
}

type ModuleDef struct {
	Kind    string               `msgpack:"kind" json:"kind"`
	Name    string               `msgpack:"name" json:"name"`
	Methods map[string]*Callable `msgpack:"methods,omitempty" json:"methods,omitempty"`
}

type Builtins struct {
	Types     map[string]*BuiltinType `msgpack:"types"`
	Functions map[string]*Callable    `msgpack:"functions"`
	Constants map[string]string       `msgpack:"constants"`
}

type BuiltinType struct {
	Kind    string               `msgpack:"kind"` // "builtin_type"
	Name    string               `msgpack:"name"`
	Methods map[string]*Callable `msgpack:"methods"`
}

type Callable struct {
	Kind    string  `msgpack:"kind"` // "method", "func", "procedure", "builtin_function"
	Name    string  `msgpack:"name"`
	Owner   string  `msgpack:"owner,omitempty"`
	Params  []Param `msgpack:"params"`
	Returns string  `msgpack:"returns"`
	WSE     bool    `msgpack:"wse"`
}

type Param struct {
	Name     string `msgpack:"name"`
	Type     string `msgpack:"type"`
	Optional bool   `msgpack:"optional,omitempty"`
	Variadic bool   `msgpack:"variadic,omitempty"` // true only for built-in methods/functions like list.push(val...)
}
