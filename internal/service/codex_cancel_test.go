package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func TestServiceCancelPersistsActiveCodexRunAsCancelled(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(filepath.Join(t.TempDir(), "codex-cancel-service.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	agent, err := store.CreateAgent(ctx, "owner", "Codex cancellable", "", "codex", "codex-cancel")
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateGroup(ctx, "owner", "Codex cancellation group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(t.TempDir(), "turn-started")
	server := `#!/usr/bin/env node
import {createInterface} from "node:readline";import {writeFileSync} from "node:fs";
const rl=createInterface({input:process.stdin});const send=x=>process.stdout.write(JSON.stringify(x)+"\n");
rl.on("line",line=>{const m=JSON.parse(line);if(m.method==="initialize")send({id:m.id,result:{userAgent:"fixture"}});if(m.method==="thread/start")send({id:m.id,result:{thread:{id:"cancel-thread"},activePermissionProfile:{id:":read-only"},sandbox:{type:"readOnly",networkAccess:false},runtimeWorkspaceRoots:[m.params.cwd]}});if(m.method==="turn/start"){send({id:m.id,result:{turn:{id:"cancel-turn",status:"inProgress"}}});writeFileSync("` + ready + `","started");}});
`
	binary := filepath.Join(t.TempDir(), "codex.mjs")
	if err = os.WriteFile(binary, []byte(server), 0o700); err != nil {
		t.Fatal(err)
	}
	router := &runtime.Router{Models: []runtime.Model{{Runtime: "codex", ID: "codex-cancel", Name: "Codex fake", Provider: "codex-cli", Model: "fixture", TimeoutMS: 10000}}, Codex: &runtime.Codex{BinaryPath: binary, DataDir: filepath.Join(t.TempDir(), "codex")}}
	svc, err := Start(store, router, 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	_, runs, _, err := store.SendMessage(ctx, "owner", group.MainConversationID, "codex-cancel-run", "Start work then cancel", []string{agent.ID})
	if err != nil || len(runs) != 1 {
		t.Fatalf("queue Codex Run: %+v %v", runs, err)
	}
	svc.Changed()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err = os.Stat(ready); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err = os.Stat(ready); err != nil {
		t.Fatal("Codex App Server did not start turn")
	}
	cancelled, err := svc.Cancel(ctx, "owner", runs[0].ID)
	if err != nil || cancelled.Status != "cancelled" {
		t.Fatalf("Service cancellation: %+v %v", cancelled, err)
	}
	run, err := store.Run(ctx, "owner", runs[0].ID)
	if err != nil || run.Status != "cancelled" {
		t.Fatalf("cancelled Codex Run was overwritten after uncertain termination: %+v %v", run, err)
	}
	messages, err := store.Messages(ctx, "owner", group.MainConversationID, 0, 20)
	if err != nil || len(messages) != 1 {
		t.Fatalf("cancelled uncertain Codex output was published: %+v %v", messages, err)
	}
}
