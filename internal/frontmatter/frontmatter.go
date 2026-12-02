// Package frontmatter reads the YAML header of a Markdown file: guides, agent
// definitions and skills all start with one.
package frontmatter

import (
	"bytes"
	"errors"
	"io"

	"go.yaml.in/yaml/v3"
)

// Split cuts a file into its YAML header and its body. The file starts with a
// line of three hyphens and the header ends at the next such line; CRLF line
// ends are read as LF.
func Split(data []byte) (head, body []byte, err error) {
	rest, ok := bytes.CutPrefix(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")), []byte("---\n"))
	if !ok {
		return nil, nil, errors.New("no front matter")
	}
	head, body, ok = bytes.Cut(rest, []byte("\n---\n"))
	if !ok {
		return nil, nil, errors.New("the front matter does not end")
	}
	return head, body, nil
}

// Decode reads the header into v, a pointer to a struct or a map. A strict
// decode refuses keys that v has no field for; otherwise they are ignored.
func Decode(head []byte, v any, strict bool) error {
	dec := yaml.NewDecoder(bytes.NewReader(head))
	dec.KnownFields(strict)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("the front matter is empty")
		}
		return err
	}
	return nil
}
