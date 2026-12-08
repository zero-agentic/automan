package tools

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/schema"
)

var readSchema = schema.Obj(schema.Properties{
	"path":   schema.Str(schema.Schema{"description": "Path to the file to read (relative or absolute)"}),
	"offset": schema.Opt(schema.Num(schema.Schema{"description": "Line number to start reading from (1-indexed)"})),
	"limit":  schema.Opt(schema.Num(schema.Schema{"description": "Maximum number of lines to read"})),
}, schema.Schema{"open": true})

// readOutputSchema is the structured content of a read: the text of a
// text file, or the picture and its note.
var readOutputSchema = schema.Union([]schema.Schema{
	schema.Str(),
	schema.Obj(schema.Properties{
		"type":     schema.Lit("image"),
		"data":     schema.Str(),
		"mimeType": schema.Str(),
		"note":     schema.Str(),
	}, schema.Schema{"open": true}),
})

// ReadImageOutput is the structured content of a picture read.
type ReadImageOutput struct {
	Type string `json:"type"`
	// Data is the picture in base64.
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
	Note     string `json:"note"`
}

// ReadToolDetails are a read's details.
type ReadToolDetails struct {
	Truncation *TruncationResult `json:"truncation,omitempty"`
	// ImageUnsupportedByModel is the current model's id when it reads no
	// pictures; for the person only, as the model is given a placeholder.
	ImageUnsupportedByModel string `json:"imageUnsupportedByModel,omitempty"`
}

// ReadOperations are how read reaches files.
type ReadOperations interface {
	ReadFile(path string) ([]byte, error)
	// Access fails unless the file can be read.
	Access(path string) error
	// DetectImageMimeType is the type of a picture read sends as one,
	// empty for other files.
	DetectImageMimeType(path string) (string, error)
	// Open streams the file, so that only the lines shown are kept.
	Open(path string) (io.ReadCloser, error)
}

type localReadOperations struct{}

func (localReadOperations) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }
func (localReadOperations) Access(path string) error             { return access(path, accessRead) }
func (localReadOperations) DetectImageMimeType(path string) (string, error) {
	return detectSupportedImageMimeTypeFromFile(path)
}

// Open reads a regular file up to its size when opened, as fs.readFile
// does, so a growing file still ends; other files until EOF.
func (localReadOperations) Open(path string) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if info.Mode().IsRegular() && info.Size() > 0 {
		return struct {
			io.Reader
			io.Closer
		}{io.LimitReader(f, info.Size()), f}, nil
	}
	return f, nil
}

// ReadToolOptions are read's options.
type ReadToolOptions struct {
	// AutoResizeImages resizes pictures to ResizeOptions; nil is true.
	AutoResizeImages *bool
	ResizeOptions    ImageResizeOptions
	// Images converts and resizes pictures; without it, pictures that
	// need either are left out with a note.
	Images ImageProcessor
	// Operations default to the local file system.
	Operations ReadOperations
}

// tableExtensions are the spreadsheet files read leaves to the dataset
// tools.
var tableExtensions = []string{".xlsx", ".xlsm", ".xlsb", ".xls", ".ods", ".numbers"}

// NewReadToolDefinition is the read tool.
func NewReadToolDefinition(cwd string, o ReadToolOptions) extensions.ToolDefinition {
	ops := o.Operations
	if ops == nil {
		ops = localReadOperations{}
	}
	autoResize := o.AutoResizeImages == nil || *o.AutoResizeImages
	return extensions.ToolDefinition{
		Name:  "read",
		Label: "read",
		Description: fmt.Sprintf("Read the contents of a file. Supports text files and images (jpg, png, gif, webp, bmp). Images are sent as attachments. "+
			"For text files, output is truncated to %d lines or %dKB (whichever is hit first). Use offset/limit for large files. "+
			"When you need the full file, continue with offset until complete.", DefaultMaxLines, DefaultMaxBytes/1024),
		PromptSnippet:       "Read file contents",
		Annotations:         readOnly(),
		Parameters:          readSchema,
		OutputSchema:        readOutputSchema,
		ConstrainedSampling: preferJSONSchema,
		Execute: func(ctx context.Context, _ string, params map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
			path, _ := stringParam(params, "path")
			offset, hasOffset := numberParam(params, "offset")
			limit, hasLimit := numberParam(params, "limit")
			r := reader{ops: ops, autoResize: autoResize, resize: o.ResizeOptions, images: o.Images}
			res, err := r.read(ctx, path, cwdOf(ec, cwd), offset, hasOffset, limit, hasLimit, ec)
			if err == nil && ctx.Err() != nil {
				err = errAborted
			}
			return res, err
		},
	}
}

type reader struct {
	ops        ReadOperations
	autoResize bool
	resize     ImageResizeOptions
	images     ImageProcessor
}

func (r reader) read(ctx context.Context, path, cwd string, offset float64, hasOffset bool, limit float64, hasLimit bool, ec extensions.Context) (agent.AgentToolResult, error) {
	if ctx.Err() != nil {
		return agent.AgentToolResult{}, errAborted
	}
	absolutePath, err := ResolveReadPath(path, cwd)
	if err != nil {
		return agent.AgentToolResult{}, err
	}
	if err := r.ops.Access(absolutePath); err != nil {
		return agent.AgentToolResult{}, err
	}
	if ctx.Err() != nil {
		return agent.AgentToolResult{}, errAborted
	}
	mimeType, err := r.ops.DetectImageMimeType(absolutePath)
	if err != nil {
		return agent.AgentToolResult{}, err
	}
	if mimeType != "" {
		return r.image(absolutePath, mimeType, ec)
	}
	if slices.Contains(tableExtensions, strings.ToLower(filepath.Ext(absolutePath))) {
		return agent.AgentToolResult{}, fmt.Errorf("Cannot read %s: it is a spreadsheet. Use dataset_preview to see its rows.", path)
	}
	// Convert offset from 1-indexed input to 0-indexed line access.
	startLine := 0.0
	if hasOffset && offset != 0 {
		startLine = math.Max(0, offset-1)
	}
	startLineDisplay := startLine + 1
	var sel selectedLines
	if isStreamableRange(offset, hasOffset, limit, hasLimit) {
		sel, err = r.selectFromStream(ctx, absolutePath, path, clampLine(startLine), limit, hasLimit)
	} else {
		sel, err = r.selectFromBuffer(absolutePath, path, startLine, limit, hasLimit)
	}
	if err != nil {
		return agent.AgentToolResult{}, err
	}
	if startLine >= float64(sel.totalFileLines) {
		return agent.AgentToolResult{}, fmt.Errorf("Offset %s is beyond end of file (%d lines total)", numberText(offset), sel.totalFileLines)
	}
	t := sel.truncation
	var text string
	var details any
	switch {
	case t.FirstLineExceedsLimit:
		text = fmt.Sprintf("[Line %s is %s, exceeds %s limit.]", numberText(startLineDisplay), FormatSize(sel.firstLineBytes), FormatSize(DefaultMaxBytes))
		details = &ReadToolDetails{Truncation: &t}
	case t.Truncated:
		endLineDisplay := startLineDisplay + float64(t.OutputLines) - 1
		nextOffset := endLineDisplay + 1
		text = t.Content
		if t.TruncatedBy == "lines" {
			text += fmt.Sprintf("\n\n[Showing lines %s-%s of %d. Use offset=%s to continue.]", numberText(startLineDisplay), numberText(endLineDisplay), sel.totalFileLines, numberText(nextOffset))
		} else {
			text += fmt.Sprintf("\n\n[Showing lines %s-%s of %d (%s limit). Use offset=%s to continue.]", numberText(startLineDisplay), numberText(endLineDisplay), sel.totalFileLines, FormatSize(DefaultMaxBytes), numberText(nextOffset))
		}
		details = &ReadToolDetails{Truncation: &t}
	case hasLimit && math.Min(startLine+limit, float64(sel.totalFileLines)) < float64(sel.totalFileLines):
		// The limit stopped early, and the file has more.
		shown := math.Min(startLine+limit, float64(sel.totalFileLines)) - startLine
		remaining := float64(sel.totalFileLines) - (startLine + shown)
		text = fmt.Sprintf("%s\n\n[%s more lines in file. Use offset=%s to continue.]", t.Content, numberText(remaining), numberText(startLine+shown+1))
	default:
		text = t.Content
	}
	res := agent.TextResult(text)
	res.Details = details
	res.StructuredContent = text
	return res, nil
}

// image reads a picture as one.
func (r reader) image(absolutePath, mimeType string, ec extensions.Context) (agent.AgentToolResult, error) {
	data, err := r.ops.ReadFile(absolutePath)
	if err != nil {
		return agent.AgentToolResult{}, err
	}
	p := processImage(r.images, data, mimeType, r.autoResize, r.resize)
	if !p.ok {
		note := "Read image file [" + mimeType + "]\n" + p.message
		res := agent.TextResult(note)
		res.StructuredContent = note
		return res, nil
	}
	note := "Read image file [" + p.mimeType + "]"
	if len(p.hints) > 0 {
		note += "\n" + strings.Join(p.hints, "\n")
	}
	res := agent.TextResult(note, ai.ImageContent{Data: p.data, MimeType: p.mimeType})
	res.StructuredContent = ReadImageOutput{Type: "image", Data: base64.StdEncoding.EncodeToString(p.data), MimeType: p.mimeType, Note: note}
	if ec != nil {
		if m := ec.Model(); m != nil && !slices.Contains(m.Input, ai.InputImage) {
			res.Details = &ReadToolDetails{ImageUnsupportedByModel: m.ID}
		}
	}
	return res, nil
}

// selectedLines are the lines a read shows and the file's line count, as
// strings.Split(text, "\n") counts lines.
type selectedLines struct {
	totalFileLines int
	truncation     TruncationResult
	// firstLineBytes are the first selected line's, for the notice when it
	// alone is over the byte limit.
	firstLineBytes int
}

// isStreamableRange reports whether a range can be streamed: whole
// offsets, and limits that are whole and not negative. Other values take
// the whole-file path, whose slicing defines what they select.
func isStreamableRange(offset float64, hasOffset bool, limit float64, hasLimit bool) bool {
	return (!hasOffset || offset == math.Trunc(offset)) && (!hasLimit || limit == math.Trunc(limit) && limit >= 0)
}

// errBinary is read's error for a file that is not text.
func errBinary(path string) error {
	return fmt.Errorf("Cannot read %s: it is a binary file.", path)
}

// decodeText is a file's text: UTF-16 with a byte order mark decoded,
// else UTF-8. A file with a NUL in its first 8 KB is not text.
func decodeText(b []byte, path string) (string, error) {
	if ok, bigEndian := utf16BOM(b); ok {
		return decodeUTF16(b, bigEndian), nil
	}
	if looksBinary(b) {
		return "", errBinary(path)
	}
	return decodeUTF8(b), nil
}

// selectFromBuffer selects lines from the whole file, for fractional and
// negative ranges.
func (r reader) selectFromBuffer(absolutePath, path string, startLine, limit float64, hasLimit bool) (selectedLines, error) {
	b, err := r.ops.ReadFile(absolutePath)
	if err != nil {
		return selectedLines{}, err
	}
	text, err := decodeText(b, path)
	if err != nil {
		return selectedLines{}, err
	}
	all := strings.Split(text, "\n")
	end := float64(len(all))
	if hasLimit {
		end = math.Min(startLine+limit, float64(len(all)))
	}
	t := TruncateHead(strings.Join(jsSlice(all, startLine, end), "\n"), TruncationOptions{})
	firstLineBytes := 0
	if t.FirstLineExceedsLimit {
		firstLineBytes = len(all[int(startLine)])
	}
	return selectedLines{len(all), t, firstLineBytes}, nil
}

// jsSlice is JavaScript's a.slice(start, end).
func jsSlice(a []string, start, end float64) []string {
	index := func(x float64) int {
		i := int(math.Trunc(x))
		if i < 0 {
			i = max(0, len(a)+i)
		}
		return min(i, len(a))
	}
	s, e := index(start), index(end)
	if s >= e {
		return nil
	}
	return a[s:e]
}

// clampLine is a whole line number or count, at most what any file has.
func clampLine(x float64) int { return int(math.Min(x, math.MaxInt32)) }

// numberText is a number as JavaScript prints it.
func numberText(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }

// readChunkBytes is how much of a file each read takes.
const readChunkBytes = 64 * 1024

// selectFromStream selects lines from the file read in chunks: only lines
// TruncateHead can show are kept, the rest counted, so memory does not
// grow with the file. It stops when ctx is done.
func (r reader) selectFromStream(ctx context.Context, absolutePath, path string, startLine int, limit float64, hasLimit bool) (selectedLines, error) {
	f, err := r.ops.Open(absolutePath)
	if err != nil {
		return selectedLines{}, err
	}
	defer f.Close()
	endLine := math.MaxInt
	if hasLimit {
		endLine = startLine + clampLine(limit)
	}
	s := lineSelector{startLine: startLine, endLine: endLine, lastLineEmpty: true, storing: true}
	head := make([]byte, binarySniffBytes)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return selectedLines{}, err
	}
	head = head[:n]
	if ok, bigEndian := utf16BOM(head); ok {
		rest, err := io.ReadAll(f)
		if err != nil {
			return selectedLines{}, err
		}
		s.selectText(decodeUTF16(append(head, rest...), bigEndian))
		return s.result(), nil
	}
	if looksBinary(head) {
		return selectedLines{}, errBinary(path)
	}
	var d utf8Decoder
	chunk, buf := head, make([]byte, readChunkBytes)
	for {
		if ctx.Err() != nil {
			return selectedLines{}, errAborted
		}
		s.selectText(d.decode(chunk, false))
		n, err := f.Read(buf)
		chunk = buf[:n]
		if err == io.EOF {
			break
		}
		if err != nil {
			return selectedLines{}, err
		}
	}
	s.selectText(d.decode(chunk, true))
	return s.result(), nil
}

// lineSelector selects lines from text that comes in pieces.
type lineSelector struct {
	startLine, endLine int
	storedLines        []string
	storedBytes        int
	storedPastCaps     bool
	line               int
	selectedLines      int
	selectedBytes      int
	firstLineBytes     int
	lastLineEmpty      bool
	// The selected line being read: its text while it is stored
	// (storing), its size, and whether it has any.
	pieces      []string
	storing     bool
	lineBytes   int
	lineHasText bool
}

func (s *lineSelector) appendToLine(piece string) {
	s.lineHasText = true
	if !s.storing {
		return
	}
	// A line over the byte cap is never shown, and a first one is only
	// measured: never store all of a huge line.
	if s.lineBytes <= DefaultMaxBytes {
		s.pieces = append(s.pieces, piece)
	}
	s.lineBytes += len(piece)
}

func (s *lineSelector) finishLine() {
	if s.storing {
		if s.selectedLines == 0 {
			s.firstLineBytes = s.lineBytes
		}
		// Storing goes on one line past the caps: TruncateHead ignores a
		// trailing empty line, so the line after the cap must be there for
		// it to decide as for the full text.
		if len(s.storedLines) > DefaultMaxLines || s.storedBytes > DefaultMaxBytes {
			s.storedPastCaps = true
		}
		text := strings.Join(s.pieces, "")
		s.storedBytes += len(text)
		if len(s.storedLines) > 0 {
			s.storedBytes++
		}
		s.storedLines = append(s.storedLines, text)
	}
	s.selectedLines++
	s.lastLineEmpty = !s.lineHasText
	s.pieces, s.storing = nil, !s.storedPastCaps
	s.lineBytes, s.lineHasText = 0, false
}

func (s *lineSelector) selected() bool { return s.line >= s.startLine && s.line < s.endLine }

func (s *lineSelector) selectText(text string) {
	position, selectionStart := 0, -1
	for {
		selected := s.selected()
		if selected && selectionStart == -1 {
			selectionStart = position
		}
		newline := strings.IndexByte(text[position:], '\n')
		end := len(text)
		if newline != -1 {
			newline += position
			end = newline
		}
		if selected && end > position {
			s.appendToLine(text[position:end])
		}
		if newline == -1 {
			break
		}
		if selected {
			s.finishLine()
			if s.line+1 == s.endLine {
				s.selectedBytes += newline - selectionStart
				selectionStart = -1
			}
		}
		s.line++
		position = newline + 1
	}
	if selectionStart != -1 {
		s.selectedBytes += len(text) - selectionStart
	}
}

func (s *lineSelector) result() selectedLines {
	if s.selected() {
		s.finishLine()
	}
	t := TruncateHead(strings.Join(s.storedLines, "\n"), TruncationOptions{})
	// TruncateHead's counts for the joined selected lines, which drop a
	// trailing empty line.
	t.TotalLines = 0
	if s.selectedBytes != 0 {
		t.TotalLines = s.selectedLines
		if s.lastLineEmpty {
			t.TotalLines--
		}
	}
	t.TotalBytes = s.selectedBytes
	return selectedLines{s.line + 1, t, s.firstLineBytes}
}
