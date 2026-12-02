package main

import (
	"context"
	"encoding/json"
	"fmt"
	native "groupbot/internal/execution/pi"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDesktopRemoteAvoidsLocalInitAndRejectsCredentialURLs(t *testing.T) {
	root := filepath.Join(t.TempDir(), "absent")
	for _, addr := range []string{"http://example.com", "https://user@example.com", "https://example.com/a", "https://example.com/?token=x", "https://example.com/#fragment"} {
		if desktop(root, addr, func(string) error { t.Fatal("opened invalid URL"); return nil }) == nil {
			t.Fatalf("accepted %s", addr)
		}
	}
	var opened string
	if err := desktop(root, "https://example.com:444", func(u string) error { opened = u; return nil }); err != nil || opened != "https://example.com:444/" {
		t.Fatal("remote launch", err, opened)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("remote launch touched local data")
	}
}

func TestDesktopLaunchesEmbeddedService(t *testing.T) {
	if root := os.Getenv("GROUPBOT_TEST_DESKTOP_ROOT"); root != "" {
		err := desktop(root, "", func(target string) error {
			res, err := http.Get(target)
			if err != nil || res.StatusCode != 200 {
				os.Exit(2)
			}
			res.Body.Close()
			token, err := os.ReadFile(filepath.Join(root, "owner.token"))
			if err != nil {
				os.Exit(3)
			}
			req, err := http.NewRequest("GET", target+"api/v1/status", nil)
			if err != nil {
				os.Exit(4)
			}
			req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
			res, err = http.DefaultClient.Do(req)
			if err != nil || res.StatusCode != 200 {
				os.Exit(5)
			}
			var status struct {
				Ready bool `json:"native_chat_ready"`
			}
			if json.NewDecoder(res.Body).Decode(&status) != nil || status.Ready != native.PlatformSupported {
				os.Exit(6)
			}
			res.Body.Close()
			os.Exit(0)
			return nil
		})
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "local")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDesktopLaunchesEmbeddedService$")
		cmd.Env = append(os.Environ(), "GROUPBOT_LISTEN=127.0.0.1:0", "GROUPBOT_TEST_DESKTOP_ROOT="+root)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("desktop launch %d: %v %s", attempt, err, out)
		}
	}
}

func TestDesktopPreservesPartialRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "config.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := desktop(root, "", func(string) error { return fmt.Errorf("unexpected open") }); err == nil {
		t.Fatal("opened invalid data")
	}
	if _, err := os.Stat(filepath.Join(root, "owner.token")); !os.IsNotExist(err) {
		t.Fatal("desktop recreated missing credential")
	}
}
