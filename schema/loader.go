package schema

import (
	"fmt"
	"os"
	"slices"

	"github.com/vmihailenco/msgpack/v5"
)

// LoadFile decodes a single .mp snapshot dumped from interfaces(...).
func LoadFile(path string) (*Interfaces, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var out Interfaces
	if err := msgpack.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	return &out, nil
}

// SaveFile encodes interfaces as msgpack and writes them to path.
func SaveFile(path string, ifaces *Interfaces) error {
	data, err := msgpack.Marshal(ifaces)
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// Merge combines multiple downloaded section .mp files (e.g., builtins.mp + collection.mp).
func Merge(dst, src *Interfaces) {
	if dst.Version == "" {
		dst.Version = src.Version
	}
	if dst.Scope == "" {
		dst.Scope = src.Scope
	}
	if src.Root != nil {
		dst.Root = src.Root
	}
	if src.Builtins != nil {
		dst.Builtins = src.Builtins
	}
	for k, v := range src.Types {
		if dst.Types == nil {
			dst.Types = map[string]*TypeDef{}
		}
		dst.Types[k] = v
	}
	for _, name := range src.WPONames {
		if !slices.Contains(dst.WPONames, name) {
			dst.WPONames = append(dst.WPONames, name)
		}
	}
	for k, v := range src.Enums {
		if dst.Enums == nil {
			dst.Enums = map[string]*EnumDef{}
		}
		dst.Enums[k] = v
	}
	for k, v := range src.Funcs {
		if dst.Funcs == nil {
			dst.Funcs = map[string]*Callable{}
		}
		dst.Funcs[k] = v
	}
	for k, v := range src.Procedures {
		if dst.Procedures == nil {
			dst.Procedures = map[string]*Callable{}
		}
		dst.Procedures[k] = v
	}
}
