package tools

import (
	"bytes"
	"encoding/binary"
	"io"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// imageTypeSniffBytes are how many leading bytes tell an image's type.
const imageTypeSniffBytes = 4100

var pngSignature = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}

// DetectSupportedImageMimeType is the type of the picture b starts, when
// it is one read sends as a picture: JPEG, PNG (not animated), GIF, WebP
// or BMP. Empty for anything else.
func DetectSupportedImageMimeType(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		if len(b) > 3 && b[3] == 0xf7 {
			return ""
		}
		return "image/jpeg"
	case bytes.HasPrefix(b, pngSignature):
		if isPng(b) && !isAnimatedPng(b) {
			return "image/png"
		}
		return ""
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return "image/gif"
	case bytes.HasPrefix(b, []byte("RIFF")) && len(b) >= 12 && string(b[8:12]) == "WEBP":
		return "image/webp"
	case bytes.HasPrefix(b, []byte("BM")) && isBmp(b):
		return "image/bmp"
	}
	return ""
}

// detectSupportedImageMimeTypeFromFile is DetectSupportedImageMimeType of
// the file's first bytes.
func detectSupportedImageMimeTypeFromFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	// Windows reads a folder as "Incorrect function."
	if info, err := f.Stat(); err == nil && info.IsDir() {
		return "", &fs.PathError{Op: "read", Path: path, Err: syscall.EISDIR}
	}
	head := make([]byte, imageTypeSniffBytes)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return "", err
	}
	return DetectSupportedImageMimeType(head[:n]), nil
}

func isPng(b []byte) bool {
	return len(b) >= 16 && binary.BigEndian.Uint32(b[8:]) == 13 && string(b[12:16]) == "IHDR"
}

func isAnimatedPng(b []byte) bool {
	offset := len(pngSignature)
	for offset+8 <= len(b) {
		switch string(b[offset+4 : offset+8]) {
		case "acTL":
			return true
		case "IDAT":
			return false
		}
		next := offset + 8 + int(binary.BigEndian.Uint32(b[offset:])) + 4
		if next <= offset || next > len(b) {
			return false
		}
		offset = next
	}
	return false
}

func isBmp(b []byte) bool {
	if len(b) < 26 {
		return false
	}
	le32 := func(at int) uint32 { return binary.LittleEndian.Uint32(b[at:]) }
	le16 := func(at int) uint16 { return binary.LittleEndian.Uint16(b[at:]) }
	declaredFileSize, pixelDataOffset, dibHeaderSize := le32(2), le32(10), le32(14)
	if declaredFileSize != 0 && declaredFileSize < 26 ||
		uint64(pixelDataOffset) < 14+uint64(dibHeaderSize) ||
		declaredFileSize != 0 && pixelDataOffset >= declaredFileSize {
		return false
	}
	var planes, bitsPerPixel uint16
	switch {
	case dibHeaderSize == 12:
		planes, bitsPerPixel = le16(22), le16(24)
	case dibHeaderSize >= 40 && dibHeaderSize <= 124:
		if len(b) < 30 {
			return false
		}
		planes, bitsPerPixel = le16(26), le16(28)
	default:
		return false
	}
	return planes == 1 && slices.Contains([]uint16{1, 4, 8, 16, 24, 32}, bitsPerPixel)
}

// ImageResizeOptions are the limits a picture is fitted to; zero is the
// default (DefaultImageResizeOptions).
type ImageResizeOptions struct {
	MaxWidth  int
	MaxHeight int
	// MaxBytes limits the base64 of the encoded picture.
	MaxBytes    int
	JpegQuality int
}

// DefaultImageResizeOptions are 2000 by 2000 pixels, 4.5 MB of base64
// (below Anthropic's 5 MB) and JPEG quality 80.
var DefaultImageResizeOptions = ImageResizeOptions{MaxWidth: 2000, MaxHeight: 2000, MaxBytes: 4.5 * 1024 * 1024, JpegQuality: 80}

// withDefaults is o with DefaultImageResizeOptions for its zero fields.
func (o ImageResizeOptions) withDefaults() ImageResizeOptions {
	d := DefaultImageResizeOptions
	if o.MaxWidth != 0 {
		d.MaxWidth = o.MaxWidth
	}
	if o.MaxHeight != 0 {
		d.MaxHeight = o.MaxHeight
	}
	if o.MaxBytes != 0 {
		d.MaxBytes = o.MaxBytes
	}
	if o.JpegQuality != 0 {
		d.JpegQuality = o.JpegQuality
	}
	return d
}

// ResizedImage is a picture fitted to ImageResizeOptions.
type ResizedImage struct {
	Data           []byte
	MimeType       string
	OriginalWidth  int
	OriginalHeight int
	Width          int
	Height         int
	WasResized     bool
}

// ImageProcessor converts and resizes pictures for read: the standard
// library decodes neither WebP nor BMP, so the app supplies it.
type ImageProcessor interface {
	// ConvertToPNG is the picture data as PNG; false when it cannot be.
	ConvertToPNG(data []byte) ([]byte, bool)
	// Resize fits the picture within o (every field set): within the
	// pixels, then under MaxBytes, as PNG or JPEG, whichever is smaller,
	// at lower JPEG quality and then smaller sizes as needed. False when
	// nothing fits.
	Resize(data []byte, mimeType string, o ImageResizeOptions) (ResizedImage, bool)
}

// processedImage is a picture ready to send, or the message for one that
// is not (ok false).
type processedImage struct {
	ok       bool
	data     []byte
	mimeType string
	hints    []string
	message  string
}

func baseMimeType(mimeType string) string {
	base, _, _ := strings.Cut(mimeType, ";")
	return strings.ToLower(strings.TrimSpace(base))
}

func normalizeSupportedImageMimeType(mimeType string) string {
	switch m := baseMimeType(mimeType); m {
	case "image/png", "image/gif", "image/webp":
		return m
	case "image/jpeg", "image/jpg":
		return "image/jpeg"
	}
	return ""
}

func conversionHint(from, to string) string {
	if from == "" || from == to {
		return ""
	}
	return "[Image converted from " + from + " to " + to + ".]"
}

// formatDimensionNote tells the model how a resized picture's coordinates
// map to the original's.
func formatDimensionNote(r ResizedImage) string {
	if !r.WasResized {
		return ""
	}
	scale := float64(r.OriginalWidth) / float64(r.Width)
	return "[Image: original " + strconv.Itoa(r.OriginalWidth) + "x" + strconv.Itoa(r.OriginalHeight) +
		", displayed at " + strconv.Itoa(r.Width) + "x" + strconv.Itoa(r.Height) +
		". Multiply coordinates by " + toFixed(scale, 2) + " to map to original image.]"
}

// processImage readies a picture to send: as PNG when its type is not one
// models take, and resized unless autoResize is off. A nil p converts and
// resizes nothing.
func processImage(p ImageProcessor, data []byte, mimeType string, autoResize bool, o ImageResizeOptions) processedImage {
	normalized, convertedFrom := normalizeSupportedImageMimeType(mimeType), ""
	if normalized == "" {
		png, ok := []byte(nil), false
		if p != nil {
			png, ok = p.ConvertToPNG(data)
		}
		if !ok {
			return processedImage{message: "[Image omitted: could not be converted to a supported inline image format.]"}
		}
		data, normalized, convertedFrom = png, "image/png", baseMimeType(mimeType)
	}
	var hints []string
	if !autoResize {
		if h := conversionHint(convertedFrom, normalized); h != "" {
			hints = append(hints, h)
		}
		return processedImage{ok: true, data: data, mimeType: normalized, hints: hints}
	}
	var resized ResizedImage
	ok := false
	if p != nil {
		resized, ok = p.Resize(data, normalized, o.withDefaults())
	}
	if !ok {
		return processedImage{message: "[Image omitted: could not be resized below the inline image size limit.]"}
	}
	if h := conversionHint(convertedFrom, resized.MimeType); h != "" {
		hints = append(hints, h)
	}
	if n := formatDimensionNote(resized); n != "" {
		hints = append(hints, n)
	}
	return processedImage{ok: true, data: resized.Data, mimeType: resized.MimeType, hints: hints}
}
