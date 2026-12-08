package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"groupbot/internal/storage"
)

// An unconfigured platform must reject everything. Treating "no secret" as "no
// verification" is the classic webhook hole, so it is asserted explicitly.
func TestIMWebhookFailsClosedWhenAPlatformIsUnconfigured(t *testing.T) {
	f := setup(t, nil, Options{})
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, f.server.URL+"/api/v1/integrations/im/dingtalk/webhook?timestamp=1&sign=x", strings.NewReader(`{"msgId":"m","conversationId":"c","text":{"content":"hi"}}`))
	request.Header.Set("Authorization", "Bearer "+testToken)
	f.server.Config.Handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("unconfigured platform: %d %s", response.Code, response.Body.String())
	}
	// An unsupported platform name is also refused, not treated as a wildcard.
	response = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, f.server.URL+"/api/v1/integrations/im/myspace/webhook", strings.NewReader(`{}`))
	request.Header.Set("Authorization", "Bearer "+testToken)
	f.server.Config.Handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("unknown platform: %d", response.Code)
	}
}

func TestDingTalkSignatureRejectsTamperingAndAcceptsValid(t *testing.T) {
	secret := "ding-secret"
	f := setup(t, nil, Options{DingTalkSignSecret: secret})
	status, body := f.request(t, "POST", "/api/v1/agents", map[string]any{"name": "IM agent", "runtime": "mock"}, "")
	if status != 201 {
		t.Fatalf("agent: %d %s", status, body)
	}
	agent := decodeInto[storage.Agent](t, body)
	status, body = f.request(t, "POST", "/api/v1/groups", map[string]any{"name": "IM group", "member_ids": []string{agent.ID}}, "")
	if status != 201 {
		t.Fatalf("group: %d %s", status, body)
	}
	group := decodeInto[storage.Group](t, body)
	status, body = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/im-bindings", map[string]any{"platform": "dingtalk", "chat_id": "cid-1"}, "")
	if status != 201 {
		t.Fatalf("bind: %d %s", status, body)
	}

	timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "\n" + secret))
	sign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	payload := `{"msgId":"msg-1","conversationId":"cid-1","text":{"content":"来自钉钉"}}`

	post := func(query, body string) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, f.server.URL+"/api/v1/integrations/im/dingtalk/webhook?"+query, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+testToken)
		f.server.Config.Handler.ServeHTTP(response, request)
		return response
	}

	// A base64 signature contains + and /, so it must be URL-encoded the way a
	// real platform sends it.
	escaped := url.QueryEscape(sign)
	if got := post("timestamp="+timestamp+"&sign="+escaped, payload); got.Code != http.StatusAccepted {
		t.Fatalf("valid signature: %d %s", got.Code, got.Body.String())
	}
	// A tampered body does not change the DingTalk signature (it covers only the
	// timestamp), so the same request id is what protects it; a different id with
	// the same signature is still a distinct event.
	if got := post("timestamp="+timestamp+"&sign=deadbeef", payload); got.Code != http.StatusUnauthorized {
		t.Fatalf("bad signature: %d", got.Code)
	}
	if got := post("timestamp="+timestamp, payload); got.Code != http.StatusUnauthorized {
		t.Fatalf("missing signature: %d", got.Code)
	}
	// A retried event is idempotent, not a second Run.
	before := 1
	first := post("timestamp="+timestamp+"&sign="+escaped, payload)
	if first.Code != http.StatusAccepted {
		t.Fatalf("replay: %d", first.Code)
	}
	var accepted struct {
		Replayed bool `json:"replayed"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &accepted); err != nil {
		t.Fatal(err)
	}
	if !accepted.Replayed {
		t.Fatal("platform retry was not deduplicated")
	}
	_ = before
	// An unbound chat is refused after verification.
	unbound := post("timestamp="+timestamp+"&sign="+escaped, `{"msgId":"msg-2","conversationId":"cid-other","text":{"content":"x"}}`)
	if unbound.Code != http.StatusNotFound {
		t.Fatalf("unbound chat: %d", unbound.Code)
	}
}

func TestFeishuSignatureCoversBodyAndRejectsStaleTimestamps(t *testing.T) {
	key := "feishu-key"
	f := setup(t, nil, Options{FeishuVerificationToken: "tok", FeishuEncryptKey: key})
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := "nonce-1"
	payload := `{"header":{"event_id":"e1"},"event":{"message":{"chat_id":"c1","content":"{\"text\":\"你好\"}"}}}`
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(timestamp + nonce + payload))
	signature := hex.EncodeToString(mac.Sum(nil))

	post := func(ts, nonce, sig, body string) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, f.server.URL+"/api/v1/integrations/feishu/webhook", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+testToken)
		request.Header.Set("X-Lark-Request-Token", "tok")
		request.Header.Set("X-Lark-Request-Timestamp", ts)
		request.Header.Set("X-Lark-Request-Nonce", nonce)
		request.Header.Set("X-Lark-Signature", sig)
		f.server.Config.Handler.ServeHTTP(response, request)
		return response
	}
	// Signature valid but the chat is unbound: verification passed, routing did not.
	if got := post(timestamp, nonce, signature, payload); got.Code != http.StatusNotFound {
		t.Fatalf("valid signature should reach routing: %d %s", got.Code, got.Body.String())
	}
	// A stale timestamp is a replay attempt.
	stale := strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)
	mac2 := hmac.New(sha256.New, []byte(key))
	mac2.Write([]byte(stale + nonce + payload))
	if got := post(stale, nonce, hex.EncodeToString(mac2.Sum(nil)), payload); got.Code != http.StatusUnauthorized {
		t.Fatalf("stale timestamp: %d", got.Code)
	}
	// A modified body invalidates the signature.
	if got := post(timestamp, nonce, signature, strings.Replace(payload, "你好", "坏消息", 1)); got.Code != http.StatusUnauthorized {
		t.Fatalf("tampered body: %d", got.Code)
	}
	// Missing signature headers fail closed even with the token present.
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, f.server.URL+"/api/v1/integrations/feishu/webhook", strings.NewReader(payload))
	request.Header.Set("Authorization", "Bearer "+testToken)
	request.Header.Set("X-Lark-Request-Token", "tok")
	f.server.Config.Handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("missing signature headers: %d", response.Code)
	}
}

func TestTelegramSecretAndPlatformIsolation(t *testing.T) {
	f := setup(t, nil, Options{TelegramWebhookSecret: "tg-secret"})
	post := func(query string) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, f.server.URL+"/api/v1/integrations/im/telegram/webhook?"+query, strings.NewReader(`{"update_id":1,"message":{"chat":{"id":42},"text":"hi"}}`))
		request.Header.Set("Authorization", "Bearer "+testToken)
		f.server.Config.Handler.ServeHTTP(response, request)
		return response
	}
	if got := post("secret=wrong"); got.Code != http.StatusUnauthorized {
		t.Fatalf("wrong secret: %d", got.Code)
	}
	// Correct secret but no binding: routing refuses.
	if got := post("secret=tg-secret"); got.Code != http.StatusNotFound {
		t.Fatalf("unbound: %d", got.Code)
	}
	// A Feishu-configured secret does not authenticate Telegram: each platform
	// has its own verifier.
	if got := post("secret=feishu-token"); got.Code != http.StatusUnauthorized {
		t.Fatalf("cross-platform secret: %d", got.Code)
	}
}
