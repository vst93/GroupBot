//go:build linux

package pirpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"groupbot/internal/api"
	native "groupbot/internal/execution/pi"
	"groupbot/internal/runtime"
	"groupbot/internal/service"
	"groupbot/internal/storage"
)

func TestNativeProductGroupPiCrashPreservesUnknownDelivery(t *testing.T) {
	if os.Getenv("GROUPBOT_NATIVE_CHAT_TEST") != "1" {
		t.Skip("explicit native product test opt-in requires systemd user manager")
	}
	port, spec, provider, agentDir := productFixture(t)
	port.Env = append([]string(nil), spec.Env...)
	put(t, filepath.Join(agentDir, "extensions", "fixture-crash.ts"), `export default function(pi){pi.on("before_agent_start",()=>{process.kill(process.pid,"SIGKILL")})}`)
	root := t.TempDir()
	database := filepath.Join(root, "data", "groupbot.db")
	store, err := storage.OpenNativeDevelopment(database)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := store.SaveNativeProfile(context.Background(), "owner", "", 0, storage.NativeProfile{
		Name: "Group crash fixture", BinaryPath: spec.Binary, CWD: spec.CWD, AgentDir: agentDir,
		TrustMode: "personal_trusted_local", MaxRunSeconds: 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	leader, err := store.CreateNativeAgent(context.Background(), "owner", "Shutdown leader", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateNativeGroup(context.Background(), "owner", "Crash group", []string{leader.ID})
	if err != nil {
		t.Fatal(err)
	}
	sessionsDir := filepath.Join(root, "runtimes", "pi-native")
	worker, err := service.StartNative(store, runtime.Mock{}, 2, 16384, &port, sessionsDir)
	if err != nil {
		t.Fatal(err)
	}
	const token = "fixture-group-shutdown-owner"
	server := httptest.NewServer(api.New(worker, token, api.Options{NativeDevelopment: true}))
	port.APIURL = server.URL
	workerClosed, storeClosed := false, false
	defer func() {
		if !workerClosed {
			worker.Close()
		}
		server.Close()
		if !storeClosed {
			store.Close()
		}
	}()
	_, run, _, err := store.Send(context.Background(), "owner", group.MainConversationID, "crashed-group-turn", "must remain unknown after Pi crash")
	if err != nil {
		t.Fatal(err)
	}
	worker.Changed()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	for {
		signal := worker.EventSignal()
		got, runErr := store.Run(ctx, "owner", run.ID)
		if runErr != nil {
			t.Fatal(runErr)
		}
		if got.Status != "queued" && got.Status != "running" {
			break
		}
		select {
		case <-signal:
		case <-ctx.Done():
			t.Fatal("GroupBot did not observe the killed Pi child")
		}
	}
	// The extension kills Pi before a Provider request can return. The service
	// may not infer ACK, success, or replay from transport/process termination.
	worker.Close()
	workerClosed = true
	got, err := store.Run(context.Background(), "owner", run.ID)
	if err != nil || got.Status != "interrupted" {
		code := ""
		if got.ErrorCode != nil {
			code = *got.ErrorCode
		}
		rows, _ := store.NativeMessageDeliveries(context.Background(), "owner", group.MainConversationID, 0, 200)
		states := []string{}
		for _, row := range rows {
			states = append(states, row.State+"/"+strconv.Itoa(row.Attempt)+"/"+row.RunID)
		}
		t.Fatalf("crashed Run status=%q code=%q deliveries=%v err=%v", got.Status, code, states, err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	storeClosed = true
	store, err = storage.OpenNativeDevelopment(database)
	if err != nil {
		t.Fatal(err)
	}
	storeClosed = false
	if err = store.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	deliveries, err := store.NativeMessageDeliveries(context.Background(), "owner", group.MainConversationID, 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range deliveries {
		if item.MessageID == run.MessageID && item.AgentID == leader.ID && item.RunID == run.ID {
			if item.State != "unknown" || item.Attempt != 1 {
				t.Fatalf("interrupted group delivery was not preserved unknown: %+v", item)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("submitted group delivery disappeared on service crash/reopen")
	}
	if provider.count() != 0 {
		t.Fatalf("crashed Pi reached the synthetic Provider: %d calls", provider.count())
	}
	if _, err = store.ClaimAvailable(context.Background(), storage.ClaimLimits{Native: true}); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown Run was automatically claimable after restart: %v", err)
	}
	if provider.count() != 0 {
		t.Fatalf("crashed group Run reached the synthetic Provider: %d", provider.count())
	}
}

func TestNativeProductGroupAndSubtopicDelivery(t *testing.T) {
	if os.Getenv("GROUPBOT_NATIVE_CHAT_TEST") != "1" {
		t.Skip("explicit native product test opt-in requires systemd user manager")
	}
	spec, provider, _ := fixture(t)
	for _, key := range []string{"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if value := os.Getenv(key); value != "" {
			spec.Env = append(spec.Env, key+"="+value)
		}
	}
	// Untrusted/stale process values must not be inherited as native capabilities.
	spec.Env = append(spec.Env, "GROUPBOT_NATIVE_API_URL=http://attacker.invalid", "GROUPBOT_NATIVE_CAPABILITY=stale")
	root := t.TempDir()
	dbPath := filepath.Join(root, "data", "groupbot.db")
	extension, err := filepath.Abs("../../extensions/pi/groupbot.ts")
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.OpenNativeDevelopment(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	chatPort := &native.ChatPort{Extension: extension, Env: spec.Env}
	worker, err := service.StartNative(store, runtime.Mock{}, 2, 16384, chatPort, filepath.Join(root, "runtimes", "pi-native"))
	if err != nil {
		t.Fatal(err)
	}
	const token = "fixture-group-owner"
	server := httptest.NewServer(api.New(worker, token, api.Options{NativeDevelopment: true}))
	chatPort.APIURL = server.URL
	defer func() { worker.Close(); server.Close(); store.Close() }()
	request := func(method, path string, body any, key string, want int) []byte {
		t.Helper()
		data, _ := json.Marshal(body)
		req, err := http.NewRequest(method, server.URL+"/api/v1"+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, out.String())
		}
		return out.Bytes()
	}
	decode := func(data []byte, out any) {
		t.Helper()
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatal(err)
		}
	}
	var profile storage.NativeProfile
	decode(request("POST", "/profiles", map[string]any{"name": "Group synthetic", "binary_path": spec.Binary, "cwd": spec.CWD, "trust_mode": "personal_trusted_local", "trust_acknowledged": true, "max_run_seconds": 30}, "", 201), &profile)
	createAgent := func(name string) storage.Agent {
		t.Helper()
		var a storage.Agent
		decode(request("POST", "/agents", map[string]any{"name": name, "runtime": "pi-native", "profile_id": profile.ID, "profile_generation": profile.Generation}, "", 201), &a)
		return a
	}
	leader, reviewer := createAgent("Group leader"), createAgent("Group reviewer")
	var group storage.Group
	decode(request("POST", "/groups", map[string]any{"name": "Native group", "native": true, "member_ids": []string{leader.ID, reviewer.ID}}, "", 201), &group)
	if !group.Native {
		t.Fatal("created group response lost native mode")
	}
	_, err = store.CreateMemory(context.Background(), "owner", storage.MemorySpec{ScopeType: "group", GroupID: group.ID, Kind: "decision", Content: "NATIVE_GROUP_BOOTSTRAP_CANARY", Status: "active", Sensitivity: "normal"})
	if err != nil {
		t.Fatal(err)
	}
	foreignGroup, err := store.CreateNativeGroup(context.Background(), "owner", "Unrelated project", []string{leader.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.CreateMemory(context.Background(), "owner", storage.MemorySpec{ScopeType: "group", GroupID: foreignGroup.ID, Kind: "fact", Content: "UNRELATED_PROJECT_SECRET", Status: "active", Sensitivity: "normal"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.CreateMemory(context.Background(), "owner", storage.MemorySpec{ScopeType: "group", GroupID: group.ID, Kind: "fact", Content: "RESTRICTED_GROUP_SECRET", Status: "active", Sensitivity: "restricted"})
	if err != nil {
		t.Fatal(err)
	}
	wait := func(run storage.Run) storage.Run {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		for {
			signal := worker.EventSignal()
			got, err := store.Run(ctx, "owner", run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != "queued" && got.Status != "running" {
				return got
			}
			select {
			case <-signal:
			case <-ctx.Done():
				t.Fatalf("run did not settle: %s", run.ID)
			}
		}
	}
	send := func(conversation, key, content string, mentions []string) storage.Run {
		t.Helper()
		path := "/conversations/" + conversation + "/messages"
		var result struct {
			Runs []storage.Run `json:"runs"`
		}
		decode(request("POST", path, map[string]any{"content": content, "mentions": mentions}, key, 202), &result)
		if len(result.Runs) != 1 {
			t.Fatalf("expected one routed run, got %+v", result.Runs)
		}
		return result.Runs[0]
	}
	first := send(group.MainConversationID, "default-route", "leader only", nil)
	if first.AgentID != leader.ID {
		t.Fatalf("default route targeted %s", first.AgentID)
	}
	if got := wait(first); got.Status != "completed" {
		t.Fatalf("leader run: %+v", got)
	}
	provider.mu.Lock()
	firstRequest, _ := json.Marshal(provider.requests[0])
	provider.mu.Unlock()
	if !bytes.Contains(firstRequest, []byte("NATIVE_GROUP_BOOTSTRAP_CANARY")) || bytes.Contains(firstRequest, []byte("UNRELATED_PROJECT_SECRET")) || bytes.Contains(firstRequest, []byte("RESTRICTED_GROUP_SECRET")) {
		t.Fatalf("real Pi CLI bootstrap did not enforce memory scope/sensitivity: %s", firstRequest)
	}
	mainDeliveries, err := store.NativeMessageDeliveries(context.Background(), "owner", group.MainConversationID, 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	own := false
	for _, delivery := range mainDeliveries {
		if delivery.SourceRunID == first.ID && delivery.AgentID == leader.ID && delivery.Exclusion == "native_self_origin" && delivery.State == "" {
			own = true
		}
	}
	if !own {
		t.Fatal("assistant reply would wake its author")
	}
	second := send(group.MainConversationID, "exact-mention", "review this", []string{reviewer.ID})
	if second.AgentID != reviewer.ID {
		t.Fatal("structured mention did not select exact member")
	}
	if got := wait(second); got.Status != "completed" {
		t.Fatalf("reviewer run: %+v", got)
	}
	provider.mu.Lock()
	secondRequest, _ := json.Marshal(provider.requests[1])
	provider.mu.Unlock()
	if !bytes.Contains(secondRequest, []byte("leader only")) || !bytes.Contains(secondRequest, []byte("review this")) {
		t.Fatalf("later explicitly woken member did not receive prior pending group event: %s", secondRequest)
	}
	sessions, err := store.NativeSessions(context.Background(), "owner", group.MainConversationID)
	if err != nil || len(sessions) != 2 {
		t.Fatalf("member sessions: %+v %v", sessions, err)
	}
	var thread storage.Conversation
	decode(request("POST", "/groups/"+group.ID+"/conversations", map[string]any{"title": "Separate topic"}, "", 201), &thread)
	topic := send(thread.ID, "topic-route", "topic-only marker", nil)
	if topic.AgentID != leader.ID {
		t.Fatalf("topic default route=%s", topic.AgentID)
	}
	if got := wait(topic); got.Status != "completed" {
		t.Fatalf("topic run: %+v", got)
	}
	topicSessions, err := store.NativeSessions(context.Background(), "owner", thread.ID)
	if err != nil || len(topicSessions) != 2 {
		t.Fatalf("topic member sessions: %+v %v", topicSessions, err)
	}
	mainSessionByAgent := map[string]string{}
	for _, item := range sessions {
		mainSessionByAgent[item.AgentID] = item.SessionID
	}
	for _, item := range topicSessions {
		if item.SessionID == mainSessionByAgent[item.AgentID] {
			t.Fatal("subtopic reused a main-conversation native session")
		}
	}
	queryRun := send(group.MainConversationID, "read-only-collaboration", "invoke group member query", []string{leader.ID})
	if got := wait(queryRun); got.Status != "completed" {
		t.Fatalf("read-only collaboration tool run: %+v", got)
	}
	provider.mu.Lock()
	toolResultSeen := false
	for _, request := range provider.requests {
		encoded, _ := json.Marshal(request)
		if bytes.Contains(encoded, []byte(leader.ID)) && bytes.Contains(encoded, []byte(reviewer.ID)) {
			toolResultSeen = true
		}
	}
	provider.mu.Unlock()
	if !toolResultSeen {
		t.Fatal("read-only collaboration tool result did not reach the synthetic Provider")
	}
	memoryQueryRun := send(group.MainConversationID, "read-authorized-memory", "invoke native memory search", []string{leader.ID})
	if got := wait(memoryQueryRun); got.Status != "completed" {
		code := ""
		if got.ErrorCode != nil {
			code = *got.ErrorCode
		}
		provider.mu.Lock()
		lastRequest, _ := json.Marshal(provider.requests[len(provider.requests)-1])
		provider.mu.Unlock()
		t.Fatalf("authorized memory search run status=%s error=%s request=%s", got.Status, code, lastRequest)
	}
	provider.mu.Lock()
	memoryToolResultSeen := false
	for _, request := range provider.requests {
		encoded, _ := json.Marshal(request)
		if bytes.Contains(encoded, []byte("NATIVE_GROUP_BOOTSTRAP_CANARY")) && bytes.Contains(encoded, []byte("memory_id")) {
			memoryToolResultSeen = true
		}
		if bytes.Contains(encoded, []byte("UNRELATED_PROJECT_SECRET")) || bytes.Contains(encoded, []byte("RESTRICTED_GROUP_SECRET")) {
			provider.mu.Unlock()
			t.Fatalf("native memory tool leaked unauthorized data: %s", encoded)
		}
	}
	provider.mu.Unlock()
	if !memoryToolResultSeen {
		t.Fatal("audited native memory search result did not reach the synthetic Provider")
	}
	// A second member has a distinct native Session, but the current native
	// execution policy serializes Pi processes globally. Do not overlap writes;
	// retain the targeted event as queued work until the first Run settles.
	beforeConcurrent := provider.count()
	entered := provider.block()
	activeRun := send(group.MainConversationID, "concurrent-leader", "hold leader process", nil)
	provider.await(t, entered)
	queuedRun := send(group.MainConversationID, "concurrent-reviewer", "queue reviewer while leader runs", []string{reviewer.ID})
	if activeRun.AgentID != leader.ID || queuedRun.AgentID != reviewer.ID || activeRun.SessionID == queuedRun.SessionID {
		t.Fatalf("concurrent member routing/session identity: active=%+v queued=%+v", activeRun, queuedRun)
	}
	queuedState, err := store.Run(context.Background(), "owner", queuedRun.ID)
	if err != nil || queuedState.Status != "queued" || provider.count() != beforeConcurrent+1 {
		t.Fatalf("native processes overlapped instead of queueing independent session: run=%+v requests=%d prior=%d err=%v", queuedState, provider.count(), beforeConcurrent, err)
	}
	provider.unblock()
	if got := wait(activeRun); got.Status != "completed" {
		t.Fatalf("held leader run: %+v", got)
	}
	if got := wait(queuedRun); got.Status != "completed" {
		t.Fatalf("queued reviewer run: %+v", got)
	}
	deliveries, err := store.NativeMessageDeliveries(context.Background(), "owner", group.MainConversationID, 0, 200)
	if err != nil || len(deliveries) < 4 {
		t.Fatalf("event ledger: %d %v", len(deliveries), err)
	}
	var page struct {
		Items []storage.NativeMessageDelivery `json:"items"`
		Next  int64                           `json:"next_cursor"`
		More  bool                            `json:"has_more"`
	}
	decode(request("GET", "/conversations/"+group.MainConversationID+"/native-deliveries?after=0&limit=1", nil, "", 200), &page)
	if len(page.Items) != 2 || !page.More || page.Next != page.Items[0].Seq || page.Items[0].Seq != page.Items[1].Seq {
		t.Fatalf("pagination split a message event: %+v", page)
	}
	var secondPage struct {
		Items []storage.NativeMessageDelivery `json:"items"`
		Next  int64                           `json:"next_cursor"`
	}
	decode(request("GET", "/conversations/"+group.MainConversationID+"/native-deliveries?after="+strconv.FormatInt(page.Next, 10)+"&limit=1", nil, "", 200), &secondPage)
	if len(secondPage.Items) != 2 || secondPage.Items[0].Seq <= page.Next || secondPage.Items[0].Seq != secondPage.Items[1].Seq {
		t.Fatalf("pagination cursor skipped or split next event: %+v", secondPage)
	}
	if calls := provider.count(); calls != beforeConcurrent+3 {
		t.Fatalf("unexpected provider call count after serialized member runs: prior=%d final=%d", beforeConcurrent, calls)
	}
}
