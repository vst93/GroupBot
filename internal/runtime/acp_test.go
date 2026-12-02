package runtime

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"groupbot/internal/execution/acp"
)

func TestACPRuntimeRoutesCurrentTurnAndKeepsNativeSession(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is required for the bounded ACP fixture")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "acp-fixture.mjs")
	program := `import {createInterface} from "node:readline";
const rl=createInterface({input:process.stdin});
const send=x=>process.stdout.write(JSON.stringify(x)+"\n");
rl.on("line",line=>{const m=JSON.parse(line);
 if(m.method==="initialize")send({jsonrpc:"2.0",id:m.id,result:{protocolVersion:"1",agentCapabilities:{promptCapabilities:{text:true}}}});
 if(m.method==="session/new")send({jsonrpc:"2.0",id:m.id,result:{sessionId:"fixture-session"}});
 if(m.method==="session/prompt"){const text=m.params.prompt[0].text;send({jsonrpc:"2.0",method:"session/update",params:{update:{sessionUpdate:"agent_message_chunk",content:{type:"text",text:"reply:"+text}}}});send({jsonrpc:"2.0",id:m.id,result:{stopReason:"end_turn"}});}
});`
	if err = os.WriteFile(script, []byte(program), 0o700); err != nil {
		t.Fatal(err)
	}
	router := &Router{
		Models: []Model{{Runtime: "acp", ID: "acp-fixture", Name: "ACP fixture", Provider: "fixture", Model: "local"}},
		ACP:    &ACP{Client: &acp.Client{Command: node, Args: []string{script}}, CWD: dir},
	}
	defer router.Close()
	request := Request{Runtime: "acp", ModelID: "acp-fixture", SessionID: "stable-session", Context: Context{Messages: []Message{{Role: "user", Content: "one"}, {Role: "user", Content: "current"}}}}
	var output strings.Builder
	first, err := router.Run(context.Background(), request, func(chunk string) error { output.WriteString(chunk); return nil })
	if err != nil || first.Text != "reply:current" || output.String() != first.Text {
		t.Fatalf("first ACP run: %+v %v output=%q", first, err, output.String())
	}
	request.Context.Messages = []Message{{Role: "user", Content: "next"}}
	second, err := router.Run(context.Background(), request, nil)
	if err != nil || second.Text != "reply:next" {
		t.Fatalf("second ACP run: %+v %v", second, err)
	}
	if first.Usage.Source != "acp" || first.Usage.Provider != "fixture" {
		t.Fatalf("ACP usage: %+v", first.Usage)
	}
	if _, err = json.Marshal(first); err != nil {
		t.Fatal(err)
	}
}
