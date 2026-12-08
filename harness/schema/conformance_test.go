package schema_test

import (
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/schema"
)

// The official JSON-Schema-Test-Suite, drafts 2020-12 and 7: every test,
// including optional and format tests. A test listed in knownFailures must
// fail; when one starts passing, remove it from the list.

var knownFailures = map[string]bool{
	// Vocabularies switched off by a custom meta-schema are not supported.
	"draft2020-12/vocabulary > schema that uses custom metaschema with with no validation vocabulary > no validation: invalid number, but it still validates": true,
	"draft2020-12/optional/format-assertion > schema that uses custom metaschema with format-assertion: false > format-assertion: false: invalid string":      true,
	"draft2020-12/optional/format-assertion > schema that uses custom metaschema with format-assertion: true > format-assertion: true: invalid string":        true,
	// A $ref to a document of another draft is evaluated with the compile's draft.
	"draft2020-12/optional/cross-draft > refs to historic drafts are processed as historic drafts > first item not a string is valid": true,
	"draft7/optional/cross-draft > refs to future drafts are processed as future drafts > missing bar is invalid":                     true,
	// contentMediaType and contentEncoding are annotations.
	"draft7/optional/content > validation of string-encoded content based on media type > an invalid JSON document":             true,
	"draft7/optional/content > validation of binary string-encoding > an invalid base64 string (% is not a valid character)":    true,
	"draft7/optional/content > validation of binary-encoded media type documents > a validly-encoded invalid JSON document":     true,
	"draft7/optional/content > validation of binary-encoded media type documents > an invalid base64 string that is valid JSON": true,
}

// skipped are tests that cannot pass in Go, with the reason.
var skipped = map[string]string{}

func init() {
	for _, draft := range []string{"draft2020-12", "draft7"} {
		format := draft + "/optional/format/"
		skipped[format+"ecmascript-regex > ECMA 262 named groups and backreferences are valid > an ECMA 262 named backreference \\k<name>"] = "RE2 has no backreferences"
		skipped[format+"ecmascript-regex > ECMA 262 lookbehind is valid, including variable width > a variable-width lookbehind (ES2018)"] = "RE2 has no lookbehind"
	}
}

func TestConformance(t *testing.T) {
	schemas := suiteSchemas(t)
	for _, file := range suiteFiles(t) {
		// Format tests assert formats; everywhere else format is an
		// annotation, as draft 2020-12 specifies.
		options := schema.CompileOptions{Draft: file.draft, Schemas: schemas}
		if strings.Contains(file.name, "/optional/format/") {
			options.Formats = schema.Formats
		}
		t.Run(file.name, func(t *testing.T) {
			for _, group := range file.groups {
				t.Run(group.Description, func(t *testing.T) {
					for _, test := range group.Tests {
						id := file.name + " > " + group.Description + " > " + test.Description
						t.Run(test.Description, func(t *testing.T) {
							if reason, ok := skipped[id]; ok {
								t.Skip(reason)
							}
							validator, err := schema.Compile(group.Schema, options)
							if err != nil {
								t.Fatal(err)
							}
							got := validator.Check(test.Data)
							if knownFailures[id] {
								if got == test.Valid {
									t.Errorf("passes now: remove it from knownFailures")
								}
							} else if got != test.Valid {
								t.Errorf("check = %v, want %v", got, test.Valid)
							}
							if errors := validator.Errors(test.Data); (len(errors) == 0) != got {
								t.Errorf("errors %v disagree with check %v", errors, got)
							}
						})
					}
				})
			}
		})
	}
}
