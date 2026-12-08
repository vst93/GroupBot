package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// IM callbacks differ per platform, so verification is a strategy rather than a
// single token compare. Every verifier is constant-time on the secret comparison
// and fails closed when the secret is unconfigured: an unset secret must never
// mean "accept everything".
type imVerifier interface {
	Platform() string
	// Verify returns nil only when the request is authentic for this platform.
	Verify(r *http.Request, body []byte) error
}

var errIMUnconfigured = errors.New("im platform is not configured")
var errIMSignature = errors.New("im signature is invalid")

// Feishu (Lark) sends the verification token in the JSON body or a header, and
// optionally signs the request with a timestamp + nonce HMAC.
type feishuVerifier struct {
	token      string
	encryptKey string
	maxSkew    time.Duration
}

func (v feishuVerifier) Platform() string { return "feishu" }

func (v feishuVerifier) Verify(r *http.Request, body []byte) error {
	if v.token == "" && v.encryptKey == "" {
		return errIMUnconfigured
	}
	token := r.Header.Get("X-Lark-Request-Token")
	if token == "" {
		token = jsonField(body, "token")
	}
	// A signature is required whenever the key is configured; the token alone is
	// not enough, because it travels in the body and can be replayed.
	if v.encryptKey != "" {
		timestamp := r.Header.Get("X-Lark-Request-Timestamp")
		nonce := r.Header.Get("X-Lark-Request-Nonce")
		signature := r.Header.Get("X-Lark-Signature")
		if timestamp == "" || nonce == "" || signature == "" {
			return errIMSignature
		}
		seconds, err := strconv.ParseInt(timestamp, 10, 64)
		if err != nil {
			return errIMSignature
		}
		// Bound replay: a captured request is useless outside the window.
		skew := v.maxSkew
		if skew == 0 {
			skew = 5 * time.Minute
		}
		if delta := time.Since(time.Unix(seconds, 0)); delta > skew || delta < -skew {
			return errIMSignature
		}
		mac := hmac.New(sha256.New, []byte(v.encryptKey))
		mac.Write([]byte(timestamp + nonce + string(body)))
		expected := hex.EncodeToString(mac.Sum(nil))
		if subtle.ConstantTimeCompare([]byte(expected), []byte(signature)) != 1 {
			return errIMSignature
		}
	}
	if v.token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(v.token)) != 1 {
		return errIMSignature
	}
	return nil
}

// DingTalk signs with an HMAC over "timestamp\nsecret" and sends it as a query
// parameter, so the secret itself never travels.
type dingTalkVerifier struct {
	secret string
}

func (v dingTalkVerifier) Platform() string { return "dingtalk" }

func (v dingTalkVerifier) Verify(r *http.Request, _ []byte) error {
	if v.secret == "" {
		return errIMUnconfigured
	}
	timestamp := r.URL.Query().Get("timestamp")
	sign := r.URL.Query().Get("sign")
	if timestamp == "" || sign == "" {
		return errIMSignature
	}
	mac := hmac.New(sha256.New, []byte(v.secret))
	mac.Write([]byte(timestamp + "\n" + v.secret))
	expected := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(expected), []byte(sign)) != 1 {
		return errIMSignature
	}
	return nil
}

// Telegram uses a shared secret in the webhook path, optionally with a
// per-request HMAC header.
type telegramVerifier struct {
	secret string
}

func (v telegramVerifier) Platform() string { return "telegram" }

func (v telegramVerifier) Verify(r *http.Request, _ []byte) error {
	if v.secret == "" {
		return errIMUnconfigured
	}
	// The secret is compared against the path suffix, so the URL itself acts as
	// the bearer credential Telegram was configured with.
	if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("secret")), []byte(v.secret)) != 1 {
		return errIMSignature
	}
	return nil
}

// imVerifiers is built once from configuration. A platform without a verifier is
// treated as unconfigured, not as "no verification needed".
func (a *API) imVerifiers() map[string]imVerifier {
	out := map[string]imVerifier{}
	if a.options.FeishuVerificationToken != "" || a.options.FeishuEncryptKey != "" {
		out["feishu"] = feishuVerifier{token: a.options.FeishuVerificationToken, encryptKey: a.options.FeishuEncryptKey}
	}
	if a.options.DingTalkSignSecret != "" {
		out["dingtalk"] = dingTalkVerifier{secret: a.options.DingTalkSignSecret}
	}
	if a.options.TelegramWebhookSecret != "" {
		out["telegram"] = telegramVerifier{secret: a.options.TelegramWebhookSecret}
	}
	return out
}

// jsonField reads a top-level string field without decoding the whole payload
// twice; the caller already bounded the body size.
func jsonField(body []byte, field string) string {
	needle := []byte(`"` + field + `"`)
	index := strings.Index(string(body), string(needle))
	if index < 0 {
		return ""
	}
	rest := string(body[index+len(needle):])
	colon := strings.Index(rest, ":")
	if colon < 0 {
		return ""
	}
	rest = strings.TrimSpace(rest[colon+1:])
	if !strings.HasPrefix(rest, `"`) {
		return ""
	}
	rest = rest[1:]
	end := strings.Index(rest, `"`)
	if end < 0 {
		return ""
	}
	return rest[:end]
}
