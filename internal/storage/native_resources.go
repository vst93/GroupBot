package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// NativeResourceConfig describes resources known before a native process starts.
// AllowParallel remains opt-in until supervisor ownership/release evidence is
// qualified on the target platform. The service currently leaves it false.
type NativeResourceConfig struct {
	NativeDir     string
	Extension     string
	APIURL        string
	Env           []string
	AllowParallel bool
}

var ErrNativeResourceBusy = errors.New("native resource is busy")

type nativeResourceClaim struct {
	kind      string
	key       string
	exclusive bool
}

// nativeResourceKeys resolves all identities that can affect a trusted-local
// native process. Unknown identities add the global serial key; they are never
// interpreted as free or isolated.
func nativeResourceKeys(ctx context.Context, tx *sql.Tx, r Run, cfg *NativeResourceConfig) ([]nativeResourceClaim, error) {
	if cfg == nil {
		cfg = &NativeResourceConfig{}
	}
	var profileID string
	var profileGeneration int
	var binaryPath, cwd, agentDir, reference string
	if err := tx.QueryRowContext(ctx, `SELECT n.profile_id,n.profile_generation,p.binary_path,p.cwd,p.agent_dir,n.reference
		FROM native_sessions n JOIN native_profiles p ON p.id=n.profile_id AND p.generation=n.profile_generation
		WHERE n.session_id=?`, r.SessionID).Scan(&profileID, &profileGeneration, &binaryPath, &cwd, &agentDir, &reference); err != nil {
		return nil, mapped(err)
	}

	claims := []nativeResourceClaim{{kind: "profile", key: profileID + "@" + itoa(profileGeneration), exclusive: true}}
	unknown := !cfg.AllowParallel
	addPath := func(kind, path string, required, exclusive bool) {
		canonical, ok := canonicalNativePath(path)
		if !ok {
			if required {
				unknown = true
			}
			return
		}
		if cfg.AllowParallel && !nativePathIdentityAvailable(canonical) {
			unknown = true
		}
		claims = append(claims, nativeResourceClaim{kind: kind, key: canonical, exclusive: exclusive})
	}
	addPath("binary", binaryPath, true, false)
	canonicalCWD, cwdOK := canonicalNativePath(cwd)
	if !cwdOK {
		unknown = true
	} else {
		claims = append(claims, nativeResourceClaim{kind: "cwd", key: canonicalCWD, exclusive: true})
	}
	if agentDir == "" {
		defaultDir, ok := nativeDefaultAgentDir(cfg.Env)
		if !ok {
			unknown = true
		} else {
			addPath("agent_dir", defaultDir, true, true)
		}
	} else {
		addPath("agent_dir", agentDir, true, true)
	}
	if cfg.NativeDir == "" {
		unknown = true
	} else {
		addPath("native_dir", cfg.NativeDir, true, true)
		if canonicalDir, ok := canonicalNativePath(cfg.NativeDir); ok {
			if reference == "" || filepath.Base(reference) != reference || reference == "." {
				unknown = true
			} else {
				addPath("session_file", filepath.Join(canonicalDir, reference), true, true)
			}
		}
	}
	addPath("extension", cfg.Extension, true, true)
	if cfg.APIURL == "" && cfg.Env == nil {
		// The inherited process environment is still a shared trusted-local
		// resource, but its identity is represented by a digest below.
	}
	envKey := nativeEnvironmentKey(cfg)
	if envKey == "" {
		unknown = true
	} else {
		claims = append(claims, nativeResourceClaim{kind: "environment", key: envKey, exclusive: true})
	}
	if cfg.APIURL != "" {
		hash := sha256.Sum256([]byte(cfg.APIURL))
		claims = append(claims, nativeResourceClaim{kind: "environment", key: "api:" + hex.EncodeToString(hash[:]), exclusive: true})
	}
	if cwdOK {
		rows, err := tx.QueryContext(ctx, "SELECT root_path,root_device,root_inode FROM workspace_roots")
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var rootPath, device, inode string
			if err := rows.Scan(&rootPath, &device, &inode); err != nil {
				rows.Close()
				return nil, err
			}
			root, ok := canonicalNativePath(rootPath)
			if !ok {
				unknown = true
				continue
			}
			if pathWithin(root, canonicalCWD) || pathWithin(canonicalCWD, root) {
				info, statErr := os.Stat(root)
				currentDevice, currentInode, identified := "", "", false
				if statErr == nil && info.IsDir() {
					currentDevice, currentInode, identified = fileIdentity(info)
				}
				if !identified || device == "" || inode == "" || currentDevice != device || currentInode != inode {
					unknown = true
				} else {
					claims = append(claims, nativeResourceClaim{kind: "workspace", key: device + ":" + inode, exclusive: true})
				}
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	if unknown {
		claims = append(claims, nativeResourceClaim{kind: "global", key: "native", exclusive: true})
	}
	return uniqueNativeResourceClaims(claims), nil
}

func uniqueNativeResourceClaims(claims []nativeResourceClaim) []nativeResourceClaim {
	seen := map[string]bool{}
	out := make([]nativeResourceClaim, 0, len(claims))
	for _, claim := range claims {
		key := claim.kind + "\x00" + claim.key
		if claim.kind == "" || claim.key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, claim)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].kind == out[j].kind {
			return out[i].key < out[j].key
		}
		return out[i].kind < out[j].kind
	})
	return out
}

func nativeResourcesAvailable(ctx context.Context, tx *sql.Tx, claims []nativeResourceClaim) (bool, error) {
	for _, claim := range claims {
		if !claim.exclusive {
			continue
		}
		var occupied int
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM native_execution_resources
			WHERE resource_kind=? AND resource_key=? AND exclusive=1 AND state IN ('open','retained'))`, claim.kind, claim.key).Scan(&occupied); err != nil {
			return false, err
		}
		if occupied != 0 {
			return false, nil
		}
	}
	// The global fallback conflicts with every durable resource claim. A
	// fine-grained candidate also checks for a retained global claim.
	var occupied int
	if claimsContainKind(claims, "global") {
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM native_execution_resources
			WHERE state IN ('open','retained'))`).Scan(&occupied); err != nil {
			return false, err
		}
	} else if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM native_execution_resources
		WHERE resource_kind='global' AND state IN ('open','retained'))`).Scan(&occupied); err != nil {
		return false, err
	}
	if occupied != 0 {
		return false, nil
	}
	return true, nil
}

func claimsContainKind(claims []nativeResourceClaim, kind string) bool {
	for _, claim := range claims {
		if claim.kind == kind {
			return true
		}
	}
	return false
}

func insertNativeResources(ctx context.Context, tx *sql.Tx, runID string, claims []nativeResourceClaim) error {
	for _, claim := range claims {
		if _, err := tx.ExecContext(ctx, `INSERT INTO native_execution_resources(run_id,resource_kind,resource_key,exclusive,state,created_at)
			VALUES(?,?,?,?, 'open',?)`, runID, claim.kind, claim.key, nativeBoolInt(claim.exclusive), now()); err != nil {
			return mappedConstraint(err)
		}
	}
	return nil
}

func canonicalNativePath(path string) (string, bool) {
	if path == "" || !filepath.IsAbs(path) || strings.ContainsAny(path, "\x00\r\n") {
		return "", false
	}
	clean := filepath.Clean(path)
	probe := clean
	suffix := []string{}
	for {
		if _, err := os.Lstat(probe); err == nil {
			resolved, err := filepath.EvalSymlinks(probe)
			if err != nil {
				return "", false
			}
			resolved, err = filepath.Abs(resolved)
			if err != nil {
				return "", false
			}
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return filepath.Clean(resolved), true
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", false
		}
		suffix = append(suffix, filepath.Base(probe))
		probe = parent
	}
}

func nativePathIdentityAvailable(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		info, err = os.Stat(filepath.Dir(path))
	}
	if err != nil {
		return false
	}
	_, _, identified := fileIdentity(info)
	return identified
}

func nativeDefaultAgentDir(env []string) (string, bool) {
	home := ""
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key == "HOME" {
			home = value
			break
		}
	}
	if home == "" && env != nil {
		return "", false
	}
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home == "" {
		return "", false
	}
	return filepath.Join(home, ".pi", "agent"), true
}

func nativeEnvironmentKey(cfg *NativeResourceConfig) string {
	env := cfg.Env
	if env == nil {
		env = os.Environ()
	}
	filtered := make([]string, 0, len(env)+1)
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if key == "GROUPBOT_NATIVE_API_URL" || key == "GROUPBOT_NATIVE_CAPABILITY" || key == "GROUPBOT_NATIVE_GROUP_ID" {
			continue
		}
		filtered = append(filtered, entry)
	}
	sort.Strings(filtered)
	filtered = append(filtered, "api_url="+cfg.APIURL)
	hash := sha256.Sum256([]byte(strings.Join(filtered, "\x00")))
	return hex.EncodeToString(hash[:])
}

func itoa(value int) string { return strconv.Itoa(value) }

func nativeBoolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
