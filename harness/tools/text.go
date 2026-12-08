package tools

import (
	"bytes"
	"unicode/utf16"
	"unicode/utf8"
)

// utf8Decoder decodes UTF-8 in chunks as the WHATWG decoder (Node's
// Buffer.toString and TextDecoder) does: each maximal invalid subpart
// becomes one U+FFFD, and a byte order mark is kept.
type utf8Decoder struct {
	pending []byte
}

// decode decodes chunk after what came before; final flushes an
// unfinished sequence as U+FFFD.
func (d *utf8Decoder) decode(chunk []byte, final bool) string {
	b := chunk
	if len(d.pending) > 0 {
		b = append(d.pending, chunk...)
		d.pending = nil
	}
	if !final && utf8.Valid(b) {
		return string(b)
	}
	var out []byte
	for i := 0; i < len(b); {
		c := b[i]
		if c < 0x80 {
			out = append(out, c)
			i++
			continue
		}
		need, lo, hi := 0, byte(0x80), byte(0xBF)
		switch {
		case c >= 0xC2 && c <= 0xDF:
			need = 1
		case c == 0xE0:
			need, lo = 2, 0xA0
		case c >= 0xE1 && c <= 0xEC, c == 0xEE, c == 0xEF:
			need = 2
		case c == 0xED:
			need, hi = 2, 0x9F
		case c == 0xF0:
			need, lo = 3, 0x90
		case c >= 0xF1 && c <= 0xF3:
			need = 3
		case c == 0xF4:
			need, hi = 3, 0x8F
		default:
			out = utf8.AppendRune(out, utf8.RuneError)
			i++
			continue
		}
		j := i + 1
		for k := 0; k < need && j < len(b); k++ {
			if b[j] < lo || b[j] > hi {
				break
			}
			lo, hi = 0x80, 0xBF
			j++
		}
		switch {
		case j-i == need+1:
			out = append(out, b[i:j]...)
		case j == len(b) && !final:
			d.pending = append([]byte(nil), b[i:]...)
			return string(out)
		default:
			out = utf8.AppendRune(out, utf8.RuneError)
		}
		i = j
	}
	return string(out)
}

// decodeUTF8 is b decoded as Buffer.toString("utf-8") decodes it.
func decodeUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var d utf8Decoder
	return d.decode(b, true)
}

// utf16BOM reports whether b starts with a UTF-16 byte order mark, and
// which.
func utf16BOM(b []byte) (ok, bigEndian bool) {
	switch {
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}):
		return true, false
	case bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		return true, true
	}
	return false, false
}

// decodeUTF16 decodes b, which starts with a UTF-16 byte order mark,
// without the mark.
func decodeUTF16(b []byte, bigEndian bool) string {
	b = b[2:]
	units := make([]uint16, len(b)/2)
	for i := range units {
		if bigEndian {
			units[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
		} else {
			units[i] = uint16(b[2*i+1])<<8 | uint16(b[2*i])
		}
	}
	s := string(utf16.Decode(units))
	if len(b)%2 == 1 {
		s += string(utf8.RuneError)
	}
	return s
}

// binarySniffBytes are how many leading bytes tell text from binary.
const binarySniffBytes = 8 * 1024

// looksBinary reports whether head, a file's first bytes, holds a NUL and
// no UTF-16 byte order mark.
func looksBinary(head []byte) bool {
	if ok, _ := utf16BOM(head); ok {
		return false
	}
	return bytes.IndexByte(head[:min(len(head), binarySniffBytes)], 0) != -1
}
