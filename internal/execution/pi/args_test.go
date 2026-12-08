package pi

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A Profile without extension inheritance must not let Pi discover its own
// extensions, packages or MCP servers: the macOS supervisor denies child
// processes, so a spawning one aborts Pi before the RPC handshake.
func TestNativeArgsRestrictExtensionLoading(t *testing.T) {
	spec := Spec{Extension: "/ext/groupbot.ts", SessionFile: "/sessions/s.jsonl", AgentDir: "/agent"}
	restricted := nativeArgs(spec)
	for _, want := range [][]string{{"--mode", "rpc"}, {"--no-extensions"}, {"--no-mcp"}, {"-e", "/ext/groupbot.ts"}, {"--session", "/sessions/s.jsonl"}, {"--agent-dir", "/agent"}} {
		if !containsRun(restricted, want) {
			t.Fatalf("restricted args missing %v: %v", want, restricted)
		}
	}
	inherited := nativeArgs(Spec{Extension: "/ext/groupbot.ts", SessionFile: "/sessions/s.jsonl", Mode: NativeProfileMode{InheritExtensions: true}})
	for _, unwanted := range []string{"--no-extensions", "--no-mcp"} {
		if slices.Contains(inherited, unwanted) {
			t.Fatalf("inherited args must not restrict extensions: %v", inherited)
		}
	}
	if !containsRun(inherited, []string{"-e", "/ext/groupbot.ts"}) {
		t.Fatalf("product extension missing: %v", inherited)
	}
	// A probe never opens a Session: proving startup must not create or reuse a file.
	probe := nativeArgs(Spec{Extension: "/ext/groupbot.ts", SessionFile: "/sessions/s.jsonl", NoSession: true})
	if slices.Contains(probe, "--session") || !slices.Contains(probe, "--no-session") {
		t.Fatalf("probe args must not bind a Session: %v", probe)
	}
}

func TestProbeRejectsUnusableProfileBeforeLaunch(t *testing.T) {
	root := t.TempDir()
	extension := writeFile(t, root, "extension.ts")
	for _, tc := range []struct {
		name  string
		spec  Spec
		stage string
	}{
		{"missing binary", Spec{Binary: root + "/absent", CWD: root, Extension: extension}, "probe_paths"},
		{"missing cwd", Spec{Binary: "/bin/sh", CWD: root + "/absent", Extension: extension}, "probe_paths"},
		{"missing extension", Spec{Binary: "/bin/sh", CWD: root, Extension: root + "/absent.ts"}, "probe_paths"},
		{"missing agent dir", Spec{Binary: "/bin/sh", CWD: root, Extension: extension, AgentDir: root + "/absent"}, "probe_paths"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := Probe(t.Context(), tc.spec); openDiagnosticStage(err) != tc.stage {
				t.Fatalf("stage %q (%v), want %q", openDiagnosticStage(err), err, tc.stage)
			}
		})
	}
}

// Pi that exits without answering the handshake is a startup failure, not a
// timeout: the two need different operator advice.
func TestHandshakeDistinguishesSilentExitFromTimeout(t *testing.T) {
	root := t.TempDir()
	binary := root + "/pi"
	if err := writeScript(binary, "exit 1"); err != nil {
		t.Fatal(err)
	}
	err := handshake(t.Context(), Spec{Binary: binary, CWD: root, Extension: writeFile(t, root, "extension.ts")})
	if stage := openDiagnosticStage(err); stage != "probe_rpc" {
		t.Fatalf("stage %q (%v), want probe_rpc", stage, err)
	}
	// A CLI that never answers and never exits must report a timeout instead.
	if err := writeScript(binary, "sleep 30"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if stage := openDiagnosticStage(handshake(ctx, Spec{Binary: binary, CWD: root, Extension: writeFile(t, root, "extension.ts")})); stage != "probe_timeout" {
		t.Fatalf("stage %q, want probe_timeout", stage)
	}
}

func TestCheckCLIReportsAnswersSeparatelyFromStartupFailure(t *testing.T) {
	root := t.TempDir()
	extension := writeFile(t, root, "extension.ts")
	port := ChatPort{Extension: extension}
	for _, tc := range []struct{ name, script, code string }{
		{
			name:   "answers handshake",
			script: `IFS= read -r _; printf '%s\n' '{"type":"response","id":"probe-start","command":"get_state","success":true,"data":{}}'`,
			code:   "",
		},
		{
			name:   "exits before answering",
			script: "exit 1",
			code:   "native_cli_startup_failed",
		},
		{
			name:   "rejects handshake",
			script: `IFS= read -r _; printf '%s\n' '{"type":"response","id":"probe-start","command":"get_state","success":false}'`,
			code:   "native_cli_startup_failed",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binary := root + "/pi"
			if err := writeScript(binary, tc.script); err != nil {
				t.Fatal(err)
			}
			if code := port.CheckCLI(t.Context(), ChatSpec{Binary: binary, CWD: root}); code != tc.code {
				t.Fatalf("code %q, want %q", code, tc.code)
			}
		})
	}
}

func containsRun(args, want []string) bool {
	for i := 0; i+len(want) <= len(args); i++ {
		if slices.Equal(args[i:i+len(want)], want) {
			return true
		}
	}
	return false
}

func writeFile(t *testing.T, root, name string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeScript(path, body string) error {
	return os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0700)
}

func TestNativeArgsPassesExplicitSkills(t *testing.T) {
	args := nativeArgs(Spec{SessionFile: "/work/s.jsonl", Extension: "/ext.ts", Skills: []string{"/skills/a", "/skills/b"}})
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--skill /skills/a --skill /skills/b") {
		t.Fatalf("skills not passed: %v", args)
	}
	// A Profile with no skills must not emit a stray flag.
	if strings.Contains(strings.Join(nativeArgs(Spec{SessionFile: "/s.jsonl", Extension: "/e.ts"}), " "), "--skill") {
		t.Fatal("empty skill list produced a flag")
	}
}
