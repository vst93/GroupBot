package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"groupbot/internal/config"
	"groupbot/internal/storage"
)

func TestBackupRestorePreservesAuthorityAndExcludesWorkspaces(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	root := filepath.Join(base, "source")
	if err := config.Init(root); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(filepath.Join(root, "data", "groupbot.db"))
	if err != nil {
		t.Fatal(err)
	}
	agent, err := store.CreateAgent(ctx, "owner", "Backup Agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	conversation, err := store.CreateConversation(ctx, "owner", agent.ID, "Durable chat")
	if err != nil {
		t.Fatal(err)
	}
	message, _, _, err := store.Send(ctx, "owner", conversation.ID, "backup-message", "BACKUP_MESSAGE_CANARY")
	if err != nil {
		t.Fatal(err)
	}
	memory, err := store.CreateMemory(ctx, "owner", storage.MemorySpec{ScopeType: "global", Kind: "decision", Content: "BACKUP_MEMORY_CANARY", Status: "active", Sensitivity: "normal"})
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateGroup(ctx, "owner", "Backup Group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(base, "external-workspace")
	if err = os.Mkdir(external, 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(external, "not-backed-up.txt"), []byte("EXTERNAL_CANARY"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = store.CreateWorkspaceRoot(ctx, "owner", group.ID, "External", external); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	runtimePath := filepath.Join(root, "runtimes", "pi-native", "session", "receipt.json")
	if err = os.MkdirAll(filepath.Dir(runtimePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(runtimePath, []byte(`{"run_id":"committed"}\n`), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(base, "backup.tar.gz")
	report, err := Create(ctx, root, archive)
	if err != nil {
		t.Fatal(err)
	}
	if report.ExternalWorkspaceCount != 1 || report.FileCount != 4 {
		t.Fatalf("bad report: %+v", report)
	}
	if info, err := os.Stat(archive); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("archive mode: %v %v", info, err)
	}
	manifest := readManifest(t, archive)
	if manifest.Scope.ExternalWorkspacesIncluded || manifest.Scope.ExternalWorkspaceCount != 1 {
		t.Fatalf("bad scope: %+v", manifest.Scope)
	}
	for _, file := range manifest.Files {
		if strings.Contains(file.Path, "external") {
			t.Fatalf("workspace entered archive: %s", file.Path)
		}
	}
	restored := filepath.Join(base, "restored")
	restoredReport, err := Restore(ctx, archive, restored)
	if err != nil {
		t.Fatal(err)
	}
	if restoredReport.ExternalWorkspaceCount != 1 {
		t.Fatalf("bad restore report: %+v", restoredReport)
	}
	if err = config.ValidateRestore(restored); err != nil {
		t.Fatal(err)
	}
	originalToken, _ := os.ReadFile(filepath.Join(root, "owner.token"))
	restoredToken, _ := os.ReadFile(filepath.Join(restored, "owner.token"))
	if string(originalToken) != string(restoredToken) {
		t.Fatal("owner token changed")
	}
	if info, err := os.Stat(filepath.Join(restored, "owner.token")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("token mode: %v %v", info, err)
	}
	if body, err := os.ReadFile(filepath.Join(restored, "runtimes", "pi-native", "session", "receipt.json")); err != nil || !strings.Contains(string(body), "committed") {
		t.Fatalf("runtime state: %q %v", body, err)
	}
	restoredStore, err := storage.Open(filepath.Join(restored, "data", "groupbot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer restoredStore.Close()
	messages, err := restoredStore.Messages(ctx, "owner", conversation.ID, 0, 10)
	if err != nil || len(messages) != 1 || messages[0].ID != message.ID || messages[0].Content != "BACKUP_MESSAGE_CANARY" {
		t.Fatalf("messages: %+v %v", messages, err)
	}
	gotMemory, err := restoredStore.Memory(ctx, "owner", memory.ID)
	if err != nil || gotMemory.Content != "BACKUP_MEMORY_CANARY" {
		t.Fatalf("memory: %+v %v", gotMemory, err)
	}
	roots, err := restoredStore.WorkspaceRoots(ctx, "owner", group.ID)
	if err != nil || len(roots) != 1 || roots[0].RootPath != external {
		t.Fatalf("workspace authority: %+v %v", roots, err)
	}
	if _, err = os.Stat(filepath.Join(restored, "external-workspace", "not-backed-up.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("external workspace content was copied")
	}
}

func TestBackupRequiresExclusiveStoreAndRejectsRuntimeSymlink(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "data")
	if err := config.Init(root); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(filepath.Join(root, "data", "groupbot.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Create(context.Background(), root, filepath.Join(base, "locked.tar.gz")); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("live store backup was not rejected: %v", err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = Create(context.Background(), root, filepath.Join(root, "inside.tar.gz")); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("inside output accepted: %v", err)
	}
	existing := filepath.Join(base, "existing.tar.gz")
	if err = os.WriteFile(existing, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = Create(context.Background(), root, existing); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("existing output overwritten: %v", err)
	}
	runtimeDir := filepath.Join(root, "runtimes")
	if err = os.MkdirAll(runtimeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(filepath.Join(root, "owner.token"), filepath.Join(runtimeDir, "leak")); err != nil {
		t.Fatal(err)
	}
	if _, err = Create(context.Background(), root, filepath.Join(base, "symlink.tar.gz")); err == nil || !strings.Contains(err.Error(), "symbolic links") {
		t.Fatalf("runtime symlink accepted: %v", err)
	}
}

func TestRestoreRejectsOverwriteTraversalLinksChecksumsAndCorruptDatabase(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(context.Background(), filepath.Join(base, "missing"), target); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("existing target accepted: %v", err)
	}
	cases := []struct {
		name   string
		files  []archiveFile
		mutate func(*Manifest)
	}{
		{name: "traversal", files: minimalFiles(), mutate: func(m *Manifest) { m.Files = append(m.Files, File{Path: "../escape", Size: 0, SHA256: emptyHash()}) }},
		{name: "symlink", files: []archiveFile{{name: "config.json", body: []byte("{}"), kind: tar.TypeSymlink, link: "../outside"}, {name: "owner.token", body: []byte("x")}, {name: "data/groupbot.db", body: []byte("x")}}},
		{name: "checksum", files: minimalFiles(), mutate: func(m *Manifest) { m.Files[0].SHA256 = emptyHash() }},
		{name: "corrupt-database", files: minimalFiles()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			archive := filepath.Join(base, tc.name+".tar.gz")
			writeTestArchive(t, archive, tc.files, tc.mutate)
			destination := filepath.Join(base, "restore-"+tc.name)
			if _, err := Restore(context.Background(), archive, destination); err == nil {
				t.Fatal("malicious/corrupt archive restored")
			}
			if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("failed restore installed target: %v", err)
			}
		})
	}
	if _, err := os.Lstat(filepath.Join(base, "escape")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("path traversal created a file")
	}
}

type archiveFile struct {
	name string
	body []byte
	kind byte
	link string
}

func minimalFiles() []archiveFile {
	configBody := `{"max_agent_runs":3,"max_group_runs":4,"listen":"127.0.0.1:8080","max_concurrent_runs":4}`
	return []archiveFile{{name: "config.json", body: []byte(configBody)}, {name: "owner.token", body: []byte(strings.Repeat("a", 64) + "\n")}, {name: "data/groupbot.db", body: []byte("not a sqlite database")}}
}
func emptyHash() string { sum := sha256.Sum256(nil); return hex.EncodeToString(sum[:]) }
func writeTestArchive(t *testing.T, name string, files []archiveFile, mutate func(*Manifest)) {
	t.Helper()
	manifest := Manifest{FormatVersion: 1, Application: "groupbot", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Scope: Scope{}}
	for _, file := range files {
		sum := sha256.Sum256(file.body)
		manifest.Files = append(manifest.Files, File{Path: file.name, Size: int64(len(file.body)), SHA256: hex.EncodeToString(sum[:])})
	}
	if mutate != nil {
		mutate(&manifest)
	}
	body, _ := json.Marshal(manifest)
	out, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	zip := gzip.NewWriter(out)
	archive := tar.NewWriter(zip)
	if err = archive.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err = archive.Write(body); err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		kind := file.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		header := &tar.Header{Name: file.name, Mode: 0o600, Size: int64(len(file.body)), Typeflag: kind, Linkname: file.link}
		if kind != tar.TypeReg {
			header.Size = 0
		}
		if err = archive.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if kind == tar.TypeReg {
			if _, err = archive.Write(file.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err = archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err = zip.Close(); err != nil {
		t.Fatal(err)
	}
	if err = out.Close(); err != nil {
		t.Fatal(err)
	}
}
func readManifest(t *testing.T, name string) Manifest {
	t.Helper()
	file, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	zip, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer zip.Close()
	archive := tar.NewReader(zip)
	header, err := archive.Next()
	if err != nil || header.Name != "manifest.json" {
		t.Fatal("missing manifest")
	}
	body, err := io.ReadAll(archive)
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err = json.Unmarshal(body, &manifest); err != nil {
		t.Fatal(err)
	}
	return manifest
}

func TestNativeReferenceBackupRestoreAndUnknownExecutionRefusal(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	root := filepath.Join(base, "native")
	if err := config.Init(root); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "config.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err = json.Unmarshal(body, &settings); err != nil {
		t.Fatal(err)
	}
	settings["native_development"] = true
	body, err = json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := storage.OpenNativeDevelopment(filepath.Join(root, "data", "groupbot.db"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.SaveNativeProfile(ctx, "owner", "", 0, storage.NativeProfile{Name: "External profile reference", BinaryPath: "/external/pi", CWD: "/external/work", AgentDir: "/external/profile", TrustMode: "personal_trusted_local", MaxRunSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateNativeAgent(ctx, "owner", "Native", "", p.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateConversation(ctx, "owner", a.ID, "Backup")
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := s.NativeSessions(ctx, "owner", c.ID)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("sessions: %+v %v", sessions, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	// This opaque fixture tests byte preservation only, NOT native Pi recovery.
	ref := filepath.Join("runtimes", "pi-native", sessions[0].Reference)
	if err = os.MkdirAll(filepath.Join(root, filepath.Dir(ref)), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, ref), []byte("opaque-native-file-backup-fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(base, "native.tar.gz")
	if _, err = Create(ctx, root, archive); err != nil {
		t.Fatal(err)
	}
	restored := filepath.Join(base, "restored")
	if _, err = Restore(ctx, archive, restored); err != nil {
		t.Fatal(err)
	}
	actual, err := os.ReadFile(filepath.Join(restored, ref))
	if err != nil || string(actual) != "opaque-native-file-backup-fixture\n" {
		t.Fatalf("reference bytes: %q %v", actual, err)
	}
	s, err = storage.OpenNativeDevelopment(filepath.Join(restored, "data", "groupbot.db"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.NativeProfile(ctx, "owner", p.ID, 1)
	if err != nil || !reflect.DeepEqual(got, p) {
		t.Fatalf("profile reference changed: %+v %v", got, err)
	}
	ns, err := s.NativeSessions(ctx, "owner", c.ID)
	if err != nil || len(ns) != 1 || ns[0] != sessions[0] {
		t.Fatalf("session reference changed: %+v %v", ns, err)
	}
	_, run, _, err := s.Send(ctx, "owner", c.ID, "one", "unknown run")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimAvailable(ctx, storage.ClaimLimits{Native: true}); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = Create(ctx, restored, filepath.Join(base, "unsafe.tar.gz")); err == nil || !strings.Contains(err.Error(), "reconciliation") {
		t.Fatalf("unknown process backup accepted: %v", err)
	}
	s, err = storage.OpenNativeDevelopment(filepath.Join(restored, "data", "groupbot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Cancel(ctx, "owner", run.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.PrepareBackup(ctx); err == nil {
		t.Fatal("user cancellation claimed resource quiescence")
	}
}
