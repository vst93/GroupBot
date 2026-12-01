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

func TestCodexGroupRunCreatesTaskUnderActiveGoalViaGoTool(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(filepath.Join(t.TempDir(), "codex-task.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	agent, err := store.CreateAgent(ctx, "owner", "Codex decomposer", "", "codex", "codex-decomposer")
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateGroup(ctx, "owner", "Codex task group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := store.CreateGoal(ctx, "owner", group.ID, storage.GoalSpec{Title: "Active goal", Objective: "decompose safely", AcceptanceCriteria: []string{"one bounded task"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = store.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	server := `#!/usr/bin/env node
import {createInterface} from "node:readline";
const rl=createInterface({input:process.stdin});const send=x=>process.stdout.write(JSON.stringify(x)+"\n");
let thread="codex-task-thread",toolRequest="task-request";
rl.on("line",line=>{const m=JSON.parse(line);
 if(m.method==="initialize")send({id:m.id,result:{userAgent:"fixture"}});
 if(m.method==="thread/start"){
  if(!(m.params.dynamicTools??[]).some(t=>t.name==="create_task"))throw new Error("missing create_task schema");
  send({id:m.id,result:{thread:{id:thread},activePermissionProfile:{id:":read-only"},sandbox:{type:"readOnly",networkAccess:false},runtimeWorkspaceRoots:[m.params.cwd]}});
 }
 if(m.method==="turn/start"){
  send({id:m.id,result:{turn:{id:"codex-task-turn",status:"inProgress"}}});
  send({id:toolRequest,method:"item/tool/call",params:{threadId:thread,turnId:"codex-task-turn",callId:"create-task-call",tool:"create_task",arguments:{goal_id:"` + goal.ID + `",title:"Review the scheduler edge",work_type:"test",target:"scheduler",target_version:"current",lane:"execute"}}});
 }
 if(m.id===toolRequest){send({method:"item/agentMessage/delta",params:{threadId:thread,turnId:"codex-task-turn",itemId:"answer",delta:"Created a bounded task"}});send({method:"turn/completed",params:{threadId:thread,turn:{id:"codex-task-turn",status:"completed",items:[]}}});}
});
`
	binary := filepath.Join(t.TempDir(), "codex.mjs")
	if err = os.WriteFile(binary, []byte(server), 0o700); err != nil {
		t.Fatal(err)
	}
	router := &runtime.Router{Models: []runtime.Model{{Runtime: "codex", ID: "codex-decomposer", Name: "Codex fixture", Provider: "codex-cli", Model: "fixture", TimeoutMS: 5000}}, Codex: &runtime.Codex{BinaryPath: binary, DataDir: filepath.Join(t.TempDir(), "codex")}}
	service, err := Start(store, router, 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	_, runs, _, err := store.SendMessage(ctx, "owner", group.MainConversationID, "codex-task-request", "Break down the active goal into one task", []string{agent.ID})
	if err != nil || len(runs) != 1 {
		t.Fatalf("queue Codex Run: %+v %v", runs, err)
	}
	service.Changed()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		run, readErr := store.Run(ctx, "owner", runs[0].ID)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if run.Status == "completed" {
			break
		}
		if run.Status == "failed" || run.Status == "interrupted" {
			var code string
			if run.ErrorCode != nil {
				code = *run.ErrorCode
			}
			t.Fatalf("Codex task Run ended %s: %s", run.Status, code)
		}
		time.Sleep(10 * time.Millisecond)
	}
	run, err := store.Run(ctx, "owner", runs[0].ID)
	if err != nil || run.Status != "completed" {
		t.Fatalf("Codex Run not completed: %+v %v", run, err)
	}
	tasks, err := store.Tasks(ctx, "owner", group.ID, 0, 20)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("Codex create_task side effect missing: %+v %v", tasks, err)
	}
	task := tasks[0]
	if task.GoalID != goal.ID || task.GroupID != group.ID || task.CreatedByRunID != runs[0].ID || task.Title != "Review the scheduler edge" || task.Status != "pending" {
		t.Fatalf("Codex-created Task identity/scope invalid: %+v", task)
	}
}
