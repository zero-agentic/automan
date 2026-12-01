package transcript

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
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/llm"
)

// Info is what a transcript says about itself without its conversation:
// what resume and the retention sweep need.
type Info struct {
	Path   string
	Header Header
	// Tasks are the gateway tasks the transcript ran as: the header's, then
	// those of its TypeTask entries, each once, in order. A transcript is
	// not needed once all of them are gone from the history.
	Tasks []string
	// Ended is true when the last entry is a TypeEnd: the task ended and
	// was not continued since. A transcript that is not Ended was cut off
	// (Automan closed or crashed) or is still running. End and Summary are
	// the last entry's.
	Ended   bool
	End     string
	Summary string
	// Last is the time of the last entry (the header's when there is none).
	Last time.Time
	// Seq is the highest number N among the ids "mN" of the messages and
	// sends: a new message of the conversation must be numbered above it.
	Seq int
	// Turns and Results count the model's turns and the tool results, and
	// Tokens sums their usage.
	Turns, Results int
	Tokens         llm.Tokens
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

// List returns the Info of the transcripts in dir (the transcripts
// folder), newest Last first. The folders of months before the month of
// since are not read; a zero since reads all. A file that cannot be read is
// left out and named in the error, which comes with the rest.
func List(dir string, since time.Time) ([]Info, error) {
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
	var infos []Info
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
			info, err := Stat(filepath.Join(dir, m.Name(), f.Name()))
			if err != nil {
				errs = append(errs, err)
				continue
			}
			infos = append(infos, info)
		}
	}
	sort.SliceStable(infos, func(i, j int) bool { return infos[i].Last.After(infos[j].Last) })
	return infos, errors.Join(errs...)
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
		if t := s.info.Header.Task; t != "" {
			s.info.Tasks = append(s.info.Tasks, t)
		}
		s.last = b
		return nil
	}
	s.last = b
	switch typ {
	case TypeTask:
		var e struct {
			Task string `json:"task"`
		}
		if err := json.Unmarshal(b, &e); err != nil {
			return fmt.Errorf("line %d: %w", s.n, err)
		}
		if !slices.Contains(s.info.Tasks, e.Task) {
			s.info.Tasks = append(s.info.Tasks, e.Task)
		}
	case TypeSend:
		s.info.Seq = max(s.info.Seq, seqOf(b))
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
			t := e.Usage.Tokens()
			s.info.Tokens = llm.Tokens{Input: s.info.Tokens.Input + t.Input, Output: s.info.Tokens.Output + t.Output,
				CacheRead: s.info.Tokens.CacheRead + t.CacheRead, CacheWrite: s.info.Tokens.CacheWrite + t.CacheWrite}
		case bytes.HasPrefix(b, []byte(`{"type":"message","kind":"tool_result"`)):
			s.info.Results++
		}
	}
	return nil
}

// seqOf is N of the id "mN" of a message or send line, 0 when it has no such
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
	var e struct {
		At      time.Time `json:"at"`
		Created time.Time `json:"created"`
		End     string    `json:"end"`
		Summary string    `json:"summary"`
	}
	if err := json.Unmarshal(s.last, &e); err != nil {
		return Info{}, fmt.Errorf("last line: %w", err)
	}
	s.info.Last = firstSet(e.At, e.Created)
	if entryType(s.last) == TypeEnd {
		s.info.Ended, s.info.End, s.info.Summary = true, e.End, e.Summary
	}
	return s.info, nil
}

func firstSet(a, b time.Time) time.Time {
	if a.IsZero() {
		return b
	}
	return a
}
