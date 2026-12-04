package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Brief is what a list of conversations needs of a transcript: its header
// and its last entry but a TypeModel or TypeThinking one, read without the
// lines between.
// Its Header.Model is the model the conversation began with: the one it goes
// on with is Info.Model, which takes reading every line.
type Brief struct {
	Header
	Path string
	// Last is the time of the last entry (the header's when there is none).
	Last time.Time
	// Ended is true when the last entry is a TypeEnd; End, Summary and Met
	// are its.
	Ended   bool
	End     string
	Summary string
	Met     *bool
}

// peekChunk is how much of a file's end Peek reads first.
const peekChunk = 8 << 10

// Peek reads the header and the last whole line of the transcript at path.
// A last line cut by a crash is passed over, as the readers do.
func Peek(path string) (Brief, error) {
	f, err := os.Open(path)
	if err != nil {
		return Brief{}, err
	}
	defer f.Close()
	b, err := peek(f)
	if err != nil {
		return Brief{}, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
	}
	b.Path = path
	return b, nil
}

func peek(f *os.File) (Brief, error) {
	first, err := bufio.NewReaderSize(f, 64<<10).ReadBytes('\n')
	if err != nil && err != io.EOF {
		return Brief{}, err
	}
	if !bytes.HasSuffix(first, []byte{'\n'}) || entryType(first) != TypeHeader {
		return Brief{}, ErrNoHeader
	}
	var b Brief
	if err := json.Unmarshal(first, &b.Header); err != nil {
		return Brief{}, fmt.Errorf("header: %w", err)
	}
	if b.Header.Version != Version {
		return Brief{}, fmt.Errorf("version %d is not supported", b.Header.Version)
	}
	st, err := f.Stat()
	if err != nil {
		return Brief{}, err
	}
	line, err := lastLine(f, int64(len(first)), st.Size())
	if err != nil {
		return Brief{}, err
	}
	if line == nil {
		line = first[:len(first)-1]
	}
	l, err := lastOf(line)
	if err != nil {
		return Brief{}, err
	}
	b.Last, b.Ended, b.End, b.Summary, b.Met = l.At, l.Ended, l.End, l.Summary, l.Met
	return b, nil
}

// lastLine returns the last line after the header (which ends at from) that
// scan would keep and that is not a TypeModel or TypeThinking entry: of
// the lines that end with a newline, the last one is left out when it is
// not valid JSON. nil when there is none. It reads the file's end in a
// chunk that doubles until it holds that line whole.
func lastLine(f *os.File, from, size int64) ([]byte, error) {
	for chunk := int64(peekChunk); ; chunk *= 2 {
		start := max(from, size-chunk)
		buf := make([]byte, size-start)
		if _, err := f.ReadAt(buf, start); err != nil && err != io.EOF {
			return nil, err
		}
		// Only lines that end with a newline are whole.
		if i := bytes.LastIndexByte(buf, '\n'); i >= 0 {
			buf = buf[:i+1]
		} else if start == from {
			return nil, nil
		} else {
			continue
		}
		lines := bytes.SplitAfter(buf, []byte{'\n'})
		lines = lines[:len(lines)-1] // the empty one after the last newline
		// The first line of the chunk may be a part of one; it is whole only
		// when the chunk starts after the header.
		whole := lines
		if start > from {
			whole = lines[1:]
		}
		n := len(whole)
		if n > 0 && !json.Valid(whole[n-1]) {
			n--
		}
		for i := n - 1; i >= 0; i-- {
			if t := entryType(whole[i]); t != TypeModel && t != TypeThinking {
				return bytes.TrimSuffix(whole[i], []byte{'\n'}), nil
			}
		}
		if start == from {
			return nil, nil
		}
	}
}

// List returns the Brief of the transcripts in dir (the transcripts
// folder), newest Last first. The folders of months before the month of
// since are not read; a zero since reads all. A file that cannot be read is
// left out and named in the error, which comes with the rest.
func List(dir string, since time.Time) ([]Brief, error) {
	months, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	from := ""
	if !since.IsZero() {
		from = since.Format("2006-01")
	}
	var out []Brief
	var errs []error
	for _, m := range months {
		if !m.IsDir() || len(m.Name()) != len("2006-01") || m.Name() < from {
			continue
		}
		files, err := os.ReadDir(filepath.Join(dir, m.Name()))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".jsonl") {
				continue
			}
			b, err := Peek(filepath.Join(dir, m.Name(), f.Name()))
			if err != nil {
				errs = append(errs, err)
				continue
			}
			out = append(out, b)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	return out, errors.Join(errs...)
}
