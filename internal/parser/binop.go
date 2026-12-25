package parser

import (
	"fmt"
)

func CheckBinOp(op, left, right string) (string, bool) {
	if op == "==" || op == "!=" {
		return "bool", true
	}

	// Skip when either side is unknown or dynamic.
	if left == "" || right == "" || left == "any" || right == "any" {
		return "any", true
	}

	if members, ok := UnwrapUnion(left); ok {
		for _, m := range members {
			if res, ok := CheckBinOp(op, m, right); ok {
				return res, true
			}
		}
		return "", false
	}
	if members, ok := UnwrapUnion(right); ok {
		for _, m := range members {
			if res, ok := CheckBinOp(op, left, m); ok {
				return res, true
			}
		}
		return "", false
	}

	isNum := func(t string) bool { return t == "int" || t == "float" }
	isSet := func(t string) bool {
		base, _ := SplitGeneric(t)
		return base == "set"
	}

	switch op {
	case "+":
		isIntLike := func(t string) bool { return t == "int" || t == "bool" }
		isNumOrBool := func(t string) bool { return isNum(t) || t == "bool" }
		isStrOrBytes := func(t string) bool { return t == "str" || t == "bytes" }

		if isIntLike(left) && isIntLike(right) {
			return "int", true
		}
		if isNumOrBool(left) && isNumOrBool(right) {
			return "float", true
		}
		if isStrOrBytes(left) && isStrOrBytes(right) {
			if left == "bytes" && right == "bytes" {
				return "bytes", true
			}
			// In ThingsDB, ti_raw_cat creates a TI_VAL_STR whenever either side is a str/name
			return "str", true
		}
		return "", false

	case "-":
		isIntLike := func(t string) bool { return t == "int" || t == "bool" }
		isNumOrBool := func(t string) bool { return isNum(t) || t == "bool" }

		if isIntLike(left) && isIntLike(right) {
			return "int", true
		}
		if isNumOrBool(left) && isNumOrBool(right) {
			return "float", true
		}
		if isSet(left) && isSet(right) {
			return left, true
		}
		return "", false

	case "*":
		isIntLike := func(t string) bool { return t == "int" || t == "bool" }
		isNumOrBool := func(t string) bool { return isNum(t) || t == "bool" }

		if isIntLike(left) && isIntLike(right) {
			return "int", true
		}
		if isNumOrBool(left) && isNumOrBool(right) {
			return "float", true
		}
		return "", false

	case "/":
		isIntLike := func(t string) bool { return t == "int" || t == "bool" }
		isNumOrBool := func(t string) bool { return isNum(t) || t == "bool" }

		if isIntLike(left) && isIntLike(right) {
			return "int", true
		}
		if isNumOrBool(left) && isNumOrBool(right) {
			return "float", true
		}
		return "", false

	case "%":
		isNumOrBool := func(t string) bool { return isNum(t) || t == "bool" }

		if isNumOrBool(left) && isNumOrBool(right) {
			return "int", true
		}
		return "", false

	case "|", "&", "^":
		isIntLike := func(t string) bool { return t == "int" || t == "bool" }

		if isIntLike(left) && isIntLike(right) {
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
		isIntLike := func(t string) bool { return t == "int" || t == "bool" }

		if isIntLike(left) && isIntLike(right) {
			return "int", true
		}
		return "", false

	case "<=", "<", ">=", ">", "<=>":
		isNumOrBool := func(t string) bool { return isNum(t) || t == "bool" }
		isStrOrBytes := func(t string) bool { return t == "str" || t == "bytes" }
		isDateTime := func(t string) bool { return t == "datetime" || t == "timeval" }

		res := "bool"
		if op == "<=>" {
			res = "int"
		}

		if isNumOrBool(left) && isNumOrBool(right) {
			return res, true
		}
		if isStrOrBytes(left) && isStrOrBytes(right) {
			return res, true
		}
		if isDateTime(left) && isDateTime(right) {
			return res, true
		}
		if isSet(left) && isSet(right) {
			return res, true
		}
		if left == "uuid" && right == "uuid" {
			return res, true
		}
		return "", false

	case "&&", "||":
		if left == right {
			return left, true
		}
		if left == "" || right == "" || left == "any" || right == "any" {
			return "any", true
		}
		return fmt.Sprintf("(%s | %s)", left, right), true
	}
	return "any", true
}
