//go:build linux || darwin

package pi

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenDiagnosticStageIdentifiesLocalReferenceFailures(t *testing.T) {
	if _, err := Open(context.Background(), Spec{SessionFile: "relative.jsonl", CWD: "/work", Extension: "/extension.ts"}); openDiagnosticStage(err) != "open_paths" {
		t.Fatalf("relative paths stage: %q (%v)", openDiagnosticStage(err), err)
	}
	root := t.TempDir()
	missingParent := filepath.Join(root, "missing", "session.jsonl")
	if _, err := Open(context.Background(), Spec{SessionFile: missingParent, CWD: root, Extension: "/extension.ts"}); openDiagnosticStage(err) != "open_session_parent" {
		t.Fatalf("missing parent stage: %q (%v)", openDiagnosticStage(err), err)
	}
	missingReference := filepath.Join(root, "session.jsonl")
	if _, err := Open(context.Background(), Spec{SessionFile: missingReference, CWD: root, Extension: "/extension.ts"}); openDiagnosticStage(err) != "open_session_reference" {
		t.Fatalf("missing reference stage: %q (%v)", openDiagnosticStage(err), err)
	}
}

func TestOpenDiagnosticSeparatesCLIStartupFromSessionIdentity(t *testing.T) {
	root := t.TempDir()
	binary := filepath.Join(root, "pi")
	spec := Spec{Binary: binary, CWD: root, SessionFile: filepath.Join(root, "session.jsonl"), Extension: filepath.Join(root, "extension.ts"), Create: true}
	for _, tc := range []struct{ script, code, stage string }{
		{"exit 1", "native_cli_start_failed", "open_rpc_state"},
		{`IFS= read -r _; printf '%s\n' '{"type":"response","id":"probe-1","command":"get_state","success":true,"data":{"sessionId":"foreign","sessionFile":"/unexpected.jsonl"}}'`, "native_open_failed", "open_session_identity"},
	} {
		if err := os.WriteFile(binary, []byte("#!/bin/sh\n"+tc.script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		client, err := Open(t.Context(), spec)
		if client != nil {
			client.Close()
			t.Fatal("unexpected successful Open")
		}
		if code, stage := chatOpenFailure(err); code != tc.code || stage != tc.stage {
			t.Fatalf("Open diagnostic %s:%s (%v), want %s:%s", code, stage, err, tc.code, tc.stage)
		}
	}
}
