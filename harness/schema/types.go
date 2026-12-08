// Package schema is JSON Schema validation (drafts 2020-12 and 7): Compile
// builds a schema into plain closures once. The builders return plain JSON
// Schema objects.
//
// Values are JSON values as encoding/json decodes them: nil, bool, numbers,
// string, []any and map[string]any. Any Go integer or float, and
// json.Number, is a number.
package schema

// JsonSchema is a JSON Schema: true, false or a schema object
// (map[string]any). Schemas come from tool definitions, MCP servers and
// other untrusted sources, so Compile reads every keyword defensively.
type JsonSchema = any

// FormatCheck reports whether a string has the format.
type FormatCheck func(value string) bool

// CompileOptions are the options of Compile.
type CompileOptions struct {
	// Draft is the draft whose semantics apply: "2020-12" (default) or "7".
	Draft string
	// Formats are the format checks by name. Without them `format` is an
	// annotation, as draft 2020-12 specifies. The standard formats are
	// Formats.
	Formats map[string]FormatCheck
	// Schemas are schema documents by URI, for $refs to other documents.
	Schemas map[string]JsonSchema
	// Coerce adds Coerce and Parse to the validator, for loosely typed input.
	Coerce bool
	// UnresolvedRefs is what a $ref that names nothing (a missing
	// definition, a document not in Schemas) does: "throw" (default) makes
	// Compile fail; "reject" compiles it as false, so only values at that
	// place fail, with the error "unresolved reference".
	UnresolvedRefs string
}

// ParseResult is the result of Parse and Validate: the value when it is
// valid, else its errors.
type ParseResult struct {
	OK     bool
	Value  any
	Errors []ValidationError
}

// ValidationError is one failure of a value: where it is (a JSON Pointer, ""
// for the value itself), the failing keyword and a message.
type ValidationError struct {
	Path    string `json:"path"`
	Keyword string `json:"keyword"`
	Message string `json:"message"`
}

// SchemaObject is a schema object as Compile reads it: any keyword, of any
// value, checked where it is used.
type SchemaObject = map[string]any

// Check is a compiled boolean check.
type Check func(value any) bool
