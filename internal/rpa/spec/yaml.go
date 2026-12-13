// YAML encoding and decoding of flows.

package spec

import (
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ParseYAML decodes a flow from YAML bytes, rejecting unknown fields.
func ParseYAML(data []byte) (Flow, error) {
	var f Flow
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return Flow{}, fmt.Errorf("rpa: parse yaml: %w", err)
	}
	if f.Version == 0 {
		f.Version = Version
	}
	return f, nil
}

// MarshalYAMLBytes encodes f as YAML.
func (f Flow) MarshalYAMLBytes() ([]byte, error) {
	if f.Version == 0 {
		f.Version = Version
	}
	return yaml.Marshal(f)
}
