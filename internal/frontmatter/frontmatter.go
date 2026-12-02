// Package frontmatter reads the YAML header of a Markdown file: guides, agent
// definitions and skills all start with one.
package frontmatter

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Split cuts a file into its YAML header and its body. The file starts with a
// line of three hyphens and the header ends at the next such line, which may
// be the last of the file, without a line end; CRLF line ends are read as LF.
func Split(data []byte) (head, body []byte, err error) {
	rest, ok := bytes.CutPrefix(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")), []byte("---\n"))
	if !ok {
		return nil, nil, errors.New("no front matter")
	}
	if head, body, ok = bytes.Cut(rest, []byte("\n---\n")); ok {
		return head, body, nil
	}
	if head, ok = bytes.CutSuffix(rest, []byte("\n---")); ok {
		return head, nil, nil
	}
	return nil, nil, errors.New("the front matter does not end")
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
		return readable(err)
	}
	return nil
}

var unknownField = regexp.MustCompile(`^(?:line \d+: )?field (.*) not found in type `)

// readable words the library's type errors for a person: a key the file
// should not have is named without the Go type it was looked up in.
func readable(err error) error {
	var te *yaml.TypeError
	if !errors.As(err, &te) {
		return err
	}
	msgs := make([]string, len(te.Errors))
	for i, m := range te.Errors {
		if f := unknownField.FindStringSubmatch(m); f != nil {
			m = fmt.Sprintf("unknown field %q", f[1])
		}
		msgs[i] = m
	}
	return errors.New(strings.Join(msgs, "; "))
}
