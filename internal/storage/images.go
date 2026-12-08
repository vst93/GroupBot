package storage

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	// Register the decoders image.Decode dispatches to.
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
)

// Image handling is a storage-level capability, not an attachment detail: every
// caller that can attach a file must get the same sniffing, dimension limits and
// downscaling. The declared Content-Type is never trusted, because a caller can
// claim image/png for an HTML file and the model would then be handed garbage.
const (
	// MaxImagePixels rejects decompression bombs: a 20k x 20k PNG is a few
	// hundred KB on disk and tens of GB decoded.
	MaxImagePixels = 40_000_000
	// MaxImageEdge bounds one side. Models downsample anyway, and a large edge
	// mostly costs tokens.
	MaxImageEdge = 2048
	// MaxImagePayloadBytes bounds the base64 payload placed in one prompt.
	MaxImagePayloadBytes = 4 * 1024 * 1024
)

// ImageInfo is what a prompt needs: a bounded, re-encoded payload and enough
// metadata to explain what was sent.
type ImageInfo struct {
	MediaType string
	Width     int
	Height    int
	Bytes     int
	Data      []byte
	// Resized reports that the original was larger than MaxImageEdge or was
	// re-encoded, so the caller can tell the model the resolution changed.
	Resized bool
}

var (
	errNotAnImage  = errors.New("not a decodable image")
	errImageLimits = errors.New("image exceeds dimension limits")
)

// sniffImageType returns the real media type from magic bytes. WebP is detected
// but not decoded: Go's standard library has no WebP decoder, so the caller
// stores it and the prompt says it cannot be read rather than guessing.
func sniffImageType(head []byte) string {
	switch {
	case len(head) >= 8 && bytes.Equal(head[:8], []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case len(head) >= 3 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF:
		return "image/jpeg"
	case len(head) >= 6 && (bytes.Equal(head[:6], []byte("GIF87a")) || bytes.Equal(head[:6], []byte("GIF89a"))):
		return "image/gif"
	case len(head) >= 12 && bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")):
		return "image/webp"
	}
	return ""
}

// decodeImageConfig returns the true dimensions and the concrete format. It
// decodes only the header, so a huge image is rejected before allocation.
func decodeImageConfig(reader io.Reader) (image.Config, string, error) {
	config, format, err := image.DecodeConfig(reader)
	if err != nil {
		return image.Config{}, "", errNotAnImage
	}
	if config.Width < 1 || config.Height < 1 {
		return image.Config{}, "", errNotAnImage
	}
	if config.Width > MaxImagePixels/config.Height {
		return image.Config{}, "", errImageLimits
	}
	return config, format, nil
}

// prepareImage reads an image file, validates it, and produces a bounded payload
// for a prompt. The returned bytes are re-encoded, never the original upload, so
// metadata (EXIF, GPS) is dropped along with the extra resolution.
func prepareImage(path string) (ImageInfo, error) {
	file, err := os.Open(path)
	if err != nil {
		return ImageInfo{}, err
	}
	defer file.Close()
	head := make([]byte, 16)
	read, _ := io.ReadFull(file, head)
	head = head[:read]
	mediaType := sniffImageType(head)
	if mediaType == "" {
		return ImageInfo{}, errNotAnImage
	}
	if mediaType == "image/webp" {
		// Recorded, but not decodable here; the caller must say so plainly.
		return ImageInfo{MediaType: mediaType}, nil
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return ImageInfo{}, err
	}
	config, format, err := decodeImageConfig(file)
	if err != nil {
		return ImageInfo{}, err
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return ImageInfo{}, err
	}
	source, _, err := image.Decode(file)
	if err != nil {
		return ImageInfo{}, errNotAnImage
	}
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	resized := false
	target := source
	if width > MaxImageEdge || height > MaxImageEdge {
		width, height = scaleToFit(width, height, MaxImageEdge)
		target = resize(source, width, height)
		resized = true
	}
	// PNG keeps transparency and sharp text; everything else becomes JPEG to
	// keep the payload small.
	outputType := "image/png"
	if format != "png" && format != "gif" {
		outputType = "image/jpeg"
	}
	var buffer bytes.Buffer
	if outputType == "image/png" {
		err = png.Encode(&buffer, target)
	} else {
		err = jpeg.Encode(&buffer, target, &jpeg.Options{Quality: 82})
	}
	if err != nil {
		return ImageInfo{}, errNotAnImage
	}
	// A re-encode that still exceeds the payload budget is reduced further once.
	if buffer.Len() > MaxImagePayloadBytes {
		width, height = scaleToFit(width, height, MaxImageEdge/2)
		buffer.Reset()
		if outputType == "image/png" {
			err = png.Encode(&buffer, resize(target, width, height))
		} else {
			err = jpeg.Encode(&buffer, resize(target, width, height), &jpeg.Options{Quality: 72})
		}
		if err != nil || buffer.Len() > MaxImagePayloadBytes {
			return ImageInfo{}, errImageLimits
		}
		resized = true
	}
	_ = config
	return ImageInfo{MediaType: outputType, Width: width, Height: height, Bytes: buffer.Len(), Data: buffer.Bytes(), Resized: resized}, nil
}

func scaleToFit(width, height, maxEdge int) (int, int) {
	if width <= maxEdge && height <= maxEdge {
		return width, height
	}
	if width >= height {
		next := maxEdge * height / width
		if next < 1 {
			next = 1
		}
		return maxEdge, next
	}
	next := maxEdge * width / height
	if next < 1 {
		next = 1
	}
	return next, maxEdge
}

// resize is a box filter: every destination pixel averages the source pixels it
// covers. It is not the highest quality scaler, but it is deterministic, has no
// dependencies, and avoids the aliasing of nearest-neighbour on downscales.
func resize(source image.Image, width, height int) image.Image {
	bounds := source.Bounds()
	sourceWidth, sourceHeight := bounds.Dx(), bounds.Dy()
	target := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		y0 := bounds.Min.Y + y*sourceHeight/height
		y1 := bounds.Min.Y + (y+1)*sourceHeight/height
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < width; x++ {
			x0 := bounds.Min.X + x*sourceWidth/width
			x1 := bounds.Min.X + (x+1)*sourceWidth/width
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var red, green, blue, alpha, count uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					r, g, b, a := source.At(sx, sy).RGBA()
					red += uint64(r)
					green += uint64(g)
					blue += uint64(b)
					alpha += uint64(a)
					count++
				}
			}
			if count == 0 {
				continue
			}
			target.Set(x, y, colorFromAverage(red/count, green/count, blue/count, alpha/count))
		}
	}
	return target
}

// base64Image is the RPC wire form: Pi expects {"type":"image","data":...,"mimeType":...}.
func base64Image(info ImageInfo) string {
	return base64.StdEncoding.EncodeToString(info.Data)
}

// colorFromAverage converts 16-bit averaged RGBA channels back to a color.
func colorFromAverage(red, green, blue, alpha uint64) color.RGBA {
	return color.RGBA{R: uint8(red >> 8), G: uint8(green >> 8), B: uint8(blue >> 8), A: uint8(alpha >> 8)}
}
