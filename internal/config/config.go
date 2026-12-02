package config

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	host "runtime"
	"strconv"
	"strings"

	"groupbot/internal/privatefs"
	"groupbot/internal/runtime"
)

type Config struct {
	BuiltinNativeExtension bool              `json:"builtin_native_extension,omitempty"`
	TestReceiptPublicKey   ed25519.PublicKey `json:"test_receipt_public_key,omitempty"`
	NativeExtension        string            `json:"native_extension,omitempty"`
	// Explicit, new-data-directory-only v3 development path. Not deployment cutover.
	NativeDevelopment       bool            `json:"native_development,omitempty"`
	MaxAgentRuns            int             `json:"max_agent_runs"`
	MaxGroupRuns            int             `json:"max_group_runs"`
	PiWorker                string          `json:"pi_worker,omitempty"`
	CodexPath               string          `json:"codex_path,omitempty"`
	ACPPath                 string          `json:"acp_path,omitempty"`
	FeishuVerificationToken string          `json:"-"`
	Models                  []runtime.Model `json:"models,omitempty"`
	Listen                  string          `json:"listen"`
	MaxConcurrentRuns       int             `json:"max_concurrent_runs"`
	ContextMaxBytes         int             `json:"context_max_bytes"`
	DataDir                 string          `json:"-"`
	Token                   string          `json:"-"`
}

func DefaultDir() (string, error) {
	if value := os.Getenv("GROUPBOT_DATA_DIR"); value != "" {
		return filepath.Abs(value)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".groupbot"), nil
}

// Init never overwrites an existing configuration or credential.
func Init(root string) error { return initConfig(root, false) }

// InitDesktop selects native chat only when creating a fresh supported desktop workspace.
func InitDesktop(root string) error {
	return initConfig(root, host.GOOS == "darwin" || host.GOOS == "linux")
}

func initConfig(root string, desktopNative bool) error {
	if err := privatefs.InitRoot(root); err != nil {
		return err
	}
	c := Config{NativeDevelopment: desktopNative, BuiltinNativeExtension: desktopNative, MaxAgentRuns: 3, MaxGroupRuns: 4, Listen: "127.0.0.1:8080", MaxConcurrentRuns: 4, ContextMaxBytes: 16384}
	body, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := create(filepath.Join(root, "config.json"), append(body, '\n')); err != nil {
		return err
	}
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return err
	}
	return create(filepath.Join(root, "owner.token"), []byte(hex.EncodeToString(token)+"\n"))
}

func create(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		return err
	}
	return file.Sync()
}

func Load(root string) (Config, error) { return load(root, true, true) }

// ValidateRestore checks persisted configuration and credentials without applying
// environment overrides or requiring machine-local executables to exist.
func ValidateRestore(root string) error {
	_, err := LoadPersisted(root)
	return err
}

// LoadPersisted is for offline backup/restore, without environment overrides or
// machine-local executable checks. It never authorizes live execution.
func LoadPersisted(root string) (Config, error) { return load(root, false, false) }

func load(root string, applyEnvironment, requireWorker bool) (Config, error) {
	c := Config{DataDir: root, MaxAgentRuns: 3, MaxGroupRuns: 4}
	if err := privatefs.CheckRoot(root); err != nil {
		return c, err
	}
	file, err := os.Open(filepath.Join(root, "config.json"))
	if err != nil {
		return c, fmt.Errorf("read config (run groupbot init first): %w", err)
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return c, fmt.Errorf("invalid config: %w", err)
	}
	if applyEnvironment {
		if value := os.Getenv("GROUPBOT_LISTEN"); value != "" {
			c.Listen = value
		}
		if value := os.Getenv("GROUPBOT_MAX_CONCURRENT_RUNS"); value != "" {
			c.MaxConcurrentRuns, err = strconv.Atoi(value)
			if err != nil {
				return c, errors.New("GROUPBOT_MAX_CONCURRENT_RUNS must be an integer")
			}
		}
	}
	if _, _, err := net.SplitHostPort(c.Listen); err != nil {
		return c, errors.New("listen must be host:port")
	}
	if c.MaxAgentRuns < 1 || c.MaxAgentRuns > 32 || c.MaxGroupRuns < 1 || c.MaxGroupRuns > 32 {
		return c, errors.New("max_agent_runs and max_group_runs must be 1..32")
	}
	if c.MaxConcurrentRuns < 1 || c.MaxConcurrentRuns > 32 {
		return c, errors.New("max_concurrent_runs must be 1..32")
	}
	if c.ContextMaxBytes < 1024 || c.ContextMaxBytes > 1024*1024 {
		return c, errors.New("context_max_bytes must be 1024..1048576")
	}

	if applyEnvironment {
		if value := os.Getenv("GROUPBOT_PI_WORKER"); value != "" {
			c.PiWorker = value
		}
		if value := os.Getenv("GROUPBOT_CODEX_PATH"); value != "" {
			c.CodexPath = value
		}
		if value := os.Getenv("GROUPBOT_FEISHU_VERIFICATION_TOKEN"); value != "" {
			c.FeishuVerificationToken = value
		}
	}
	if c.TestReceiptPublicKey != nil && (!c.NativeDevelopment || len(c.TestReceiptPublicKey) != ed25519.PublicKeySize) {
		return c, errors.New("test_receipt_public_key requires native development mode and a 32-byte Ed25519 public key")
	}
	if c.BuiltinNativeExtension && (!c.NativeDevelopment || c.NativeExtension != "") {
		return c, errors.New("builtin_native_extension requires native development and no external extension")
	}
	if c.NativeExtension != "" {
		if !c.NativeDevelopment || !filepath.IsAbs(c.NativeExtension) {
			return c, errors.New("native_extension requires native development mode and an absolute path")
		}
		if requireWorker {
			info, err := os.Stat(c.NativeExtension)
			if err != nil || !info.Mode().IsRegular() {
				return c, errors.New("native_extension must reference the product Extension file")
			}
		}
	}
	if requireWorker && host.GOOS == "windows" && (c.PiWorker != "" || c.CodexPath != "") {
		return c, errors.New("legacy Pi and Codex worker supervision requires Unix")
	}
	if c.NativeDevelopment && (c.PiWorker != "" || c.CodexPath != "" || c.ACPPath != "" || len(c.Models) != 0) {
		return c, errors.New("native_development cannot enable legacy workers or platform model configuration")
	}
	if c.PiWorker != "" {
		c.PiWorker, err = filepath.Abs(c.PiWorker)
		if err != nil {
			return c, errors.New("invalid pi_worker path")
		}
		if requireWorker {
			info, statErr := os.Stat(c.PiWorker)
			if statErr != nil || !info.Mode().IsRegular() {
				return c, errors.New("pi_worker must be a built regular worker file")
			}
		}
	}
	if c.CodexPath != "" {
		c.CodexPath, err = filepath.Abs(c.CodexPath)
		if err != nil {
			return c, errors.New("invalid codex_path")
		}
		if requireWorker {
			info, statErr := os.Stat(c.CodexPath)
			if statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
				return c, errors.New("codex_path must be an executable regular file")
			}
		}
	}
	if c.ACPPath != "" {
		c.ACPPath, err = filepath.Abs(c.ACPPath)
		if err != nil {
			return c, errors.New("invalid acp_path")
		}
		if requireWorker {
			info, statErr := os.Stat(c.ACPPath)
			if statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
				return c, errors.New("acp_path must be an executable regular file")
			}
		}
	}
	ids := map[string]bool{}
	for i := range c.Models {
		if err := c.Models[i].Validate(); err != nil {
			return c, fmt.Errorf("model %d: %w", i, err)
		}
		if ids[c.Models[i].ID] {
			return c, errors.New("duplicate model id")
		}
		ids[c.Models[i].ID] = true
	}
	path := filepath.Join(root, "owner.token")
	info, err := os.Lstat(path)
	if err != nil {
		return c, fmt.Errorf("read owner token: %w", err)
	}
	if !info.Mode().IsRegular() {
		return c, errors.New("owner.token must be a private regular file (0600)")
	}
	tokenFile, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer tokenFile.Close()
	if err = privatefs.CheckToken(tokenFile); err != nil {
		return c, err
	}
	data, err := io.ReadAll(io.LimitReader(tokenFile, 1025))
	if len(data) > 1024 {
		return c, errors.New("owner.token exceeds maximum size")
	}
	if err != nil {
		return c, err
	}
	c.Token = strings.TrimSpace(string(data))
	decoded, err := hex.DecodeString(c.Token)
	if err != nil || len(decoded) != 32 {
		return c, errors.New("owner.token must contain a 256-bit hex token")
	}
	return c, nil
}
