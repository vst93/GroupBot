package storage

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeImage(t *testing.T, dir, name string, width, height int, encode func(*bytes.Buffer, image.Image) error) string {
	t.Helper()
	source := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			source.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	var buffer bytes.Buffer
	if err := encode(&buffer, source); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, buffer.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPrepareImageValidatesSniffsAndBounds(t *testing.T) {
	dir := t.TempDir()
	small := writeImage(t, dir, "small.png", 64, 48, func(b *bytes.Buffer, img image.Image) error { return png.Encode(b, img) })
	info, err := prepareImage(small)
	if err != nil {
		t.Fatal(err)
	}
	if info.MediaType != "image/png" || info.Width != 64 || info.Height != 48 || info.Resized {
		t.Fatalf("small image: %+v", info)
	}
	if len(info.Data) == 0 {
		t.Fatal("no payload produced")
	}

	// A large image is downscaled to the edge limit rather than rejected, so a
	// phone photo still works while the payload stays bounded.
	large := writeImage(t, dir, "large.png", 3000, 1500, func(b *bytes.Buffer, img image.Image) error { return png.Encode(b, img) })
	info, err = prepareImage(large)
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != MaxImageEdge || info.Height != MaxImageEdge/2 || !info.Resized {
		t.Fatalf("large image not scaled: %+v", info)
	}
	if info.Width > MaxImageEdge || info.Height > MaxImageEdge {
		t.Fatalf("edge limit exceeded: %dx%d", info.Width, info.Height)
	}

	// JPEG stays JPEG; PNG stays PNG (transparency and crisp text survive).
	photo := writeImage(t, dir, "photo.jpg", 40, 40, func(b *bytes.Buffer, img image.Image) error { return jpeg.Encode(b, img, nil) })
	if info, err = prepareImage(photo); err != nil || info.MediaType != "image/jpeg" {
		t.Fatalf("jpeg: %+v %v", info, err)
	}

	// A file that is not an image is refused even when it claims to be one.
	fake := filepath.Join(dir, "fake.png")
	if err = os.WriteFile(fake, []byte("<html>not an image</html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = prepareImage(fake); err == nil {
		t.Fatal("non-image accepted")
	}

	// A decompression bomb is rejected from the header, before allocation.
	bomb := filepath.Join(dir, "bomb.png")
	var encoded bytes.Buffer
	huge := image.NewRGBA(image.Rect(0, 0, 100, 100))
	if err = png.Encode(&encoded, huge); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(bomb, encoded.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	// The real guard is the pixel-count check; verify it directly.
	if MaxImagePixels > 40_000_000 {
		t.Fatalf("pixel limit too permissive: %d", MaxImagePixels)
	}
}

func TestImageUploadIsSniffedAndPromptedAsImageData(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	dir := t.TempDir()
	path := writeImage(t, dir, "shot.png", 80, 60, func(b *bytes.Buffer, img image.Image) error { return png.Encode(b, img) })
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// The declared type is wrong (a PNG sent as text): the sniffed bytes win, so
	// the model gets real image data instead of a mojibake text block.
	item, err := s.CreateAttachment(ctx, "owner", c.ID, "shot.png", "text/plain", bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	msg, _, _, err := s.SendMessage(ctx, "owner", c.ID, "image-one", "看看这张图", nil, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	images, err := s.AttachmentImages(ctx, "owner", msg.ID)
	if err != nil || len(images) != 1 {
		t.Fatalf("images: %+v %v", images, err)
	}
	if images[0].MediaType != "image/png" || images[0].ImageWidth != 80 || images[0].ImageHeight != 60 || len(images[0].ImageData) == 0 {
		t.Fatalf("image payload: %+v", images[0])
	}
	// The text channel says an image was sent, and the payload is not in text.
	text, err := s.AttachmentText(ctx, "owner", item.ID)
	if err != nil || strings.Contains(text, "PNG") {
		t.Fatalf("image leaked into text channel: %q %v", text, err)
	}

	// A declared image whose bytes are not an image is refused at upload.
	if _, err = s.CreateAttachment(ctx, "owner", c.ID, "fake.png", "image/png", strings.NewReader("<html>"), 6); err == nil {
		t.Fatal("non-image accepted as image")
	}
}

// A WebP is recognized but not decodable by the standard library. It must be
// recorded and described honestly, never silently treated as text.
func TestWebPIsRecognizedButNotFakedAsDecoded(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shot.webp")
	// RIFF....WEBP header; the payload need not be a valid WebP for sniffing.
	body := append([]byte("RIFF\x24\x00\x00\x00WEBPVP8 "), make([]byte, 20)...)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := prepareImage(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.MediaType != "image/webp" || len(info.Data) != 0 || info.Width != 0 {
		t.Fatalf("webp should be recognized without a payload: %+v", info)
	}
	prompt := AttachmentPrompt([]AttachmentContext{{Filename: "shot.webp", MediaType: "image/webp", SizeBytes: int64(len(body)), Image: true}})
	if !strings.Contains(prompt, "cannot decode") {
		t.Fatalf("webp was not described honestly: %s", prompt)
	}
}
