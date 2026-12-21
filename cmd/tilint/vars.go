package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
)

func loadVarsFile(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}

	out := make(map[string]string, len(raw))
	for k, v := range raw {
		out[k] = inferJSONType(v)
	}
	return out, nil
}

func inferJSONType(v any) string {
	switch x := v.(type) {
	case nil:
		return "nil"
	case bool:
		return "bool"
	case string:
		return "str"
	case json.Number:
		s := x.String()
		if !strings.ContainsAny(s, ".eE") {
			return "int"
		}
		return "float"
	case []any:
		if len(x) == 0 {
			return "list"
		}
		elem := inferJSONType(x[0])
		for _, item := range x[1:] {
			if inferJSONType(item) != elem {
				return "list"
			}
		}
		return "list<" + elem + ">"
	case map[string]any:
		return "thing"
	default:
		return "any"
	}
}
