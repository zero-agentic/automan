package api

import (
	"bytes"
	"errors"
	"io"
	"iter"
	"strings"
)

// SSEEvent is one server-sent event: its type, its data lines joined by
// "\n", and the last event ID the stream set.
type SSEEvent struct {
	Event string
	Data  string
	ID    string
}

// SSE reads server-sent events from r. Lines end with LF, CRLF or CR, a
// blank line ends an event, and the end of the stream ends the last one. A
// read error ends the sequence with that error.
func SSE(r io.Reader) iter.Seq2[SSEEvent, error] {
	return func(yield func(SSEEvent, error) bool) {
		d := sseDecoder{first: true}
		buf := make([]byte, 32<<10)
		for {
			n, err := r.Read(buf)
			if !d.push(buf[:n], yield) {
				return
			}
			if errors.Is(err, io.EOF) {
				d.end(yield)
				return
			}
			if err != nil {
				yield(SSEEvent{}, err)
				return
			}
		}
	}
}

// sseDecoder holds the incomplete line and the event being read.
type sseDecoder struct {
	line   []byte
	skipLF bool // the last byte was CR, so a leading LF completes a CRLF
	first  bool // the first line, which may start with a byte order mark
	event  string
	data   []string
	id     string
}

// push decodes the next bytes and yields the events they complete. It
// reports whether to go on.
func (d *sseDecoder) push(b []byte, yield func(SSEEvent, error) bool) bool {
	if len(b) > 0 && d.skipLF {
		d.skipLF = false
		if b[0] == '\n' {
			b = b[1:]
		}
	}
	for len(b) > 0 {
		i := bytes.IndexAny(b, "\r\n")
		if i < 0 {
			d.line = append(d.line, b...)
			return true
		}
		d.line = append(d.line, b[:i]...)
		if b[i] == '\r' {
			if i+1 == len(b) {
				d.skipLF = true
			} else if b[i+1] == '\n' {
				i++
			}
		}
		b = b[i+1:]
		if !d.lineDone(yield) {
			return false
		}
	}
	return true
}

// end decodes an unended last line and yields the event the stream ended
// without a blank line.
func (d *sseDecoder) end(yield func(SSEEvent, error) bool) {
	if len(d.line) > 0 && !d.lineDone(yield) {
		return
	}
	if ev, ok := d.flush(); ok {
		yield(ev, nil)
	}
}

func (d *sseDecoder) lineDone(yield func(SSEEvent, error) bool) bool {
	line := string(d.line)
	d.line = d.line[:0]
	if d.first {
		d.first = false
		line = strings.TrimPrefix(line, "\uFEFF")
	}
	if line == "" {
		if ev, ok := d.flush(); ok {
			return yield(ev, nil)
		}
		return true
	}
	if line[0] == ':' {
		return true
	}
	field, value, _ := strings.Cut(line, ":")
	value = strings.TrimPrefix(value, " ")
	switch field {
	case "event":
		d.event = value
	case "data":
		d.data = append(d.data, value)
	case "id":
		if !strings.ContainsRune(value, 0) {
			d.id = value
		}
	}
	return true
}

// flush ends the event being read. An event with neither a type nor data
// is no event.
func (d *sseDecoder) flush() (SSEEvent, bool) {
	ev := SSEEvent{Event: d.event, Data: strings.Join(d.data, "\n"), ID: d.id}
	ok := d.event != "" || len(d.data) > 0
	d.event, d.data = "", d.data[:0]
	return ev, ok
}
