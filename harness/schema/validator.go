package schema

import "sync"

// Validator is a compiled schema: Check is the fast boolean path, Errors
// explains a failure. It is safe for use by several goroutines.
type Validator struct {
	check   Check
	schema  JsonSchema
	options CompileOptions
	// dynamic: the root check tracks the dynamic scope, so checks take mu.
	dynamic bool
	// mu guards the dynamic scope, the explainer and the coercer, which keep
	// state while they run.
	mu        sync.Mutex
	explainer *explainer
	coercer   *coercer
}

// Compile compiles schema into a Validator. It fails if the schema is
// malformed or a $ref names nothing (register other documents with
// options.Schemas). The schema is read, never modified. With Coerce the
// validator also coerces and parses loosely typed input.
func Compile(schema JsonSchema, options CompileOptions) (*Validator, error) {
	c, err := catch(func() *compiler { return compilerFor(schema, options) })
	if err != nil {
		return nil, err
	}
	check, err := catch(c.root)
	if err != nil {
		return nil, err
	}
	return &Validator{check: check, schema: schema, options: options, dynamic: c.dynamic}, nil
}

// Check reports whether value is valid. A method value of it may be passed
// around without its validator.
func (v *Validator) Check(value any) bool {
	if v.dynamic {
		v.mu.Lock()
		defer v.mu.Unlock()
	}
	return v.check(value)
}

// Errors says why value is invalid: one error per failing keyword, nil when
// it is valid. The explainer is built on the first failure and kept, so a
// validator whose values always pass never pays for it.
func (v *Validator) Errors(value any) []ValidationError {
	if v.Check(value) {
		return nil
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.explainer == nil {
		v.explainer = newExplainer(compilerFor(v.schema, v.options), v.schema)
	}
	return v.explainer.errors(value)
}

// Validate is value itself when it is valid, else its errors: Check and
// Errors in one result, without coercion.
func (v *Validator) Validate(value any) ParseResult {
	if v.Check(value) {
		return ParseResult{OK: true, Value: value}
	}
	return ParseResult{Errors: v.Errors(value)}
}

// Coerce is value coerced towards the schema: numeric strings to numbers,
// "true" to true, a single value to a one-item array, an optional null
// dropped, the first union branch the value converts to. Only the changed
// paths are copied; value comes back itself when nothing changes, and is
// never modified. Values that cannot be coerced stay as they are. The rules
// are built on the first call. It panics for a validator compiled without
// CompileOptions.Coerce.
func (v *Validator) Coerce(value any) any {
	if !v.options.Coerce {
		panic("schema: Coerce of a validator compiled without CompileOptions.Coerce")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.coercer == nil {
		v.coercer = newCoercer(compilerFor(v.schema, v.options), v.schema)
	}
	return v.coercer.coerce(value)
}

// Parse coerces value, then checks it: the coerced value when it is valid,
// else its errors.
func (v *Validator) Parse(value any) ParseResult {
	return v.Validate(v.Coerce(value))
}

// compilerFor: most schemas compile without tracking the dynamic scope; one
// with a bookended $dynamicRef compiles again with it.
func compilerFor(schema JsonSchema, options CompileOptions) *compiler {
	plain := newCompiler(schema, options, false)
	if restarted := func() (restarted bool) {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(restart); !ok {
					panic(r)
				}
				restarted = true
			}
		}()
		plain.root()
		return false
	}(); !restarted {
		return plain
	}
	return newCompiler(schema, options, true)
}
