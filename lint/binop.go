package lint

import "github.com/thingsdb/ThingsLint/internal/parser"

func checkBinOp(op, left, right string) (string, bool) {
	// Skip when either side is unknown or dynamic.
	if left == "" || right == "" || left == "any" || right == "any" {
		return "any", true
	}

	if members, ok := parser.UnwrapUnion(left); ok {
		for _, m := range members {
			if res, ok := checkBinOp(op, m, right); ok {
				return res, true
			}
		}
		return "", false
	}
	if members, ok := parser.UnwrapUnion(right); ok {
		for _, m := range members {
			if res, ok := checkBinOp(op, left, m); ok {
				return res, true
			}
		}
		return "", false
	}

	isNum := func(t string) bool { return t == "int" || t == "float" }
	isSet := func(t string) bool {
		base, _ := parser.SplitGeneric(t)
		return base == "set"
	}

	switch op {
	case "+":
		if left == "int" && right == "int" {
			return "int", true
		}
		if isNum(left) && isNum(right) {
			return "float", true
		}
		if left == "str" && right == "str" {
			return "str", true
		}
		if left == "bytes" && right == "bytes" {
			return "bytes", true
		}
		return "", false

	case "-":
		if left == "int" && right == "int" {
			return "int", true
		}
		if isNum(left) && isNum(right) {
			return "float", true
		}
		if isSet(left) && isSet(right) {
			return left, true
		}
		return "", false

	case "*":
		if left == "int" && right == "int" {
			return "int", true
		}
		if isNum(left) && isNum(right) {
			return "float", true
		}
		if (left == "str" && right == "int") || (left == "int" && right == "str") {
			return "str", true
		}
		return "", false

	case "/":
		if isNum(left) && isNum(right) {
			return "float", true
		}
		return "", false

	case "%":
		if left == "int" && right == "int" {
			return "int", true
		}
		if isNum(left) && isNum(right) {
			return "float", true
		}
		return "", false

	case "|", "&", "^":
		if left == "int" && right == "int" {
			return "int", true
		}
		if isSet(left) && isSet(right) {
			if left == right {
				return left, true
			}
			return "set", true
		}
		return "", false

	case "<<", ">>":
		if left == "int" && right == "int" {
			return "int", true
		}
		return "", false

	case "<=", "<", ">=", ">":
		if isNum(left) && isNum(right) {
			return "bool", true
		}
		if left == "str" && right == "str" {
			return "bool", true
		}
		if left == "bytes" && right == "bytes" {
			return "bool", true
		}
		if isSet(left) && isSet(right) {
			return "bool", true
		}
		return "", false

	case "==", "!=", "&&", "||":
		return "bool", true

	case "<=>":
		return "int", true
	}

	return "any", true
}
