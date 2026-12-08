package pirpc

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	native "groupbot/internal/execution/pi"
)

// The transport must put real image blocks on the wire; a text-only description
// would mean the model never sees the picture.
func TestNativePortSendsImageBlocks(t *testing.T) {
	if os.Getenv("GROUPBOT_NATIVE_CHAT_TEST") != "1" {
		t.Skip("set GROUPBOT_NATIVE_CHAT_TEST=1 to enable the native product test")
	}
	spec, f, _ := fixture(t)
	for _, key := range []string{"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if value := os.Getenv(key); value != "" {
			spec.Env = append(spec.Env, key+"="+value)
		}
	}
	source := image.NewRGBA(image.Rect(0, 0, 24, 18))
	for y := 0; y < 18; y++ {
		for x := 0; x < 24; x++ {
			source.Set(x, y, color.RGBA{R: uint8(x * 9), G: uint8(y * 12), B: 90, A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, source); err != nil {
		t.Fatal(err)
	}
	// The fixture model declares no input modalities, and Pi correctly drops
	// image blocks for a text-only model. Declare vision here so this test
	// proves the transport, not the fixture's model catalog.
	models := filepath.Join(filepath.Dir(spec.CWD), "agent", "models.json")
	body, err := os.ReadFile(models)
	if err != nil {
		t.Fatal(err)
	}
	patched := bytes.Replace(body, []byte(`{"id":"fixture","contextWindow":128000,"maxTokens":64}`), []byte(`{"id":"fixture","contextWindow":128000,"maxTokens":64,"input":["text","image"]}`), 1)
	if bytes.Equal(patched, body) {
		t.Fatalf("fixture model shape changed: %s", body)
	}
	if err = os.WriteFile(models, patched, 0o600); err != nil {
		t.Fatal(err)
	}
	extension, err := filepath.Abs("../../extensions/pi/groupbot.ts")
	if err != nil {
		t.Fatal(err)
	}
	port := native.ChatPort{Extension: extension}
	input := native.ChatSpec{Binary: spec.Binary, CWD: spec.CWD, SessionFile: spec.SessionFile, Create: true, Env: spec.Env, MaxSeconds: 30, Images: []native.Image{{MediaType: "image/png", Data: encoded.Bytes()}}}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	result := port.Run(ctx, input, "what is in this image", func(native.ChatEvent) error { return nil })
	if result.Code != "" {
		t.Fatalf("run failed: %+v", result)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		t.Fatal("provider never called")
	}
	last, _ := f.requests[len(f.requests)-1]["messages"].([]any)
	found := false
	for _, item := range last {
		message, _ := item.(map[string]any)
		blocks, ok := message["content"].([]any)
		if !ok {
			continue
		}
		for _, block := range blocks {
			entry, _ := block.(map[string]any)
			if entry["type"] == "image_url" || entry["type"] == "image" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("image block did not reach the provider: %+v", last)
	}
}
