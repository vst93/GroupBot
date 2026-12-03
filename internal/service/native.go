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
	env := s.native.Env
	if env == nil {
		env = os.Environ()
	} else {
		env = append([]string(nil), env...)
	}
	cleanEnv := env[:0]
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if key != "GROUPBOT_NATIVE_API_URL" && key != "GROUPBOT_NATIVE_CAPABILITY" && key != "GROUPBOT_NATIVE_GROUP_ID" {
			cleanEnv = append(cleanEnv, entry)
		}
	}
	env = cleanEnv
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
	}
	result := s.native.Run(ctx, native.ChatSpec{Binary: profile.BinaryPath, CWD: profile.CWD, AgentDir: profile.AgentDir, SessionFile: filepath.Join(s.nativeDir, input.Session.Reference), NativeID: input.Session.NativeID, ModelID: input.AgentModelID, Create: input.Session.NativeID == "", MaxSeconds: profile.MaxRunSeconds, Env: env}, input.Text, func(e native.ChatEvent) error {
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
	outcome = storage.NativeOutcome{Text: result.Text, Code: code, Settled: result.Settled && result.Accepted, Stopped: result.Stopped, Persisted: result.Persisted}
}
