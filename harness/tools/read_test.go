package tools

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
)

const png1x1 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGNgYGD4DwABBAEAX+XDSwAAAABJRU5ErkJggg=="

// tinyBmp is a 1x1 red 24-bit BMP.
func tinyBmp() []byte {
	b := make([]byte, 58)
	copy(b, "BM")
	le32 := func(at int, v uint32) {
		b[at], b[at+1], b[at+2], b[at+3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
	}
	le32(2, 58)
	le32(10, 54)
	le32(14, 40)
	le32(18, 1)
	le32(22, 1)
	b[26], b[28] = 1, 24
	le32(34, 4)
	b[56] = 0xff
	return b
}

// fakeImages converts any picture to a 1x1 PNG and resizes nothing.
type fakeImages struct{}

func (fakeImages) ConvertToPNG([]byte) ([]byte, bool) {
	b, _ := base64.StdEncoding.DecodeString(png1x1)
	return b, true
}

func (fakeImages) Resize(data []byte, mimeType string, o ImageResizeOptions) (ResizedImage, bool) {
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || o != DefaultImageResizeOptions {
		return ResizedImage{}, false
	}
	return ResizedImage{Data: data, MimeType: mimeType, OriginalWidth: c.Width, OriginalHeight: c.Height, Width: c.Width, Height: c.Height}, true
}

func numberedLines(n int, f func(i int) string) string {
	ls := make([]string, n)
	for i := range ls {
		ls[i] = f(i)
	}
	return strings.Join(ls, "\n")
}

func TestRead(t *testing.T) {
	dir := tempDir(t)
	read := NewReadToolDefinition(dir, ReadToolOptions{Images: fakeImages{}})
	run := func(name string, params map[string]any) agent.AgentToolResult {
		t.Helper()
		params["path"] = filepath.Join(dir, name)
		return mustExecute(t, read, params)
	}
	lines100 := numberedLines(100, func(i int) string { return fmt.Sprintf("Line %d", i+1) })
	writeFiles(t, dir, map[string]string{
		"test.txt":         "Hello, world!\nLine 2\nLine 3",
		"large.txt":        numberedLines(2500, func(i int) string { return fmt.Sprintf("Line %d", i+1) }),
		"large-bytes.txt":  numberedLines(500, func(i int) string { return fmt.Sprintf("Line %d: %s", i+1, strings.Repeat("x", 200)) }),
		"lines.txt":        lines100,
		"short.txt":        "Line 1\nLine 2\nLine 3",
		"not-an-image.png": "definitely not a png",
	})

	res := run("test.txt", map[string]any{})
	if res.Text() != "Hello, world!\nLine 2\nLine 3" || res.Details != nil || res.StructuredContent != res.Text() {
		t.Errorf("a small file: %q %v %v", res.Text(), res.Details, res.StructuredContent)
	}

	_, err := execute(read, map[string]any{"path": filepath.Join(dir, "nonexistent.txt")}, nil)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file: %v", err)
	}

	res = run("large.txt", map[string]any{})
	if !strings.Contains(res.Text(), "Line 2000\n") || strings.Contains(res.Text(), "Line 2001") ||
		!strings.HasSuffix(res.Text(), "\n\n[Showing lines 1-2000 of 2500. Use offset=2001 to continue.]") {
		t.Errorf("over the lines: %q", res.Text()[len(res.Text())-100:])
	}
	if d, ok := res.Details.(*ReadToolDetails); !ok || d.Truncation.TruncatedBy != "lines" || d.Truncation.TotalLines != 2500 || d.Truncation.OutputLines != 2000 {
		t.Errorf("over the lines: details %+v", res.Details)
	}

	res = run("large-bytes.txt", map[string]any{})
	if !strings.HasSuffix(res.Text(), "\n\n[Showing lines 1-243 of 500 (50.0KB limit). Use offset=244 to continue.]") {
		t.Errorf("over the bytes: %q", res.Text()[len(res.Text())-100:])
	}

	for _, c := range []struct {
		params map[string]any
		first  string
		last   string
		notice string
	}{
		{map[string]any{"offset": 51}, "Line 51\n", "Line 100", ""},
		{map[string]any{"limit": 10}, "Line 1\n", "Line 10", "\n\n[90 more lines in file. Use offset=11 to continue.]"},
		{map[string]any{"offset": 41, "limit": 20}, "Line 41\n", "Line 60", "\n\n[40 more lines in file. Use offset=61 to continue.]"},
	} {
		if got := run("lines.txt", c.params).Text(); !strings.HasPrefix(got, c.first) || got != got[:strings.Index(got, c.last)+len(c.last)]+c.notice {
			t.Errorf("%v: %q", c.params, got)
		}
	}

	_, err = execute(read, map[string]any{"path": filepath.Join(dir, "short.txt"), "offset": 100}, nil)
	if err == nil || err.Error() != "Offset 100 is beyond end of file (3 lines total)" {
		t.Errorf("offset beyond the end: %v", err)
	}

	if got := run("not-an-image.png", map[string]any{}).Text(); got != "definitely not a png" {
		t.Errorf("text named .png: %q", got)
	}
}

func TestReadImages(t *testing.T) {
	dir := tempDir(t)
	png, _ := base64.StdEncoding.DecodeString(png1x1)
	writeFiles(t, dir, map[string]string{"image.txt": string(png), "image.bmp": string(tinyBmp())})
	read := NewReadToolDefinition(dir, ReadToolOptions{Images: fakeImages{}})

	// The type comes from the bytes, not the name.
	res := mustExecute(t, read, map[string]any{"path": "image.txt"})
	img, ok := res.Content[len(res.Content)-1].(ai.ImageContent)
	if res.Text() != "Read image file [image/png]" || !ok || img.MimeType != "image/png" || !bytes.Equal(img.Data, png) {
		t.Errorf("a PNG: %q %+v", res.Text(), res.Content)
	}
	want := ReadImageOutput{Type: "image", Data: png1x1, MimeType: "image/png", Note: "Read image file [image/png]"}
	if res.StructuredContent != want || res.Details != nil {
		t.Errorf("a PNG: %+v %+v", res.StructuredContent, res.Details)
	}

	// A model that reads no pictures still gets it; the person is told.
	res, err := execute(read, map[string]any{"path": "image.txt"}, fakeCtx{cwd: dir, model: &ai.Model{ID: "text-only", Input: []string{"text"}}})
	if err != nil || res.Text() != "Read image file [image/png]" || len(res.Content) != 2 ||
		!reflect.DeepEqual(res.Details, &ReadToolDetails{ImageUnsupportedByModel: "text-only"}) {
		t.Errorf("a text-only model: %q %+v %v", res.Text(), res.Details, err)
	}

	res = mustExecute(t, read, map[string]any{"path": "image.bmp"})
	img, ok = res.Content[len(res.Content)-1].(ai.ImageContent)
	if res.Text() != "Read image file [image/png]\n[Image converted from image/bmp to image/png.]" || !ok || img.MimeType != "image/png" || img.Data[0] != 0x89 {
		t.Errorf("a BMP: %q", res.Text())
	}

	// Without a processor nothing is converted or resized.
	plain := NewReadToolDefinition(dir, ReadToolOptions{})
	for name, want := range map[string]string{
		"image.txt": "Read image file [image/png]\n[Image omitted: could not be resized below the inline image size limit.]",
		"image.bmp": "Read image file [image/bmp]\n[Image omitted: could not be converted to a supported inline image format.]",
	} {
		res := mustExecute(t, plain, map[string]any{"path": name})
		if res.Text() != want || len(res.Content) != 1 || res.StructuredContent != want {
			t.Errorf("%s without a processor: %q", name, res.Text())
		}
	}
	res = mustExecute(t, NewReadToolDefinition(dir, ReadToolOptions{AutoResizeImages: new(false)}), map[string]any{"path": "image.txt"})
	if res.Text() != "Read image file [image/png]" || len(res.Content) != 2 {
		t.Errorf("a PNG not resized: %q", res.Text())
	}
}

func TestFormatDimensionNote(t *testing.T) {
	got := formatDimensionNote(ResizedImage{OriginalWidth: 4000, OriginalHeight: 3000, Width: 2000, Height: 1500, WasResized: true})
	if got != "[Image: original 4000x3000, displayed at 2000x1500. Multiply coordinates by 2.00 to map to original image.]" {
		t.Error(got)
	}
}

// TestReadRefusesBinaryAndSpreadsheets: read refuses a file with a NUL in
// its first 8 KB and a spreadsheet, and decodes UTF-16 (ours: pi decodes
// everything as UTF-8).
func TestReadRefusesBinaryAndSpreadsheets(t *testing.T) {
	dir := tempDir(t)
	utf16le := func(s string) string {
		var b []byte
		for _, u := range utf16.Encode([]rune("\uFEFF" + s)) {
			b = append(b, byte(u), byte(u>>8))
		}
		return string(b)
	}
	writeFiles(t, dir, map[string]string{
		"data.bin":    "abc\x00def",
		"book.xlsx":   "PK\x03\x04",
		"Book.XLS":    "x",
		"utf16.txt":   utf16le("before\nneedle 中文\nafter\n"),
		"late-nul.md": strings.Repeat("a", binarySniffBytes) + "\x00",
	})
	read := NewReadToolDefinition(dir, ReadToolOptions{})
	for _, params := range []map[string]any{{"path": "data.bin"}, {"path": "data.bin", "offset": 1.5}} {
		wantError(t, read, params, "Cannot read data.bin: it is a binary file.")
	}
	wantError(t, read, map[string]any{"path": "book.xlsx"}, "Cannot read book.xlsx: it is a spreadsheet. Use dataset_preview to see its rows.")
	wantError(t, read, map[string]any{"path": "Book.XLS"}, "it is a spreadsheet")
	if got := mustExecute(t, read, map[string]any{"path": "utf16.txt", "offset": 2}).Text(); got != "needle 中文\nafter\n" {
		t.Errorf("UTF-16: %q", got)
	}
	if got := mustExecute(t, read, map[string]any{"path": "late-nul.md"}).Text(); len(got) != binarySniffBytes+1 {
		t.Errorf("a NUL after 8 KB: %d bytes", len(got))
	}
}

// chunkedOps read text in chunks of size bytes, from Open only.
type chunkedOps struct {
	data []byte
	size int
}

func (o chunkedOps) ReadFile(string) ([]byte, error)            { return o.data, nil }
func (o chunkedOps) Access(string) error                        { return nil }
func (o chunkedOps) DetectImageMimeType(string) (string, error) { return "", nil }
func (o chunkedOps) Open(string) (io.ReadCloser, error) {
	return io.NopCloser(&chunkReader{o: o, rest: o.data}), nil
}

type chunkReader struct {
	o    chunkedOps
	rest []byte
}

func (r *chunkReader) Read(p []byte) (int, error) {
	if len(r.rest) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.rest[:min(len(r.rest), r.o.size)])
	r.rest = r.rest[n:]
	return n, nil
}

// referenceRead is pi's text read before it streamed, which the streamed
// read must match.
func referenceRead(text, path string, offset, limit *float64) (string, any, error) {
	all := strings.Split(text, "\n")
	startLine := 0.0
	if offset != nil && *offset != 0 {
		startLine = math.Max(0, *offset-1)
	}
	if startLine >= float64(len(all)) {
		return "", nil, fmt.Errorf("Offset %s is beyond end of file (%d lines total)", numberText(*offset), len(all))
	}
	end := float64(len(all))
	if limit != nil {
		end = math.Min(startLine+*limit, float64(len(all)))
	}
	t := TruncateHead(strings.Join(jsSlice(all, startLine, end), "\n"), TruncationOptions{})
	display := startLine + 1
	switch {
	case t.FirstLineExceedsLimit:
		return fmt.Sprintf("[Line %s is %s, exceeds 50.0KB limit.]", numberText(display), FormatSize(len(all[int(startLine)]))), &ReadToolDetails{Truncation: &t}, nil
	case t.Truncated:
		last := display + float64(t.OutputLines) - 1
		by := ""
		if t.TruncatedBy == "bytes" {
			by = " (50.0KB limit)"
		}
		return t.Content + fmt.Sprintf("\n\n[Showing lines %s-%s of %d%s. Use offset=%s to continue.]", numberText(display), numberText(last), len(all), by, numberText(last+1)), &ReadToolDetails{Truncation: &t}, nil
	case limit != nil && end < float64(len(all)):
		return t.Content + fmt.Sprintf("\n\n[%s more lines in file. Use offset=%s to continue.]", numberText(float64(len(all))-end), numberText(end+1)), nil, nil
	}
	return t.Content, nil, nil
}

func TestReadStreamsAsTheWholeFileReads(t *testing.T) {
	fiftyKB := numberedLines(512, func(int) string { return strings.Repeat("y", 99) }) + "y"
	cases := map[string]string{
		"empty":                                 "",
		"no trailing newline":                   "alpha\nbeta\ngamma",
		"trailing newline":                      "alpha\nbeta\n",
		"CRLF":                                  "alpha\r\nbeta\r\n\r\ngamma\r\n",
		"multi-byte characters and a UTF-8 BOM": "\uFEFFé€😀\nñ\U00010348字\n😀😀😀",
		"2001 lines":                            numberedLines(2001, func(i int) string { return fmt.Sprintf("line %d", i) }),
		"2001 lines, an empty line and more":    numberedLines(2001, func(i int) string { return fmt.Sprintf("line %d", i) }) + "\n\nmore",
		"first line over 50KB":                  strings.Repeat("é", DefaultMaxBytes/2+1) + "\nsecond",
		"line over 50KB after short lines":      "a\nb\n" + strings.Repeat("z", 60*1024) + "\nc",
		"exactly 50KB and a trailing newline":   fiftyKB + "\n",
		"exactly 50KB, an empty line and more":  fiftyKB + "\n\nmore",
		"multi-byte characters over 50KB":       numberedLines(700, func(i int) string { return fmt.Sprintf("%d %s", i, strings.Repeat("€😀", 13)) }),
	}
	num := func(x float64) *float64 { return &x }
	for name, text := range cases {
		total := float64(len(strings.Split(text, "\n")))
		for _, offset := range []*float64{nil, num(2), num(3), num(total), num(total + 1)} {
			for _, limit := range []*float64{nil, num(0), num(1), num(total)} {
				for _, size := range []int{1, 4096} {
					checkRead(t, fmt.Sprintf("%s, offset %v, limit %v, chunks of %d", name, offset, limit, size), []byte(text), text, size, offset, limit)
				}
			}
		}
	}
	// Invalid UTF-8 decodes as Buffer.toString decodes it.
	invalid := append([]byte("aé€😀\n😀b\U00010348\n"), 0x61, 0xc3, 0x0a, 0xe2, 0x82, 0x0a, 0xff, 0xfe, 0x80, 0xf0, 0x9f, 0x98, 0x0a, 0xed, 0xa0, 0x80)
	want := "aé€😀\n😀b\U00010348\na\uFFFD\n\uFFFD\n\uFFFD\uFFFD\uFFFD\uFFFD\n\uFFFD\uFFFD\uFFFD"
	if decodeUTF8(invalid) != want {
		t.Errorf("decodeUTF8: %q", decodeUTF8(invalid))
	}
	for _, size := range []int{1, 2, 3} {
		checkRead(t, fmt.Sprintf("invalid UTF-8 in chunks of %d", size), invalid, want, size, nil, nil)
	}
	// Fractional and negative ranges take the whole file, sliced as
	// JavaScript slices: limit -1 is all lines but the last.
	text := "one\ntwo\nthree\nfour"
	for _, r := range [][2]*float64{{num(2.5), num(1)}, {nil, num(-1)}, {num(1), num(1.5)}} {
		checkRead(t, fmt.Sprintf("offset %v, limit %v", r[0], r[1]), []byte(text), text, 1, r[0], r[1])
	}
}

func checkRead(t *testing.T, label string, data []byte, text string, size int, offset, limit *float64) {
	t.Helper()
	read := NewReadToolDefinition("/", ReadToolOptions{Operations: chunkedOps{data: data, size: size}})
	params := map[string]any{"path": "/file.txt"}
	if offset != nil {
		params["offset"] = *offset
	}
	if limit != nil {
		params["limit"] = *limit
	}
	res, err := execute(read, params, nil)
	wantText, wantDetails, wantErr := referenceRead(text, "/file.txt", offset, limit)
	switch {
	case (err == nil) != (wantErr == nil) || err != nil && err.Error() != wantErr.Error():
		t.Errorf("%s: error %v, want %v", label, err, wantErr)
	case err == nil && (res.Text() != wantText || !reflect.DeepEqual(res.Details, wantDetails)):
		t.Errorf("%s:\n%q %+v\nwant\n%q %+v", label, res.Text(), res.Details, wantText, wantDetails)
	}
}

func TestReadLocalFiles(t *testing.T) {
	dir := tempDir(t)
	text := numberedLines(3000, func(i int) string { return fmt.Sprintf("%d %s", i, strings.Repeat("w", i%40)) })
	path := filepath.Join(dir, "local.txt")
	writeFiles(t, dir, map[string]string{"local.txt": text})
	read := NewReadToolDefinition(dir, ReadToolOptions{})
	for _, r := range [][2]float64{{0, 0}, {1500, 10}} {
		params := map[string]any{"path": path}
		var offset, limit *float64
		if r[0] != 0 {
			params["offset"], params["limit"] = r[0], r[1]
			offset, limit = &r[0], &r[1]
		}
		res := mustExecute(t, read, params)
		wantText, wantDetails, _ := referenceRead(text, path, offset, limit)
		if res.Text() != wantText || !reflect.DeepEqual(res.Details, wantDetails) {
			t.Errorf("%v: %q", r, res.Text()[:100])
		}
	}
	if _, err := execute(read, map[string]any{"path": dir}, nil); err == nil || !strings.Contains(err.Error(), "is a directory") {
		t.Errorf("a folder: %v", err)
	}
	// A line over the byte limit is measured, not kept.
	big := chunkedOps{data: bytes.Repeat([]byte("x"), 3<<20), size: 64 * 1024}
	res := mustExecute(t, NewReadToolDefinition("/", ReadToolOptions{Operations: big}), map[string]any{"path": "big.log"})
	if res.Text() != "[Line 1 is 3.0MB, exceeds 50.0KB limit.]" {
		t.Errorf("a long line: %q", res.Text())
	}
}

// abortingOps read an endless file, and cancel their context at its third
// chunk.
type abortingOps struct {
	chunkedOps
	cancel func()
	chunks *int
}

func (o abortingOps) Open(string) (io.ReadCloser, error) {
	return io.NopCloser(readerFunc(func(p []byte) (int, error) {
		if *o.chunks++; *o.chunks == 3 {
			o.cancel()
		}
		return copy(p, "line\n"), nil
	})), nil
}

type readerFunc func(p []byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestReadStopsWhenAborted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	chunks := 0
	read := NewReadToolDefinition("/", ReadToolOptions{Operations: abortingOps{cancel: cancel, chunks: &chunks}})
	if _, err := executeCtx(ctx, read, map[string]any{"path": "/endless.log"}, nil); err == nil || err.Error() != "Operation aborted" {
		t.Errorf("%v after %d chunks", err, chunks)
	}
}
