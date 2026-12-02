//go:build linux || darwin

package pi

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChatRejectsInvalidReferencesBeforeLaunch(t *testing.T) {
	root := t.TempDir()
	binary, extension := filepath.Join(root, "pi"), filepath.Join(root, "extension.ts")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexit 99\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extension, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"missing-binary", "not-executable", "missing-cwd", "missing-profile", "relative-profile", "missing-extension", "slash-command", "oversized-input"} {
		t.Run(scenario, func(t *testing.T) {
			p := ChatPort{Extension: extension}
			spec := ChatSpec{Binary: binary, CWD: root, SessionFile: filepath.Join(root, "absent.jsonl"), Create: true, MaxSeconds: 5}
			text := "new instruction"
			switch scenario {
			case "missing-binary":
				spec.Binary = filepath.Join(root, "absent")
			case "not-executable":
				spec.Binary = extension
			case "missing-cwd":
				spec.CWD = filepath.Join(root, "absent")
			case "missing-profile":
				spec.AgentDir = filepath.Join(root, "absent-profile")
			case "relative-profile":
				spec.AgentDir = "profile"
			case "missing-extension":
				p.Extension = filepath.Join(root, "absent.ts")
			case "slash-command":
				text = " \n/compact"
			case "oversized-input":
				text = strings.Repeat("x", 64*1024+1)
			}
			result := p.Run(context.Background(), spec, text, func(ChatEvent) error { t.Fatal("submitted invalid input"); return nil })
			if !result.Stopped || result.Submitted || result.NativeID != "" || !strings.HasPrefix(result.Code, "native_") {
				t.Fatalf("invalid preflight: %+v", result)
			}
			if _, err := os.Stat(spec.SessionFile); !os.IsNotExist(err) {
				t.Fatal("created native file")
			}
			if _, err := os.Stat(filepath.Join(root, "absent-profile")); !os.IsNotExist(err) {
				t.Fatal("created replacement Profile")
			}
		})
	}
}
