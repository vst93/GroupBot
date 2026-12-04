//go:build linux || windows

package pirpc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"groupbot/internal/backup"
	"groupbot/internal/config"
	"groupbot/internal/privatefs"
	"groupbot/internal/runtime"
	"groupbot/internal/service"
	"groupbot/internal/storage"
)

func TestNativeProductBackupRestoreActualReference(t *testing.T) {
	port, spec, f, _ := productFixture(t)
	port.Env = spec.Env
	base := filepath.Join(t.TempDir(), "private")
	if err := privatefs.InitRoot(base); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "source")
	if err := config.Init(root); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(root, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err = json.Unmarshal(body, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["native_development"] = true
	cfg["native_extension"] = port.Extension
	body, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "config.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var store *storage.Store
	var worker *service.Service
	start := func(directory string) {
		t.Helper()
		var err error
		store, err = storage.OpenNativeDevelopment(filepath.Join(directory, "data", "groupbot.db"))
		if err != nil {
			t.Fatal(err)
		}
		worker, err = service.StartNative(store, runtime.Mock{}, 2, 16384, &port, filepath.Join(directory, "runtimes", "pi-native"))
		if err != nil {
			store.Close()
			t.Fatal(err)
		}
	}
	stop := func() { worker.Close(); store.Close(); worker = nil }
	defer func() {
		if worker != nil {
			stop()
		}
	}()
	start(root)
	p, err := store.SaveNativeProfile(ctx, "owner", "", 0, storage.NativeProfile{Name: "Existing generated Profile", BinaryPath: spec.Binary, CWD: spec.CWD, AgentDir: spec.AgentDir, TrustMode: "personal_trusted_local", MaxRunSeconds: 30})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := store.CreateNativeAgent(ctx, "owner", "Backup native assistant", "", p.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	conversation, err := store.CreateConversation(ctx, "owner", agent.ID, "Backup continuity")
	if err != nil {
		t.Fatal(err)
	}
	send := func(key, text string) {
		t.Helper()
		_, r, _, err := store.Send(ctx, "owner", conversation.ID, key, text)
		if err != nil {
			t.Fatal(err)
		}
		worker.Changed()
		for {
			signal := worker.EventSignal()
			got, err := store.Run(ctx, "owner", r.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status == "completed" {
				return
			}
			if got.Status != "queued" && got.Status != "running" {
				t.Fatalf("run failed: %+v", got)
			}
			select {
			case <-signal:
			case <-ctx.Done():
				t.Fatal("native run did not settle")
			}
		}
	}
	send("first", "backup original marker")
	before, err := store.NativeSessions(ctx, "owner", conversation.ID)
	if err != nil || len(before) != 1 || before[0].State != "ready" {
		t.Fatalf("reference: %+v %v", before, err)
	}
	stop() // No original executor/store remains alive during backup or restore.
	sourceFile := filepath.Join(root, "runtimes", "pi-native", before[0].Reference)
	original, err := os.ReadFile(sourceFile)
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(base, "backup.tar.gz")
	if _, err = backup.Create(ctx, root, archive); err != nil {
		t.Fatalf("create backup: %v", err)
	}
	assertPrivateFile(t, archive)
	restored := filepath.Join(base, "restored")
	if _, err = backup.Restore(ctx, archive, restored); err != nil {
		t.Fatalf("restore backup: %v", err)
	}
	assertPrivateFile(t, filepath.Join(restored, "owner.token"))
	restoredFile := filepath.Join(restored, "runtimes", "pi-native", before[0].Reference)
	copied, err := os.ReadFile(restoredFile)
	if err != nil || string(copied) != string(original) {
		t.Fatal("actual native file changed in backup")
	}
	assertPrivateFile(t, restoredFile)
	start(restored)
	send("second", "backup restored marker")
	after, err := store.NativeSessions(ctx, "owner", conversation.ID)
	if err != nil || len(after) != 1 || after[0] != before[0] {
		t.Fatal("restoration replaced native context")
	}
	unchanged, err := os.ReadFile(sourceFile)
	if err != nil || string(unchanged) != string(original) {
		t.Fatal("restored executor wrote the source native file")
	}
	if f.count() != 2 {
		t.Fatalf("restoration duplicated model work: calls=%d", f.count())
	}
	f.mu.Lock()
	messages := f.requests[1]["messages"].([]any)
	count := 0
	for _, item := range messages {
		m := item.(map[string]any)
		if m["role"] == "user" && strings.Contains(fixtureText(m["content"]), "backup original marker") {
			count++
		}
	}
	f.mu.Unlock()
	if count != 1 {
		t.Fatalf("native backup history omitted/replayed: %d", count)
	}
	t.Log("Backup and restored files passed private permission checks. Pi resumed the same Session row in the new data root. Source bytes were unchanged and the loopback Provider received exactly two requests.")
}

func assertPrivateFile(t *testing.T, path string) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := privatefs.CheckToken(file); err != nil {
		t.Fatalf("%s is not private: %v", filepath.Base(path), err)
	}
}
