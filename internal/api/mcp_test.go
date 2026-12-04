package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"groupbot/internal/storage"
)

func TestNativeMCPUsesRunCapabilityAndExistingToolSemantics(t *testing.T) {
	f := setupNativeReferences(t)
	ctx := context.Background()
	profile, err := f.store.SaveNativeProfile(ctx, owner, "", 0, storage.NativeProfile{Name: "MCP profile", BinaryPath: "/usr/bin/pi", CWD: "/work", TrustMode: "personal_trusted_local", MaxRunSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := f.store.CreateNativeAgent(ctx, owner, "MCP member", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	group, err := f.store.CreateNativeGroup(ctx, owner, "MCP group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.store.CreateCheckpoint(ctx, owner, group.ID, storage.CheckpointSpec{Objective: "MCP current checkpoint"}); err != nil {
		t.Fatal(err)
	}
	if _, err = f.store.UpsertGroupCharter(ctx, owner, group.ID, 0, storage.GroupCharterSpec{DecisionRules: []string{"Owner review"}}, "owner"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = f.store.SendMessage(ctx, owner, group.MainConversationID, "mcp-run", "Read the checkpoint", []string{agent.ID}); err != nil {
		t.Fatal(err)
	}
	run, err := f.store.ClaimAvailable(ctx, storage.ClaimLimits{Native: true})
	if err != nil {
		t.Fatal(err)
	}
	capability, revoke, err := f.service.IssueNativeCapability(run)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()

	call := func(token string, body any) (int, mcpResponse) {
		t.Helper()
		data, marshalErr := json.Marshal(body)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		req, requestErr := http.NewRequest(http.MethodPost, f.server.URL+"/api/v1/native/mcp", bytes.NewReader(data))
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, requestErr := f.server.Client().Do(req)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		defer resp.Body.Close()
		var result mcpResponse
		if decodeErr := json.NewDecoder(resp.Body).Decode(&result); decodeErr != nil && resp.StatusCode == http.StatusOK {
			t.Fatal(decodeErr)
		}
		return resp.StatusCode, result
	}
	if status, _ := call(testToken, map[string]any{"jsonrpc": "2.0", "id": "owner", "method": "initialize", "params": map[string]any{}}); status != http.StatusUnauthorized {
		t.Fatalf("owner token accepted by MCP: %d", status)
	}
	status, initialized := call(capability, map[string]any{"jsonrpc": "2.0", "id": "init", "method": "initialize", "params": map[string]any{"protocolVersion": "2024-11-05"}})
	if status != http.StatusOK || initialized.Error != nil {
		t.Fatalf("initialize: %d %+v", status, initialized)
	}
	status, listed := call(capability, map[string]any{"jsonrpc": "2.0", "id": "list", "method": "tools/list", "params": map[string]any{}})
	if status != http.StatusOK || listed.Error != nil {
		t.Fatalf("tools/list: %d %+v", status, listed)
	}
	listedResult, ok := listed.Result.(map[string]any)
	if !ok {
		t.Fatalf("tools/list result: %#v", listed.Result)
	}
	tools, ok := listedResult["tools"].([]any)
	if !ok || len(tools) < 7 {
		t.Fatalf("group MCP tools: %#v", listed.Result)
	}
	status, charterCall := call(capability, map[string]any{"jsonrpc": "2.0", "id": "read-charter", "method": "tools/call", "params": map[string]any{"name": "groupbot_get_charter", "arguments": map[string]any{}}})
	if status != http.StatusOK || charterCall.Error != nil {
		t.Fatalf("charter call: %d %+v", status, charterCall)
	}
	status, proposalCall := call(capability, map[string]any{"jsonrpc": "2.0", "id": "propose-org", "method": "tools/call", "params": map[string]any{"name": "groupbot_propose_organization_change", "arguments": map[string]any{"title": "Bounded review", "body": "Keep Owner approval required."}}})
	if status != http.StatusOK || proposalCall.Error != nil {
		t.Fatalf("organization proposal call: %d %+v", status, proposalCall)
	}
	status, discoverCall := call(capability, map[string]any{"jsonrpc": "2.0", "id": "discover", "method": "tools/call", "params": map[string]any{"name": "groupbot_discover_capabilities", "arguments": map[string]any{"tag": "missing"}}})
	if status != http.StatusOK || discoverCall.Error != nil {
		t.Fatalf("capability discovery call: %d %+v", status, discoverCall)
	}
	status, first := call(capability, map[string]any{"jsonrpc": "2.0", "id": "read-checkpoint", "method": "tools/call", "params": map[string]any{"name": "groupbot_get_checkpoint", "arguments": map[string]any{}}})
	if status != http.StatusOK || first.Error != nil {
		t.Fatalf("checkpoint call: %d %+v", status, first)
	}
	firstResult, ok := first.Result.(map[string]any)
	if !ok || firstResult["isError"] == true {
		t.Fatalf("checkpoint tool error: %#v", first.Result)
	}
	status, reflectionCall := call(capability, map[string]any{"jsonrpc": "2.0", "id": "reflection-request", "method": "tools/call", "params": map[string]any{"name": "groupbot_request_reflection", "arguments": map[string]any{}}})
	if status != http.StatusOK || reflectionCall.Error != nil {
		t.Fatalf("reflection request call: %d %+v", status, reflectionCall)
	}
	reflectionResult, ok := reflectionCall.Result.(map[string]any)
	if !ok || reflectionResult["isError"] == true {
		t.Fatalf("reflection request tool error: %#v", reflectionCall.Result)
	}
	status, invalidReflection := call(capability, map[string]any{"jsonrpc": "2.0", "id": "reflection-invalid", "method": "tools/call", "params": map[string]any{"name": "groupbot_request_reflection", "arguments": map[string]any{"unexpected": true}}})
	if status != http.StatusOK || invalidReflection.Error != nil {
		t.Fatalf("invalid reflection request transport: %d %+v", status, invalidReflection)
	}
	invalidResult, ok := invalidReflection.Result.(map[string]any)
	if !ok || invalidResult["isError"] != true {
		t.Fatalf("invalid reflection request was accepted: %#v", invalidReflection.Result)
	}
	reflections, err := f.store.ReflectionRequests(ctx, owner, group.ID, 20)
	if err != nil || len(reflections) != 1 || reflections[0].Status != "queued" {
		t.Fatalf("reflection queue: %+v %v", reflections, err)
	}
	status, second := call(capability, map[string]any{"jsonrpc": "2.0", "id": "read-checkpoint", "method": "tools/call", "params": map[string]any{"name": "groupbot_get_checkpoint", "arguments": map[string]any{}}})
	if status != http.StatusOK || second.Error != nil || jsonValueText(first.Result) != jsonValueText(second.Result) {
		t.Fatalf("idempotent checkpoint call: %d %+v %+v", status, first.Result, second.Result)
	}
	audits, _, err := f.store.NativeCollaborationAudits(ctx, owner, group.ID, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	checkpointAudits := 0
	for _, audit := range audits {
		if audit.RunID == run.ID && audit.Operation == "get_checkpoint" {
			checkpointAudits++
		}
	}
	if checkpointAudits != 1 {
		t.Fatalf("MCP audit rows=%d", checkpointAudits)
	}

	t.Run("official_sdk", func(t *testing.T) {
		prefix := os.Getenv("GROUPBOT_MCP_SDK_PREFIX")
		if prefix == "" {
			t.Skip("set GROUPBOT_MCP_SDK_PREFIX to an external npm prefix with the official MCP SDK")
		}
		prefix, err := filepath.Abs(prefix)
		if err != nil {
			t.Fatal(err)
		}
		invoke := func(revoked bool) {
			t.Helper()
			data, err := json.Marshal(map[string]any{
				"endpoint": f.server.URL + "/api/v1/native/mcp", "token": capability,
				"ownerToken": testToken, "groupID": group.ID, "revoked": revoked,
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "node", "testdata/mcp-sdk-client.mjs", prefix)
			cmd.Stdin = bytes.NewReader(data)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("official MCP SDK (revoked=%t): %v\n%s", revoked, err, output)
			}
		}
		invoke(false)
		revoke()
		invoke(true)

		rows, _, err := f.store.NativeCollaborationAudits(t.Context(), owner, group.ID, audits[len(audits)-1].Cursor, 20)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].RunID != run.ID || rows[0].AgentID != agent.ID || rows[0].Operation != "get_checkpoint" || rows[0].Outcome != "succeeded" {
			t.Fatalf("expected one successful checkpoint audit for the current Run and Agent, got %+v", rows)
		}
	})
}

func jsonValueText(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}
