//go:build linux

package acp

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCodexACPBridgeUnauthenticatedSession(t *testing.T) {
	prefix := os.Getenv("GROUPBOT_TEST_ACP_PREFIX")
	if prefix == "" {
		t.Skip("set GROUPBOT_TEST_ACP_PREFIX to an npm prefix containing @agentclientprotocol/codex-acp")
	}
	modules, err := filepath.Abs(filepath.Join(prefix, "node_modules"))
	if err != nil {
		t.Fatal(err)
	}
	codex, err := exec.LookPath("codex")
	if err != nil {
		t.Fatal(err)
	}
	codex, err = filepath.EvalSymlinks(codex)
	if err != nil {
		t.Fatal(err)
	}
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	client := &Client{
		Command: bwrap,
		Env:     []string{"PATH=/usr/bin", "LC_ALL=C"},
		Args: []string{
			"--unshare-net", "--unshare-pid", "--die-with-parent",
			"--ro-bind", "/usr", "/usr", "--ro-bind", "/etc/ld.so.cache", "/etc/ld.so.cache",
			"--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
			"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp",
			"--dir", "/tmp/home", "--dir", "/tmp/home/.codex",
			"--setenv", "HOME", "/tmp/home", "--setenv", "CODEX_HOME", "/tmp/home/.codex",
			"--setenv", "NO_BROWSER", "1", "--setenv", "INITIAL_AGENT_MODE", "read-only",
			"--setenv", "CODEX_PATH", "/bridge-bin/codex",
			"--ro-bind", codex, "/bridge-bin/codex", "--ro-bind", modules, "/bridge/node_modules",
			"--ro-bind", work, work, "--chdir", work,
			"/usr/bin/node", "/bridge/node_modules/@agentclientprotocol/codex-acp/dist/index.js",
		},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	// start exercises initialize and session/new without sending session/prompt.
	s, err := client.start(ctx, Request{SessionKey: "probe", CWD: work})
	if s != nil {
		s.close()
	}
	if !errors.Is(err, ErrProtocol) || !strings.Contains(err.Error(), "Authentication required") {
		t.Fatalf("expected authentication refusal after initialize, got %v", err)
	}
	t.Log("ACP v1 initialize accepted, session/new returned Authentication required")
}
