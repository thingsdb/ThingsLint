package lint

type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

var defaultSeverities = map[string]Severity{
	// Errors — will fail or behave incorrectly in ThingsDB
	CodeUnsupportedSchema:    SeverityError,
	CodeSyntaxError:          SeverityError,
	CodeUnknownProperty:      SeverityError,
	CodeReadOnlyAssign:       SeverityError,
	CodeInvalidBinOp:         SeverityError,
	CodeReturnTypeMismatch:   SeverityError,
	CodeWPOInstantiate:       SeverityError,
	CodeIDFieldAssign:        SeverityError,
	CodeEmptyEnum:            SeverityError,
	CodeUnknownEnumMember:    SeverityError,
	CodeUnknownType:          SeverityError,
	CodeUnknownWrapTarget:    SeverityError,
	CodeUnknownFunction:      SeverityError,
	CodeUnknownMethod:        SeverityError,
	CodeWrongArity:           SeverityError,
	CodeTypeMismatch:         SeverityError,
	CodeWSEInNonWSE:          SeverityError,
	CodeWSEMissingBang:       SeverityError,
	CodeUnknownVar:           SeverityError,
	CodeUnionMemberAccess:    SeverityError,
	CodeClosureArityMismatch: SeverityError,
	CodeInvalidName:          SeverityError,
	CodeInvalidRegex:         SeverityError,

	// Warnings — risky or deprecated, but still runs
	CodeDeprecated:      SeverityWarning,
	CodeModTypeSchema:   SeverityWarning,
	CodeNonMsgpackInput: SeverityWarning,

	// Info — style / cleanup suggestion
	CodePreferDirectSyntax: SeverityInfo,
}

func SeverityForCode(code string) Severity {
	if s, ok := defaultSeverities[code]; ok {
		return s
	}
	return SeverityWarning
}
