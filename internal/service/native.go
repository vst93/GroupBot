package service

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	native "groupbot/internal/execution/pi"
	"groupbot/internal/storage"
)

func (s *Service) NativeChatEnabled() bool { return native.PlatformSupported && s.native != nil }

// NativeExecutionBlocked distinguishes the registered FIFO worker from durable
// ownership left behind by a failed settlement.
func (s *Service) NativeExecutionBlocked(ctx context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, run := range s.active {
		if run.runtime == "pi-native" {
			return s.Store.NativeExecutionBlocked(ctx, run.sessionID)
		}
	}
	return s.Store.NativeExecutionBlocked(ctx, "")
}

func (s *Service) NativeChatUnavailableReason() string {
	if !native.PlatformSupported {
		return "native_platform_unsupported"
	}
	if !s.NativeChatEnabled() {
		return "native_chat_unavailable"
	}
	return ""
}

// CheckNativeProfile checks a trusted Profile with the same execution environment
// as chat, before opening a Session or issuing any Run capability.
func (s *Service) CheckNativeProfile(ctx context.Context, p storage.NativeProfile) (string, error) {
	if !s.NativeChatEnabled() {
		return s.NativeChatUnavailableReason(), nil
	}
	// A version check uses no Session, but still starts the configured CLI.
	// Serialize it with native claims and honor durable quarantine.
	s.mu.Lock()
	if s.checkingNativeCLI || s.ctx.Err() != nil {
		s.mu.Unlock()
		return "native_cli_check_busy", nil
	}
	blocked, err := s.Store.NativeExecutionBlocked(ctx, "")
	if err != nil || blocked {
		s.mu.Unlock()
		return "native_cli_check_busy", err
	}
	s.checkingNativeCLI = true
	s.wg.Add(1)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.checkingNativeCLI = false
		s.mu.Unlock()
		s.wg.Done()
		s.Changed()
	}()
	checkCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	return s.native.CheckCLI(checkCtx, native.ChatSpec{
		Binary: p.BinaryPath, CWD: p.CWD, AgentDir: p.AgentDir, Mode: nativeMode(p), Env: s.nativeEnv(),
	}), nil
}

// nativeMode maps the durable Profile policy onto the execution port.
func nativeMode(p storage.NativeProfile) native.NativeProfileMode {
	return native.NativeProfileMode{
		InheritExtensions:  p.InheritExtensions,
		DenyChildProcesses: p.DenyChildProcesses,
	}
}

func (s *Service) nativeEnv() []string {
	env := s.native.Env
	if env == nil {
		env = os.Environ()
	} else {
		env = append([]string{}, env...)
	}
	clean := env[:0]
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		// These are injected per Run; a value inherited from the server
		// environment would let one Run act as another.
		if key != "GROUPBOT_NATIVE_API_URL" && key != "GROUPBOT_NATIVE_CAPABILITY" && key != "GROUPBOT_NATIVE_GROUP_ID" && key != "GROUPBOT_NATIVE_MCP_SERVERS" {
			clean = append(clean, entry)
		}
	}
	return clean
}

func (s *Service) executeNative(ctx context.Context, r storage.Run) {
	outcome := storage.NativeOutcome{Code: "native_input_unavailable", Stopped: true}
	defer func() {
		persist, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.Store.CompleteNative(persist, r, outcome); err != nil {
			slog.Error("native run settlement persistence failed", "run_id", r.ID)
		}
	}()
	input, err := s.Store.NativeInput(ctx, r)
	if err != nil || s.native == nil {
		return
	}
	if filepath.Base(input.Session.Reference) != input.Session.Reference || input.Session.Reference == "." {
		return
	}
	if err = os.MkdirAll(s.nativeDir, 0700); err != nil {
		outcome.Code = "native_directory_unavailable"
		return
	}
	profile := input.Profile
	env := s.nativeEnv()
	if s.native.APIURL != "" {
		credential, revoke, issueErr := s.IssueNativeCapability(r)
		if issueErr != nil {
			outcome.Code = "native_capability_unavailable"
			return
		}
		defer revoke()
		env = append(env, "GROUPBOT_NATIVE_API_URL="+s.native.APIURL, "GROUPBOT_NATIVE_CAPABILITY="+credential)
		if r.GroupID != "" {
			env = append(env, "GROUPBOT_NATIVE_GROUP_ID="+r.GroupID)
		}
		if input.MCPServers != "" && input.MCPServers != "[]" {
			env = append(env, "GROUPBOT_NATIVE_MCP_SERVERS="+input.MCPServers)
		}
		// The Extension refuses every non-GroupBot tool unless this Run was
		// explicitly allowed by both the Agent and, in a group, the group.
		if input.ToolPolicy.Allowed() {
			env = append(env, "GROUPBOT_NATIVE_TOOLS=allow")
		}
	}
	result := s.native.Run(ctx, native.ChatSpec{Binary: profile.BinaryPath, CWD: profile.CWD, AgentDir: profile.AgentDir, SessionFile: filepath.Join(s.nativeDir, input.Session.Reference), NativeID: input.Session.NativeID, ModelID: input.AgentModelID, Create: input.Session.NativeID == "", MaxSeconds: profile.MaxRunSeconds, Mode: nativeMode(profile), Skills: profile.SkillsDirs, Images: nativeImages(input.Attachments), Env: env}, input.Text, func(e native.ChatEvent) error {
		var err error
		switch e.Kind {
		case "submitted":
			err = s.Store.NativeDeliverySubmitted(ctx, r, e.Text)
		case "accepted":
			err = s.Store.NativeDeliveryAccepted(ctx, r)
		case "delta":
			if len(e.Text) > 64*1024 {
				return storage.ErrConflict
			}
			err = s.Store.Delta(ctx, r, e.Text)
		default:
			err = s.Store.NativeProgress(ctx, r, e.Kind, e.Name)
		}
		if err == nil {
			s.signalEvents()
		}
		return err
	})
	code := result.Code
	if result.Diagnostic != "" {
		slog.Warn("native execution diagnostic", "run_id", r.ID, "code", result.Code, "stage", result.Diagnostic)
		// Keep the public error code stable while retaining a bounded, secret-free
		// startup stage in the durable Run record for local diagnosis.
		code += ":" + result.Diagnostic
	}
	outcome = storage.NativeOutcome{Text: result.Text, Code: code, RefusedTool: result.RefusedTool, Settled: result.Settled && result.Accepted, Stopped: result.Stopped, Persisted: result.Persisted}
}

// nativeImages adapts the storage view to the transport type. Storage already
// bounded and re-encoded the payload; the transport only base64-encodes it.
//
// Images are always passed when present, even for a text-only model: Pi reads
// the model catalog and drops blocks a model cannot accept, so GroupBot does
// not keep a second, drifting copy of model capabilities. The prompt text still
// describes the attachment, so a text-only model is told what it could not see.
func nativeImages(items []storage.AttachmentContext) []native.Image {
	out := []native.Image{}
	for _, item := range items {
		if item.Image && len(item.ImageData) > 0 {
			out = append(out, native.Image{MediaType: item.MediaType, Data: item.ImageData})
		}
	}
	return out
}
