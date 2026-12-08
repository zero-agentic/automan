package operator

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"
	"slices"

	_ "image/gif"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/zero-agentic/automan/harness/tools"
)

// imageProcessor converts and resizes the pictures the read tool sends, as
// pi's image-resize-core.ts does: within the pixels, then under the bytes,
// as PNG or JPEG, whichever is smaller, then at lower JPEG quality, then at
// three quarters of the size each time down to a pixel.
type imageProcessor struct{}

func (imageProcessor) ConvertToPNG(data []byte) ([]byte, bool) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	var b bytes.Buffer
	if png.Encode(&b, img) != nil {
		return nil, false
	}
	return b.Bytes(), true
}

func (imageProcessor) Resize(data []byte, mimeType string, o tools.ImageResizeOptions) (tools.ResizedImage, bool) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return tools.ResizedImage{}, false
	}
	w0, h0 := img.Bounds().Dx(), img.Bounds().Dy()
	if w0 <= o.MaxWidth && h0 <= o.MaxHeight && base64Len(len(data)) < o.MaxBytes {
		return tools.ResizedImage{Data: data, MimeType: mimeType, OriginalWidth: w0, OriginalHeight: h0, Width: w0, Height: h0}, true
	}
	w, h := w0, h0
	if w > o.MaxWidth {
		h, w = max(1, (h*o.MaxWidth+w/2)/w), o.MaxWidth
	}
	if h > o.MaxHeight {
		w, h = max(1, (w*o.MaxHeight+h/2)/h), o.MaxHeight
	}
	qualities := slices.Compact([]int{o.JpegQuality, 85, 70, 55, 40})
	for {
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
		type candidate struct {
			data []byte
			mime string
		}
		var pngData, jpegData bytes.Buffer
		png.Encode(&pngData, dst)
		var lower []candidate
		for i, q := range qualities {
			var b bytes.Buffer
			jpeg.Encode(&b, dst, &jpeg.Options{Quality: q})
			if i == 0 {
				jpegData = b
				continue
			}
			lower = append(lower, candidate{b.Bytes(), "image/jpeg"})
		}
		preferred := []candidate{{pngData.Bytes(), "image/png"}, {jpegData.Bytes(), "image/jpeg"}}
		if jpegData.Len() < pngData.Len() {
			preferred[0], preferred[1] = preferred[1], preferred[0]
		}
		for _, c := range append(preferred, lower...) {
			if base64Len(len(c.data)) < o.MaxBytes {
				return tools.ResizedImage{Data: c.data, MimeType: c.mime, OriginalWidth: w0, OriginalHeight: h0, Width: w, Height: h, WasResized: true}, true
			}
		}
		if w == 1 && h == 1 {
			return tools.ResizedImage{}, false
		}
		nw, nh := max(1, w*3/4), max(1, h*3/4)
		if nw == w && nh == h {
			return tools.ResizedImage{}, false
		}
		w, h = nw, nh
	}
}

// base64Len is the length of n bytes in base64.
func base64Len(n int) int { return base64.StdEncoding.EncodedLen(n) }
