package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

// Info is what a transcript says about itself without its conversation.
type Info struct {
	Path   string
	Header Header
	// Ended is true when the last entry is a TypeEnd: the stretch ended and
	// the conversation was not continued since. A transcript that is not
	// Ended was cut off (Automan closed or crashed) or is still running.
	// End, Summary and Met are the last entry's.
	Ended   bool
	End     string
	Summary string
	Met     *bool
	// Last is the time of the last entry (the header's when there is none).
	// A change aside (of the model, its thinking or the app's state) is
	// passed over here and for Ended: it neither ends nor continues a
	// conversation.
	Last time.Time
	// Model is the model the conversation goes on with: the last TypeModel
	// entry's, else the header's.
	Model Model
	// Thinking is the thinking level the conversation goes on at: the last
	// TypeThinking entry's, else the header's.
	Thinking ai.ThinkingLevel
	// Seq is the highest number N among the ids "mN" of the messages and
	// sends: a new message of the conversation must be numbered above it.
	Seq int
	// Turns and Results count the model's turns and the tool results, and
	// Tokens sums their usage, the summaries' and that of the usage
	// entries.
	Turns, Results int
	Tokens         ai.Usage
}

// Stat reads the header and the entries of the transcript at path, and
// parses only what Info needs of them. It reads the whole file, line by
// line.
func Stat(path string) (Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer f.Close()
	s := &infoScan{}
	if _, err := scan(f, s.line); err != nil {
		return Info{}, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
	}
	info, err := s.done()
	if err != nil {
		return Info{}, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
	}
	info.Path = path
	return info, nil
}

// LoadEntries reads the entries of the transcript at path, after its
// header, as they are (pi's loadEntriesFromFile).
func LoadEntries(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Entry
	n := 0
	_, err = scan(f, func(line []byte) error {
		n++
		if n == 1 {
			if entryType(line) != TypeHeader {
				return ErrNoHeader
			}
			return nil
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
		out = append(out, e)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
	}
	return out, nil
}

// scan calls fn with each line of r that is whole: it ends with a newline
// (which fn does not get). A last line that does not, or that is not valid
// JSON, was cut by a crash and is dropped. It returns the length of what it
// kept. The lines fn gets are its own to keep.
func scan(r io.Reader, fn func(line []byte) error) (kept int64, err error) {
	br := bufio.NewReaderSize(r, 64<<10)
	var prev []byte // a whole line, held until another is read: it is not the last
	for {
		line, rerr := br.ReadBytes('\n')
		if rerr != nil && rerr != io.EOF {
			return kept, rerr
		}
		whole := bytes.HasSuffix(line, []byte{'\n'})
		if prev != nil && len(line) > 0 {
			if err := fn(prev[:len(prev)-1]); err != nil {
				return kept, err
			}
			kept += int64(len(prev))
			prev = nil
		}
		if whole {
			prev = line
			continue
		}
		// The end of the file: nothing more, or a line without its newline.
		if prev != nil && json.Valid(prev) {
			if err := fn(prev[:len(prev)-1]); err != nil {
				return kept, err
			}
			kept += int64(len(prev))
		}
		return kept, nil
	}
}

// infoScan builds an Info from the lines of a file.
type infoScan struct {
	info    Info
	n       int
	last    []byte
	lastEnd string
}

// entryType is the type of a line, read from its first bytes.
func entryType(line []byte) string {
	rest, ok := bytes.CutPrefix(line, []byte(`{"type":"`))
	if !ok {
		return ""
	}
	i := bytes.IndexByte(rest, '"')
	if i < 0 {
		return ""
	}
	return string(rest[:i])
}

func (s *infoScan) line(b []byte) error {
	s.n++
	typ := entryType(b)
	if s.n == 1 {
		if typ != TypeHeader {
			return ErrNoHeader
		}
		if err := json.Unmarshal(b, &s.info.Header); err != nil {
			return fmt.Errorf("header: %w", err)
		}
		if s.info.Header.Version != Version {
			return fmt.Errorf("version %d is not supported", s.info.Header.Version)
		}
		s.info.Model, s.info.Thinking = s.info.Header.Model, s.info.Header.Thinking
		s.last = b
		return nil
	}
	if typ == TypeModel {
		var e Entry
		if err := json.Unmarshal(b, &e); err != nil || e.Model == nil {
			return fmt.Errorf("line %d: a model entry without its model", s.n)
		}
		s.info.Model = *e.Model
		return nil
	}
	if typ == TypeThinking {
		var e Entry
		if err := json.Unmarshal(b, &e); err != nil {
			return fmt.Errorf("line %d: %w", s.n, err)
		}
		s.info.Thinking = e.Thinking
		return nil
	}
	if aside(typ) {
		return nil
	}
	s.last = b
	switch typ {
	case TypeSend, TypeQueued:
		s.info.Seq = max(s.info.Seq, seqOf(b))
	case TypeCompaction, TypeUsage:
		s.info.Seq = max(s.info.Seq, seqOf(b))
		var e struct {
			Usage Usage `json:"usage"`
		}
		if err := json.Unmarshal(b, &e); err != nil {
			return fmt.Errorf("line %d: %w", s.n, err)
		}
		s.info.Tokens = addTokens(s.info.Tokens, e.Usage.LLM())
	case TypeMessage:
		s.info.Seq = max(s.info.Seq, seqOf(b))
		switch {
		case bytes.HasPrefix(b, []byte(`{"type":"message","kind":"assistant"`)):
			var e struct {
				Usage Usage `json:"usage"`
			}
			if err := json.Unmarshal(b, &e); err != nil {
				return fmt.Errorf("line %d: %w", s.n, err)
			}
			s.info.Turns++
			s.info.Tokens = addTokens(s.info.Tokens, e.Usage.LLM())
		case bytes.HasPrefix(b, []byte(`{"type":"message","kind":"tool_result"`)):
			s.info.Results++
		}
	}
	return nil
}

// seqOf is N of the id "mN" of a message, queued or send line, 0 when it has no such
// id. The id is among the first fields, so only the start of the line is read.
func seqOf(line []byte) int {
	head := line[:min(len(line), 96)]
	_, rest, ok := bytes.Cut(head, []byte(`"id":"m`))
	if !ok {
		return 0
	}
	end := bytes.IndexByte(rest, '"')
	if end < 0 {
		return 0
	}
	n, err := strconv.Atoi(string(rest[:end]))
	if err != nil {
		return 0
	}
	return n
}

func (s *infoScan) done() (Info, error) {
	if s.n == 0 {
		return Info{}, ErrNoHeader
	}
	l, err := lastOf(s.last)
	if err != nil {
		return Info{}, err
	}
	s.info.Last, s.info.Ended, s.info.End, s.info.Summary, s.info.Met = l.At, l.Ended, l.End, l.Summary, l.Met
	return s.info, nil
}

// last is what the last line of a file says: its time (the header's
// creation when it is the header) and, for a TypeEnd, the end.
type last struct {
	At      time.Time
	Ended   bool
	End     string
	Summary string
	Met     *bool
}

func lastOf(line []byte) (last, error) {
	var e struct {
		At      time.Time `json:"at"`
		Created time.Time `json:"created"`
		End     string    `json:"end"`
		Summary string    `json:"summary"`
		Met     *bool     `json:"met"`
	}
	if err := json.Unmarshal(line, &e); err != nil {
		return last{}, fmt.Errorf("last line: %w", err)
	}
	l := last{At: firstSet(e.At, e.Created)}
	if entryType(line) == TypeEnd {
		l.Ended, l.End, l.Summary, l.Met = true, e.End, e.Summary, e.Met
	}
	return l, nil
}

func firstSet(a, b time.Time) time.Time {
	if a.IsZero() {
		return b
	}
	return a
}
