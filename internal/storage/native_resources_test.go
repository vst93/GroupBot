package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func nativeResourceFixture(t *testing.T, s *Store, p NativeProfile, agent Agent, cwd, agentDir string) {
	t.Helper()
	if err := os.MkdirAll(cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(filepath.Dir(cwd), "pi")
	if err := os.WriteFile(binary, []byte("fixture"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE native_profiles SET binary_path=?,cwd=?,agent_dir=? WHERE id=? AND generation=?", binary, cwd, agentDir, p.ID, p.Generation); err != nil {
		t.Fatal(err)
	}
	_ = agent
}

func resourceConfig(nativeDir, extension, apiURL, home string) *NativeResourceConfig {
	return &NativeResourceConfig{
		NativeDir:     nativeDir,
		Extension:     extension,
		APIURL:        apiURL,
		Env:           []string{"HOME=" + home, "PATH=/usr/bin"},
		AllowParallel: true,
	}
}

func TestNativeResourceClaimsConflictReleaseAndStaleIsolation(t *testing.T) {
	s, p, firstAgent, firstConversation := nativeFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	firstCWD := filepath.Join(root, "cwd-first")
	firstAgentDir := filepath.Join(root, "agent-first")
	nativeResourceFixture(t, s, p, firstAgent, firstCWD, firstAgentDir)

	secondProfile, err := s.SaveNativeProfile(ctx, "owner", "", 0, NativeProfile{
		Name: "Independent Pi", BinaryPath: filepath.Join(root, "pi-second"), CWD: filepath.Join(root, "cwd-second"), AgentDir: filepath.Join(root, "agent-second"), TrustMode: "personal_trusted_local", MaxRunSeconds: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(secondProfile.CWD, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(secondProfile.AgentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secondProfile.BinaryPath, []byte("fixture"), 0o700); err != nil {
		t.Fatal(err)
	}
	secondAgent, err := s.CreateNativeAgent(ctx, "owner", "Independent", "Be concise", secondProfile.ID, secondProfile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	secondConversation, err := s.CreateConversation(ctx, "owner", secondAgent.ID, "Independent")
	if err != nil {
		t.Fatal(err)
	}
	first := send(t, s, firstConversation, "first", "first resource claim")
	second := send(t, s, secondConversation, "second", "second resource claim")
	extension := filepath.Join(root, "extension.ts")
	if err := os.WriteFile(extension, []byte("export default {}"), 0o600); err != nil {
		t.Fatal(err)
	}
	secondExtension := filepath.Join(root, "extension-second.ts")
	if err := os.WriteFile(secondExtension, []byte("export default {}"), 0o600); err != nil {
		t.Fatal(err)
	}
	firstCfg := resourceConfig(filepath.Join(root, "native-first"), extension, "http://127.0.0.1:1", filepath.Join(root, "home-first"))
	secondCfg := resourceConfig(filepath.Join(root, "native-second"), secondExtension, "http://127.0.0.1:2", filepath.Join(root, "home-second"))
	if err := os.MkdirAll(firstCfg.NativeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(secondCfg.NativeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "home-first", ".pi", "agent"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "home-second", ".pi", "agent"), 0o700); err != nil {
		t.Fatal(err)
	}

	claimed, err := s.ClaimAvailable(ctx, ClaimLimits{Native: true, NativeResources: firstCfg})
	if err != nil || claimed.ID != first.ID {
		t.Fatalf("first resource claim: %+v %v", claimed, err)
	}
	secondClaimed, err := s.ClaimAvailable(ctx, ClaimLimits{Native: true, NativeResources: secondCfg})
	if err != nil || secondClaimed.ID != second.ID {
		t.Fatalf("independent resource claim: %+v %v", secondClaimed, err)
	}
	var firstResources int
	if err := s.db.QueryRow("SELECT count(*) FROM native_execution_resources WHERE run_id=? AND state='open'", first.ID).Scan(&firstResources); err != nil || firstResources == 0 {
		t.Fatalf("missing durable resource claims: %d %v", firstResources, err)
	}
	if _, err := s.ClaimAvailable(ctx, ClaimLimits{Native: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown resource fallback crossed a fine-grained claim: %v", err)
	}

	thirdConversation, err := s.CreateConversation(ctx, "owner", firstAgent.ID, "Shared Profile")
	if err != nil {
		t.Fatal(err)
	}
	third := send(t, s, thirdConversation, "third", "shared profile must wait")
	if _, err := s.ClaimAvailable(ctx, ClaimLimits{Native: true, NativeResources: firstCfg}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("shared resources were reused: %v", err)
	}

	for _, run := range []Run{claimed, secondClaimed} {
		if err := s.NativeDeliverySubmitted(ctx, run, "native-"+run.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.NativeDeliveryAccepted(ctx, run); err != nil {
			t.Fatal(err)
		}
		if err := s.CompleteNative(ctx, run, NativeOutcome{Text: "settled", Settled: true, Stopped: true, Persisted: true}); err != nil {
			t.Fatal(err)
		}
	}
	var retained, openSecond int
	if err := s.db.QueryRow("SELECT count(*) FROM native_execution_resources WHERE run_id=? AND state='retained'", first.ID).Scan(&retained); err != nil || retained != 0 {
		t.Fatalf("settled resources retained: %d %v", retained, err)
	}
	if err := s.db.QueryRow("SELECT count(*) FROM native_execution_resources WHERE run_id=? AND state='open'", second.ID).Scan(&openSecond); err != nil || openSecond != 0 {
		t.Fatalf("second resource claims left open: %d %v", openSecond, err)
	}
	claimedThird, err := s.ClaimAvailable(ctx, ClaimLimits{Native: true, NativeResources: firstCfg})
	if err != nil || claimedThird.ID != third.ID {
		t.Fatalf("released shared resources not reusable: %+v %v", claimedThird, err)
	}
	if err := s.CompleteNative(ctx, claimed, NativeOutcome{Code: "late-stale-callback", Settled: true, Stopped: true, Persisted: true}); !errors.Is(err, ErrInactive) {
		t.Fatalf("stale callback changed a later claim: %v", err)
	}
	if err := s.CompleteNative(ctx, claimedThird, NativeOutcome{Code: "native_unknown", Stopped: false}); err != nil {
		t.Fatal(err)
	}
	var secondRetained int
	if err := s.db.QueryRow("SELECT count(*) FROM native_execution_resources WHERE run_id=? AND state='retained'", secondClaimed.ID).Scan(&secondRetained); err != nil || secondRetained != 0 {
		t.Fatalf("first completion changed second resources: %d %v", secondRetained, err)
	}
}
