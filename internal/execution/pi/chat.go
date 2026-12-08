//go:build linux || darwin

package pi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (p ChatPort) Run(ctx context.Context, spec ChatSpec, message string, emit func(ChatEvent) error) (result ChatResult) {
	result.Code = "native_unknown"
	if spec.MaxSeconds < 5 || spec.MaxSeconds > 3600 || !filepath.IsAbs(spec.Binary) || !filepath.IsAbs(p.Extension) || spec.Create != (spec.NativeID == "") {
		result.Code = "native_configuration_invalid"
		result.Stopped = true
		return
	}
	if len(message) == 0 || len(message) > 64*1024 || strings.HasPrefix(strings.TrimSpace(message), "/") {
		result.Code = "native_input_invalid"
		result.Stopped = true
		return
	}
	// Saved references are not capabilities. In particular, an absent agent-dir
	// must not silently create a new empty Profile and inherit another model.
	cwd, code := cliPaths(spec)
	if code != "" {
		result.Code, result.Stopped = code, true
		return
	}
	if !existingPath(p.Extension, false, false) {
		result.Code, result.Stopped = "native_configuration_unavailable", true
		return
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(spec.SessionFile))
	if err != nil {
		result.Code, result.Diagnostic, result.Stopped = "native_open_failed", "open_session_parent", true
		return
	}
	spec.CWD = cwd
	spec.SessionFile = filepath.Join(parent, filepath.Base(spec.SessionFile))
	env := spec.Env
	if env == nil {
		env = p.Env
	}
	if env == nil {
		env = os.Environ()
	}
	supervisor := newSupervisor(env)
	rpcSpec := Spec{Binary: spec.Binary, CWD: spec.CWD, AgentDir: spec.AgentDir, SessionFile: spec.SessionFile, Extension: p.Extension, Create: spec.Create, ExpectedID: spec.NativeID, Mode: spec.Mode, Skills: spec.Skills, Env: env}
	supervisor.configure(&rpcSpec, spec.MaxSeconds)
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(spec.MaxSeconds)*time.Second)
	defer cancel()
	startCtx, startCancel := context.WithTimeout(runCtx, 20*time.Second)
	c, err := Open(startCtx, rpcSpec)
	startCancel()
	defer func() {
		result.Stopped = supervisor.stop()
		if c != nil {
			c.Close()
		}
		supervisor.close()
		if result.Stopped && result.NativeID != "" {
			result.Persisted = validPersisted(spec.SessionFile, spec.CWD, result.NativeID)
		}
		if !result.Stopped {
			result.Code = "native_resource_unknown"
		}
	}()
	if err != nil {
		result.Code, result.Diagnostic = chatOpenFailure(err)
		return
	}
	if err = supervisor.pin(runCtx); err != nil {
		result.Code = "native_supervision_unavailable"
		result.Diagnostic = "supervision_pin"
		return
	}
	// Cancel unsupported UI interactions while consuming startup records; never
	// auto-approve an extension question or leak its potentially sensitive text.
	observeCtx, observeCancel := context.WithCancel(context.Background())
	defer observeCancel()
	uiDone := make(chan struct{})
	go func() {
		defer close(uiDone)
		cursor := 0
		for {
			r, err := c.Next(observeCtx, &cursor)
			if err != nil {
				return
			}
			if r.String("type") == "extension_ui_request" {
				switch r.String("method") {
				case "confirm", "select", "input", "editor":
					replyCtx, stop := context.WithTimeout(observeCtx, time.Second)
					_ = c.Send(replyCtx, map[string]any{"type": "extension_ui_response", "id": r.String("id"), "cancelled": true})
					stop()
				}
			}
		}
	}()
	defer func() { observeCancel(); <-uiDone }()
	state, err := c.Call(runCtx, "get_state", nil)
	if err != nil {
		return
	}
	var current struct {
		SessionID    string `json:"sessionId"`
		IsStreaming  bool   `json:"isStreaming"`
		IsCompacting bool   `json:"isCompacting"`
		Pending      int    `json:"pendingMessageCount"`
	}
	if json.Unmarshal(state["data"], &current) != nil || current.SessionID == "" || current.IsStreaming || current.IsCompacting || current.Pending != 0 {
		result.Code = "native_not_idle"
		return
	}
	result.NativeID = current.SessionID
	if err = verifyExtension(runCtx, c, p.Extension, current.SessionID, spec.SessionFile); err != nil {
		result.Code = "native_extension_unavailable"
		result.Diagnostic = "extension_verify"
		return
	}
	if spec.ModelID != "" {
		provider, modelID, ok := strings.Cut(spec.ModelID, "/")
		if !ok || provider == "" || modelID == "" || strings.ContainsAny(spec.ModelID, "\r\n") {
			result.Code = "native_model_unavailable"
			return
		}
		if _, err = c.Call(runCtx, "set_model", map[string]any{"provider": provider, "modelId": modelID}); err != nil {
			result.Code = "native_model_unavailable"
			result.Diagnostic = "model_select"
			return
		}
	}
	// The durable outbox transition MUST happen before the only write attempt.
	if err = emit(ChatEvent{Kind: "submitted", Text: result.NativeID}); err != nil {
		result.Code = "native_persistence_failed"
		result.Diagnostic = "delivery_submit"
		return
	}
	result.Submitted = true
	cursor := c.Mark()
	prompt := map[string]any{"id": "groupbot-current-turn", "type": "prompt", "message": message}
	if len(spec.Images) > 0 {
		// Pi accepts ImageContent blocks alongside the text; without them an
		// attachment could only ever be described, never seen.
		images := make([]map[string]any, 0, len(spec.Images))
		for _, image := range spec.Images {
			if len(image.Data) == 0 || image.MediaType == "" {
				continue
			}
			images = append(images, map[string]any{"type": "image", "data": base64.StdEncoding.EncodeToString(image.Data), "mimeType": image.MediaType})
		}
		if len(images) > 0 {
			prompt["images"] = images
		}
	}
	if err = c.Send(runCtx, prompt); err != nil {
		return
	}
	lastStop := ""
	toolBlocked := ""
	var finalText string
	for {
		r, err := c.Next(runCtx, &cursor)
		if err != nil {
			if runCtx.Err() != nil {
				// Clear native queues first. Agent abort and direct RPC bash are distinct.
				stopCtx, stop := context.WithTimeout(context.Background(), 2*time.Second)
				_ = c.Cancel(stopCtx)
				_, _ = c.Call(stopCtx, "abort_bash", nil)
				for _, record := range c.Records()[cursor:] {
					if record.String("type") == "agent_settled" {
						result.Settled = true
					}
				}
				stop()
				if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
					result.Code = "native_deadline"
				} else {
					result.Code = "native_cancelled"
				}
			}
			return
		}
		switch r.String("type") {
		case "response":
			if r.String("id") != "groupbot-current-turn" {
				continue
			}
			if !r.Bool("success") {
				result.Code = "native_prompt_rejected"
				return
			}
			var disposition struct {
				Disposition string `json:"disposition"`
			}
			if json.Unmarshal(r["data"], &disposition) != nil {
				return
			}
			result.Accepted = true
			if err = emit(ChatEvent{Kind: "accepted"}); err != nil {
				result.Code = "native_persistence_failed"
				return
			}
			if disposition.Disposition == "handled" {
				result.Code = "native_input_handled"
				return
			}
			if disposition.Disposition != "started" {
				result.Code = "native_unexpected_queue"
				return
			}
		case "message_update":
			var update struct{ Type, Delta string }
			if json.Unmarshal(r["assistantMessageEvent"], &update) == nil && update.Type == "text_delta" && update.Delta != "" {
				if err = emit(ChatEvent{Kind: "delta", Text: update.Delta}); err != nil {
					result.Code = "native_persistence_failed"
					return
				}
			}
		case "message_end":
			var msg struct {
				Role       string
				StopReason string
				Content    []struct{ Type, Text string }
			}
			if json.Unmarshal(r["message"], &msg) == nil && msg.Role == "assistant" {
				lastStop = msg.StopReason
				var text strings.Builder
				for _, block := range msg.Content {
					if block.Type == "text" {
						text.WriteString(block.Text)
					}
				}
				finalText = text.String()
			}
		case "tool_execution_start", "tool_execution_end":
			// Organization validation failures are returned to Pi for correction
			// within this Run. They are not an OS/tool approval denial.
			// Remember which tool failed so the settlement can name it. GroupBot's
			// own collaboration tool reports validation errors that the model is
			// expected to correct inside the same Run, so it is not a denial.
			if r.String("type") == "tool_execution_end" && r.Bool("isError") && r.String("toolName") != "groupbot_collaborate" {
				toolBlocked = r.String("toolName")
			}
			// No tool arguments, results, hidden reasoning or raw notifications in UI.
			if err = emit(ChatEvent{Kind: "tool", Name: r.String("toolName")}); err != nil {
				result.Code = "native_persistence_failed"
				return
			}
		case "compaction_start", "auto_retry_start":
			if err = emit(ChatEvent{Kind: r.String("type")}); err != nil {
				result.Code = "native_persistence_failed"
				return
			}
		case "agent_settled":
			result.Settled = true
			if r.Bool("aborted") {
				result.Code = "native_cancelled"
			} else if lastStop == "error" || lastStop == "aborted" || lastStop == "" {
				result.Code = "native_model_failed"
			} else if toolBlocked != "" && strings.TrimSpace(finalText) == "" {
				// A refused tool only fails the Run when the model produced no answer.
				// Otherwise the user gets the reply plus a durable refusal note; ending
				// the Run on every blocked call turned "remember this" into a bare error.
				// The stage carries the tool name only; it is not model output and
				// never includes arguments or results.
				result.Code = "native_tool_approval_required"
				result.Diagnostic = "tool:" + boundedToolName(toolBlocked)
			} else {
				result.Text = finalText
				result.Code = ""
				if toolBlocked != "" {
					// Kept out of the error code: this Run still succeeded.
					result.RefusedTool = boundedToolName(toolBlocked)
				}
			}
			// Fast settlement may precede ACK. Consume until both before committing.
		}
		if result.Settled && result.Accepted {
			return
		}
	}
}

// boundedToolName keeps a diagnostic label inside the durable Run record without
// trusting arbitrary model-supplied text.
func boundedToolName(name string) string {
	if len(name) > 64 {
		name = name[:64]
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "unknown"
		}
	}
	if name == "" {
		return "unknown"
	}
	return name
}

func verifyExtension(ctx context.Context, c *Client, path, sessionID, sessionFile string) error {
	response, err := c.Call(ctx, "get_commands", nil)
	if err != nil {
		return err
	}
	var list struct {
		Commands []struct {
			Name       string
			SourceInfo struct{ Path string }
		}
	}
	if json.Unmarshal(response["data"], &list) != nil {
		return errors.New("invalid command list")
	}
	found := false
	for _, command := range list.Commands {
		if command.Name == "groupbot-native-status" && filepath.Clean(command.SourceInfo.Path) == filepath.Clean(path) {
			found = true
		}
	}
	if !found {
		return errors.New("product extension not loaded")
	}
	mark := c.Mark()
	ack, err := c.Call(ctx, "prompt", map[string]any{"message": "/groupbot-native-status"})
	if err != nil {
		return err
	}
	var data struct{ Disposition string }
	if json.Unmarshal(ack["data"], &data) != nil || data.Disposition != "handled" {
		return errors.New("status command not handled")
	}
	_, err = c.Wait(ctx, mark, func(r Record) bool {
		if r.String("method") != "notify" {
			return false
		}
		var note struct {
			Groupbot    string `json:"groupbot"`
			Mode        string `json:"mode"`
			Tools       string `json:"tools"`
			SessionID   string `json:"sessionId"`
			SessionFile string `json:"sessionFile"`
		}
		return json.Unmarshal([]byte(r.String("message")), &note) == nil && note.Groupbot == "native-status-v1" && note.Mode == "rpc" && note.Tools == "owner-bearer-not-exposed-v1" && note.SessionID == sessionID && sameSessionFile(sessionFile, note.SessionFile)
	})
	return err
}

func validPersisted(path, cwd, id string) bool {
	// Only validate the header here; Open performs strict complete-file validation
	// before reuse. Never rewrite or repair a native JSONL file.
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	var header struct {
		Type, ID, CWD string
		Version       int
	}
	decoder := json.NewDecoder(f)
	return decoder.Decode(&header) == nil && header.Type == "session" && header.Version == 3 && header.ID == id && filepath.Clean(header.CWD) == filepath.Clean(cwd)
}

func existingPath(path string, directory, executable bool) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	if directory {
		return info.IsDir()
	}
	return info.Mode().IsRegular() && (!executable || info.Mode().Perm()&0111 != 0)
}
