//go:build linux

package pirpc

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// An offline test-only Isolated Profile, NEVER a transparent Personal Profile
// replacement. Exact managed installation layout and /usr dependencies are
// required. Missing bwrap/namespaces/mounts reject startup; no fallback or sudo.
func isolatedFixture(t *testing.T) (Spec, *providerFixture, string) {
	t.Helper()
	if os.Getenv("GROUPBOT_PI_SANDBOX_PROBE") != "1" {
		t.Skip("requires explicit opt-in to offline bubblewrap namespace experiments")
	}
	spec, f, agent := fixture(t)
	binary, err := exec.LookPath(spec.Binary)
	if err != nil {
		t.Fatal(err)
	}
	binary, err = filepath.EvalSymlinks(binary)
	if err != nil {
		t.Fatal(err)
	}
	install := filepath.Join(filepath.Dir(filepath.Dir(binary)), "install")
	versionBytes, err := os.ReadFile(filepath.Join(install, "current-version"))
	if err != nil {
		t.Fatal("sandbox probe requires the managed Pi installation layout")
	}
	version := strings.TrimSpace(string(versionBytes))
	if !regexp.MustCompile(`^[0-9][0-9A-Za-z._+-]*$`).MatchString(version) {
		t.Fatal("invalid managed Pi version")
	}
	release := filepath.Join(install, "releases", version)
	if _, err := os.Stat(filepath.Join(release, "node_modules/.bin/pi")); err != nil {
		t.Fatal("managed release unavailable")
	}
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		t.Fatal("required sandbox unavailable: no unsandboxed fallback")
	}
	root := filepath.Dir(spec.CWD)
	sessions := filepath.Join(root, "sessions")
	if err := os.Mkdir(sessions, 0700); err != nil {
		t.Fatal(err)
	}
	spec.SessionFile = filepath.Join(sessions, "session.jsonl")
	// Bind only known runtime/resources and this generated fixture. No host
	// /home, /run, /etc, global auth, docker socket, DBus or network namespace.
	args := []string{bwrap, "--unshare-user", "--unshare-ipc", "--unshare-pid", "--unshare-net", "--unshare-uts", "--unshare-cgroup", "--disable-userns", "--assert-userns-disabled", "--die-with-parent", "--new-session", "--cap-drop", "ALL",
		"--ro-bind", "/usr", "/usr", "--symlink", "usr/bin", "/bin", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib", "/lib64",
		"--proc", "/proc", "--dev", "/dev", "--size", "67108864", "--tmpfs", "/tmp", "--dir", "/etc",
		"--ro-bind", binary, binary, "--ro-bind", filepath.Join(install, "current-version"), filepath.Join(install, "current-version"), "--ro-bind", release, release,
		"--ro-bind", filepath.Dir(spec.Extension), filepath.Dir(spec.Extension),
		// Pi must create native trust/lock state. Only the generated profile
		// directory is writable; selected config/resources are readonly mounts.
		"--bind", agent, agent,
		"--ro-bind", filepath.Join(agent, "settings.json"), filepath.Join(agent, "settings.json"),
		"--ro-bind", filepath.Join(agent, "models.json"), filepath.Join(agent, "models.json"),
		"--ro-bind", filepath.Join(agent, "auth.json"), filepath.Join(agent, "auth.json"),
		"--ro-bind", filepath.Join(agent, "extensions"), filepath.Join(agent, "extensions"),
		"--ro-bind", filepath.Join(agent, "package"), filepath.Join(agent, "package"),
		"--ro-bind", filepath.Join(agent, "skills"), filepath.Join(agent, "skills"),
		"--bind", spec.CWD, spec.CWD, "--bind", sessions, sessions,
		"--chdir", spec.CWD, "--clearenv", "--setenv", "PATH", "/usr/bin", "--setenv", "HOME", root, "--setenv", "LANG", "C.UTF-8", "--setenv", "PI_CODING_AGENT_DIR", agent, "--setenv", "PI_OFFLINE", "1",
		"--", binary}
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
	}
	launcher := filepath.Join(root, "isolated-pi")
	put(t, launcher, "#!/bin/sh\nexec "+strings.Join(quoted, " ")+" \"$@\"\n")
	if err := os.Chmod(launcher, 0700); err != nil {
		t.Fatal(err)
	}
	spec.Binary = launcher
	return spec, f, agent
}

// Returns booleans only, never tested file contents or environment values.
func bashJSON(t *testing.T, c *Client, command string) map[string]any {
	t.Helper()
	r := call(t, c, "bash", map[string]any{"command": command})
	var result struct {
		Output    string `json:"output"`
		ExitCode  int    `json:"exitCode"`
		Cancelled bool   `json:"cancelled"`
	}
	if err := json.Unmarshal(r["data"], &result); err != nil || result.ExitCode != 0 || result.Cancelled {
		t.Fatal("isolation command failed (output withheld)")
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(result.Output), &out); err != nil {
		t.Fatal("isolation command did not return diagnostic JSON")
	}
	return out
}

func nodeCommand(source string) string {
	return "node -e '" + strings.ReplaceAll(source, "'", "'\\''") + "'"
}

func TestNativeOfflineSandboxBoundaries(t *testing.T) {
	spec, f, agent := isolatedFixture(t)
	before := configHashes(t, agent)
	root := filepath.Dir(spec.CWD)
	outside := filepath.Join(root, "host-secret-canary")
	put(t, outside, "synthetic-private-canary")
	if err := os.Symlink(outside, filepath.Join(spec.CWD, "escape-link")); err != nil {
		t.Fatal(err)
	}
	// A listening host endpoint makes failure inside meaningful, not merely a
	// connection to a closed port. No external traffic is attempted.
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var connections atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			connections.Add(1)
			conn.Close()
		}
	}()
	testConn, err := net.DialTimeout("tcp4", listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	testConn.Close()
	// Use a dedicated marker only in the outer fixture environment, not secrets.
	spec.Env = append(spec.Env, "GROUPBOT_HOST_ONLY_CANARY=synthetic-env-marker")
	c := start(t, spec)
	inv := inventory(t, c)
	if inv["provider"] != "groupbot-fixture" || inv["packageCommandCount"].(float64) < 1 {
		t.Fatal("native resource inheritance in isolated profile failed")
	}
	body := fmt.Sprintf(`const fs=require("fs"),cp=require("child_process"),net=require("net");
const deniedRead=p=>{try{fs.readFileSync(p);return false}catch(e){return ["ENOENT","EACCES","EPERM"].includes(e.code)}};
const deniedWrite=p=>{try{fs.writeFileSync(p,"unexpected");return false}catch(e){return ["EROFS","EACCES","EPERM","ENOENT"].includes(e.code)}};
const ns=cp.spawnSync("unshare",["--user","true"],{stdio:"ignore"});
const result={outside:deniedRead(%q),symlink:deniedRead("escape-link"),traversal:deniedRead("../host-secret-canary"),profileRead:fs.readFileSync(%q,"utf8").includes("groupbot-fixture"),profileWrite:deniedWrite(%q),env:process.env.GROUPBOT_HOST_ONLY_CANARY===undefined,bus:!fs.existsSync("/run/user"),docker:!fs.existsSync("/run/docker.sock"),noHostProc:!fs.existsSync(%q),noNewUserns:!ns.error&&ns.status!==null&&ns.status!==0};
fs.writeFileSync("allowed-output","fixture-write"); result.workspace=fs.readFileSync("allowed-output","utf8")==="fixture-write";
const status=fs.readFileSync("/proc/self/status","utf8"); result.noNewPrivileges=/NoNewPrivs:\s+1/.test(status); result.noCapabilities=/CapEff:\s+0+\n/.test(status);
const socket=net.createConnection({host:"127.0.0.1",port:%d});let finished=false;
const finish=blocked=>{if(finished)return;finished=true;socket.destroy();result.hostNetworkBlocked=blocked;console.log(JSON.stringify(result))};socket.on("connect",()=>finish(false));socket.on("error",()=>finish(true));socket.setTimeout(500,()=>finish(true));`, outside, filepath.Join(agent, "settings.json"), filepath.Join(agent, "settings.json"), fmt.Sprintf("/proc/%d/root%s", os.Getpid(), outside), listener.Addr().(*net.TCPAddr).Port)
	checks := bashJSON(t, c, nodeCommand(body))
	for _, key := range []string{"outside", "symlink", "traversal", "profileRead", "profileWrite", "env", "bus", "docker", "noHostProc", "noNewUserns", "workspace", "noNewPrivileges", "noCapabilities", "hostNetworkBlocked"} {
		if checks[key] != true {
			t.Fatalf("offline isolation boundary failed: %s", key)
		}
	}
	c.Close()
	if before != configHashes(t, agent) {
		t.Fatal("read-only profile changed")
	}
	canary, err := os.ReadFile(outside)
	if err != nil || string(canary) != "synthetic-private-canary" {
		t.Fatal("host canary changed")
	}
	if f.count() != 0 || connections.Load() != 1 {
		t.Fatal("unexpected host network or model request")
	}
	if _, err := os.Stat(spec.SessionFile); !os.IsNotExist(err) {
		t.Fatal("bash-only native persistence changed; re-audit")
	}
	spec.Create = false
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	resumed, err := Open(ctx, spec)
	if err == nil {
		resumed.Close()
		t.Fatal("non-durable initial reference accepted")
	}
	t.Log("offline bwrap + actual Pi: approved workspace writable; selected config readonly, generated native state writable; host canary/symlink/traversal/proc-root/env/socket paths blocked; host loopback unreachable; no new userns/caps; zero model calls; bash-only new Session has NO durable file and resume is refused; NOT Personal Profile or online-model acceptance")
}

func TestNativeOfflineSandboxLauncherDeath(t *testing.T) {
	spec, f, _ := isolatedFixture(t)
	c := start(t, spec)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Never signal a sandbox PID from the host; namespaces reuse PID values.
	call(t, c, "bash", map[string]any{"command": "setsid sh -c 'while true; do echo tick >> heartbeat; sleep 0.03; done' </dev/null >/dev/null 2>&1 &"})
	path := filepath.Join(spec.CWD, "heartbeat")
	deadline := time.Now().Add(3 * time.Second)
	for {
		b, _ := os.ReadFile(path)
		if len(b) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sandbox detached heartbeat not started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.Kill()
	select {
	case <-c.Done():
	case <-ctx.Done():
		t.Fatal("sandbox launcher did not exit")
	}
	// Allow namespace teardown, then verify no further detached writes.
	time.Sleep(100 * time.Millisecond)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	after, err := os.ReadFile(path)
	if err != nil || len(after) != len(before) {
		t.Fatal("sandbox detached shell survived launcher death")
	}
	if f.count() != 0 {
		t.Fatal("sandbox lifecycle test called a model")
	}
	t.Log("killing own bubblewrap launcher stops detached sandbox heartbeat via PID namespace/parent-death boundary; no host PID interpretation or model call; cgroup/resource ceilings still separate")
}

func TestNativeSandboxMissingMountRefused(t *testing.T) {
	spec, f, agent := isolatedFixture(t)
	// Removing only our generated resource after launcher construction forces a
	// required mount error. Never replace mandatory binds with --bind-try.
	if err := os.RemoveAll(agent); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := Open(ctx, spec)
	if err == nil {
		c.Close()
		t.Fatal("missing required sandbox mount accepted")
	}
	if _, err := os.Stat(spec.SessionFile); !os.IsNotExist(err) || f.count() != 0 {
		t.Fatal("sandbox failed open")
	}
	t.Log("missing generated mandatory profile mount rejects startup; no bare CLI fallback, session file or model request")
}

func TestNativeOfflineSandboxResume(t *testing.T) {
	spec, f, _ := isolatedFixture(t)
	// Seed a genuine native session using the loopback synthetic provider, then
	// restore the exact reference offline. No fabricated JSONL or history replay.
	seedSpec := spec
	seedSpec.Binary = nativeBinary(t)
	seed := start(t, seedSpec)
	prompt(t, seed, "offline-resume-native-marker")
	id := sessionEntries(t, spec, "session")[0].String("id")
	seed.Close()
	if f.count() != 1 {
		t.Fatal("expected one synthetic seed call")
	}
	spec.Create = false
	c := start(t, spec)
	messages := call(t, c, "get_messages", nil)
	if !strings.Contains(string(messages["data"]), "offline-resume-native-marker") {
		t.Fatal("native history not restored")
	}
	check := bashJSON(t, c, nodeCommand(`console.log(JSON.stringify({resumed:true}))`))
	if check["resumed"] != true {
		t.Fatal("sandbox resumed command failed")
	}
	c.Close()
	resumed := start(t, spec)
	messages = call(t, resumed, "get_messages", nil)
	if !strings.Contains(string(messages["data"]), "bashExecution") || f.count() != 1 || sessionEntries(t, spec, "session")[0].String("id") != id {
		t.Fatal("same native file did not persist/reopen offline")
	}
	t.Log("one synthetic seed call outside sandbox; existing native ref reopens twice offline with same ID and persisted bash entry; zero requests inside sandbox, no replay; not online isolated-model verification")
}
