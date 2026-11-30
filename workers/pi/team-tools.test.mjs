import assert from "node:assert/strict";
import { test } from "node:test";
import { teamToolNames, teamTools } from "./dist/team-tools.js";

test("agents can create bounded tasks only under an active Goal", async () => {
  assert.ok(teamToolNames.includes("create_task"));
  const calls = [];
  const selected = teamTools(["create_task"], async (name, id, args) => {
    calls.push({ name, id, args });
    return { id: "task-created", status: "pending" };
  });
  const args = {
    goal_id: "goal-active",
    title: "Add focused regression",
    work_type: "test",
    target: "scheduler",
    target_version: "current",
    lane: "execute",
  };
  const result = await selected[0].execute("task-tool-call", args);
  assert.deepEqual(JSON.parse(result.content[0].text), {
    id: "task-created",
    status: "pending",
  });
  assert.deepEqual(calls, [
    { name: "create_task", id: "task-tool-call", args },
  ]);
  assert.equal(result.details.source, "go");
});

test("goal artifact and approval tools are explicit Go-backed capabilities", async () => {
  assert.ok(teamToolNames.includes("register_artifact"));
  assert.ok(teamToolNames.includes("request_approval"));
  const calls = [];
  const selected = teamTools(
    ["register_artifact", "request_approval"],
    async (name, id, args) => {
      calls.push({ name, id, args });
      return { accepted: true, decision: "pending" };
    },
  );
  assert.deepEqual(
    selected.map((tool) => tool.name),
    ["register_artifact", "request_approval"],
  );
  const evidenceArgs = {
    task_id: "task-1",
    kind: "test-report",
    title: "Test results",
    summary: "Local test evidence",
  };
  const artifact = await selected[0].execute("tool-artifact", evidenceArgs);
  assert.deepEqual(JSON.parse(artifact.content[0].text), {
    accepted: true,
    decision: "pending",
  });
  const approvalArgs = {
    action: "publish",
    rationale: "Owner authorization required",
    arguments: { channel: "stable" },
  };
  const request = await selected[1].execute("tool-approval", approvalArgs);
  assert.deepEqual(JSON.parse(request.content[0].text), {
    accepted: true,
    decision: "pending",
  });
  assert.deepEqual(calls, [
    { name: "register_artifact", id: "tool-artifact", args: evidenceArgs },
    { name: "request_approval", id: "tool-approval", args: approvalArgs },
  ]);
  assert.equal(artifact.details.source, "go");
});
