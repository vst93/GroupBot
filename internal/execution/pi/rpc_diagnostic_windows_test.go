//go:build windows

package pi

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOpenDiagnosticStageIdentifiesLocalReferenceFailures(t *testing.T) {
	if _, err := Open(context.Background(), Spec{SessionFile: "relative.jsonl", CWD: `C:\work`, Extension: `C:\extension.ts`}); openDiagnosticStage(err) != "open_paths" {
		t.Fatalf("relative paths stage: %q (%v)", openDiagnosticStage(err), err)
	}
	root := t.TempDir()
	missingParent := filepath.Join(root, "missing", "session.jsonl")
	if _, err := Open(context.Background(), Spec{SessionFile: missingParent, CWD: root, Extension: `C:\extension.ts`}); openDiagnosticStage(err) != "open_session_parent" {
		t.Fatalf("missing parent stage: %q (%v)", openDiagnosticStage(err), err)
	}
	missingReference := filepath.Join(root, "session.jsonl")
	if _, err := Open(context.Background(), Spec{SessionFile: missingReference, CWD: root, Extension: `C:\extension.ts`}); openDiagnosticStage(err) != "open_session_reference" {
		t.Fatalf("missing reference stage: %q (%v)", openDiagnosticStage(err), err)
	}
}
