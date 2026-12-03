#!/usr/bin/env python3
"""Run paired native Pi terminal and GroupBot private-chat checks on Linux."""

import argparse
import contextlib
import datetime
import errno
import fcntl
import http.client
import http.server
import json
import os
from pathlib import Path
import pty
import re
import secrets
import struct
import subprocess
import tempfile
import termios
import threading
import time
import urllib.request

MODEL = "group/dsv41"
TURN_TIMEOUT = 45


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).isoformat()


def poll(read, timeout):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if result := read():
            return result
        time.sleep(0.1)
    raise TimeoutError


@contextlib.contextmanager
def child_process(command, **kwargs):
    process = subprocess.Popen(command, **kwargs)
    try:
        yield process
    finally:
        if process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()


@contextlib.contextmanager
def observe_gateway(gateway_key):
    requests = []
    lock = threading.Lock()

    class Relay(http.server.BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_POST(self):
            if self.path != "/v1/chat/completions":
                self.send_error(404)
                return
            body = self.rfile.read(int(self.headers["Content-Length"]))
            payload = json.loads(body)
            row = {
                "model": MODEL if payload.get("model") == MODEL else None,
                "tools": sorted(tool.get("function", {}).get("name", "") for tool in payload.get("tools", [])),
                "user_message_count": sum(m["role"] == "user" for m in payload["messages"]),
            }
            with lock:
                requests.append(row)
                if len(requests) > 2 or not row["model"] or not payload.get("stream"):
                    row["forwarded"] = False
                    self.send_error(409)
                    return
                row["forwarded"] = True
            upstream = http.client.HTTPConnection("127.0.0.1", 3425, timeout=TURN_TIMEOUT)
            try:
                upstream.request("POST", self.path, body, {
                    "Authorization": f"Bearer {gateway_key}", "Content-Type": "application/json",
                })
                response = upstream.getresponse()
                row["http_status"] = response.status
                self.send_response(response.status)
                self.send_header("Content-Type", response.getheader("Content-Type", "application/json"))
                self.end_headers()
                for line in iter(response.readline, b""):
                    if line.startswith(b"data: {"):
                        event = json.loads(line[6:])
                        if event.get("model") == MODEL:
                            row["response_model"] = MODEL
                        if usage := event.get("usage"):
                            details = usage.get("prompt_tokens_details") or {}
                            row["usage"] = {
                                **{key: usage.get(key) for key in ("prompt_tokens", "completion_tokens", "total_tokens")},
                                "cached_tokens": details.get("cached_tokens"),
                                "cache_write_tokens": usage.get("cache_creation_input_tokens"),
                            }
                        if any(c.get("finish_reason") for c in event.get("choices", [])):
                            row["finish_reason_received"] = True
                    self.wfile.write(line)
                    self.wfile.flush()
            except (OSError, http.client.HTTPException) as error:
                row["relay_error"] = type(error).__name__
            finally:
                upstream.close()

    with http.server.ThreadingHTTPServer(("127.0.0.1", 0), Relay) as server:
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            yield f"http://127.0.0.1:{server.server_port}/v1", requests
        finally:
            server.shutdown()
            thread.join()


def prepare_profile(profile, endpoint):
    profile.mkdir(mode=0o700)
    settings = {
        "defaultProvider": "local-qa", "defaultModel": MODEL, "defaultThinkingLevel": "off",
        "defaultProjectTrust": "always", "defaultTools": [], "cacheWarming": "off",
        "compaction": {"enabled": False}, "retry": {"enabled": False, "provider": {"maxRetries": 0, "timeoutMs": 40000}},
        "extensions": ["-builtin:mcp", "-builtin:llama.cpp", "-builtin:codemode", "-builtin:tool-search"],
    }
    models = {"providers": {"local-qa": {"api": "openai-completions", "baseUrl": endpoint,
        "apiKey": "local-test-observer", "models": [{"id": MODEL, "maxTokens": 768, "contextWindow": 32768}]
    }}}
    for filename, document in (("settings.json", settings), ("models.json", models)):
        (profile / filename).write_text(json.dumps(document), encoding="utf-8")


def test_env(**overrides):
    env = {**os.environ, "PI_OFFLINE": "1", **overrides}
    env.pop("GROUPBOT_BENCHMARK_GATEWAY_KEY", None)
    return env


def terminal_turns(pi, profile, workspace, prompts, expected, turns):
    session = profile / "terminal.jsonl"
    master, slave = pty.openpty()
    fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack("HHHH", 32, 120, 0, 0))
    os.set_blocking(master, False)
    env = test_env(TERM="xterm-256color")
    env.pop("PI_CODING_AGENT_SESSION_DIR", None)

    def latest_reply(index):
        try:
            os.read(master, 65536)
        except OSError as error:
            if error.errno not in (errno.EAGAIN, errno.EIO):
                raise
        if not session.exists():
            return None
        lines = session.read_text(encoding="utf-8").splitlines()
        replies = []
        for line in lines:
            try:
                entry = json.loads(line)
            except json.JSONDecodeError:
                continue
            message = entry.get("message", {})
            if message.get("role") == "assistant":
                replies.append(message)
        return replies[index] if len(replies) > index else None

    try:
        start = time.monotonic()
        with child_process([pi, "--agent-dir", profile, "--session", session, prompts[0]],
                           cwd=workspace, env=env, stdin=slave, stdout=slave, stderr=slave):
            for index, answer in enumerate(expected):
                if index:
                    start = time.monotonic()
                    os.write(master, (prompts[index] + "\r").encode())
                message = poll(lambda: latest_reply(index), TURN_TIMEOUT)
                text = "".join(part["text"] for part in message["content"] if part["type"] == "text")
                turns.append({"elapsed_ms": round((time.monotonic() - start) * 1000),
                              "status": message.get("stopReason"), "exact": text == answer})
    finally:
        os.close(master)
        os.close(slave)


def product_turns(groupbot, pi, profile, workspace, prompts, expected, turns):
    data = profile / "groupbot-data"
    env = test_env(GROUPBOT_LISTEN="127.0.0.1:0")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    subprocess.run([groupbot, "init", "--data-dir", data], env=env, capture_output=True, check=True, timeout=15)
    token = (data / "owner.token").read_text().strip()
    with tempfile.TemporaryFile() as log, child_process([groupbot, "serve", "--data-dir", data],
            cwd=workspace, env=env, stdout=log, stderr=log):
        def service_address():
            match = re.search(rb"groupbot listening.*?address=(127\.0\.0\.1:\d+)", os.pread(log.fileno(), 65536, 0))
            return match[1].decode() if match else None

        address = poll(service_address, 12)

        def api(path, body=None, key=""):
            request = urllib.request.Request(f"http://{address}/api/v1{path}",
                data=None if body is None else json.dumps(body).encode(),
                headers={"Authorization": f"Bearer {token}", "Content-Type": "application/json", "Idempotency-Key": key})
            with opener.open(request, timeout=5) as response:
                return json.load(response)

        assert api("/status")["native_chat_ready"]
        native = api("/profiles", {"name": "Benchmark", "binary_path": str(pi), "agent_dir": str(profile),
            "cwd": str(workspace), "trust_mode": "personal_trusted_local", "trust_acknowledged": True, "max_run_seconds": TURN_TIMEOUT})
        agent = api("/agents", {"name": "Benchmark", "runtime": "pi-native", "profile_id": native["id"], "profile_generation": 1})
        conversation = api("/conversations", {"title": "Benchmark", "agent_id": agent["id"]})
        path = f"/conversations/{conversation['id']}/messages"
        for index, (prompt, answer) in enumerate(zip(prompts, expected)):
            start = time.monotonic()
            run_id = api(path, {"content": prompt}, f"turn-{index}")["run"]["id"]

            def settled():
                run = api(f"/runs/{run_id}")
                return run if run["status"] not in ("running", "queued") else None

            run = poll(settled, TURN_TIMEOUT + 5)
            messages = api(path)["items"]
            turns.append({"elapsed_ms": round((time.monotonic() - start) * 1000), "status": run["status"],
                          "exact": any(m["source_run_id"] == run_id and m["content"] == answer
                                       for m in messages if m["role"] == "assistant")})
            if run["status"] != "completed":
                break


def run_pair(args, index, key):
    marker = secrets.token_hex(7)
    prompts = [f"The fixture value is {marker}. Keep it for the next turn. Respond with only the fixture value.",
               "Return the previously given fixture value with -revised appended. Output only that result."]
    expected = [marker, f"{marker}-revised"]
    order = "AB" if index % 2 else "BA"
    with tempfile.TemporaryDirectory(prefix="groupbot-pair-") as directory:
        root = Path(directory)
        workspace = root / "workspace"
        workspace.mkdir()
        pair = {"pair": index, "order": order, "started_at": utc_now(), "arms": {}}
        for arm in order:
            turns = []
            with observe_gateway(key) as (endpoint, requests):
                profile = root / arm
                prepare_profile(profile, endpoint)
                result = {"turns": turns, "requests": requests}
                try:
                    if arm == "A":
                        terminal_turns(args.pi, profile, workspace, prompts, expected, turns)
                    else:
                        product_turns(args.groupbot, args.pi, profile, workspace, prompts, expected, turns)
                except (AssertionError, OSError, TimeoutError, ValueError, subprocess.SubprocessError) as error:
                    result["error"] = type(error).__name__
                pair["arms"][arm] = result
        return pair


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--pi", type=lambda path: Path(path).absolute(), required=True)
    parser.add_argument("--groupbot", type=lambda path: Path(path).absolute(), required=True)
    parser.add_argument("--pair", type=int, choices=(1, 2, 3), required=True)
    args = parser.parse_args()
    key = os.environ.get("GROUPBOT_BENCHMARK_GATEWAY_KEY")
    if not key:
        parser.error("set GROUPBOT_BENCHMARK_GATEWAY_KEY for the authorized loopback gateway")
    print(json.dumps(run_pair(args, args.pair, key)))


if __name__ == "__main__":
    main()
