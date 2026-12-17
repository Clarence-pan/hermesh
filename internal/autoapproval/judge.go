package autoapproval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
)

// Question 是一道 Noul。分数就是「成立」的概率，没有单独的 confidence。
type Question struct {
	ID           string
	Instructions string
}

// Judge 是模型无关的一次调用。HTTP 适配器和测试替身都实现它。
type Judge interface {
	Ask(ctx context.Context, slot Slot, state string, questions []Question) (scores map[string]float64, model string, err error)
}

// HTTPJudge 按 provider 调用 TypeSafe、OpenRouter Decisions 或自托管 System One。
type HTTPJudge struct {
	Client *http.Client
}

func (h HTTPJudge) Ask(ctx context.Context, slot Slot, state string, questions []Question) (map[string]float64, string, error) {
	if slot.Refused {
		return nil, "", errors.New("slot refused")
	}
	body, url, err := requestOf(slot, state, questions)
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if key := keyFromEnv(slot.APIKeyEnv); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := httpClient(h.Client).Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err := classifyStatus(res.StatusCode, raw); err != nil {
		return nil, "", err
	}
	return parseAnswers(raw)
}

func requestOf(slot Slot, state string, questions []Question) ([]byte, string, error) {
	qs := map[string]any{}
	for _, q := range questions {
		qs[q.ID] = map[string]string{"type": "noul", "instructions": q.Instructions}
	}
	var stateVal any
	if json.Unmarshal([]byte(state), &stateVal) != nil || stateVal == nil {
		stateVal = state
	}
	payload := map[string]any{"model": slot.Model, "state": stateVal, "questions": qs}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, "", err
	}
	base := strings.TrimRight(slot.BaseURL, "/")
	switch slot.Provider {
	case "typesafe", "systemone":
		if base == "" {
			base = defaultBase("typesafe")
		}
		return body, base + "/v1/systemone", nil
	case "bailian":
		if base == "" {
			return nil, "", errors.New("bailian base_url is required")
		}
		return body, bailianEndpoint(base), nil
	case "openrouter":
		if base == "" {
			base = defaultBase("openrouter")
		}
		return body, base + "/decisions", nil
	default:
		return nil, "", fmt.Errorf("unknown judge provider %q", slot.Provider)
	}
}

func parseAnswers(raw []byte) (map[string]float64, string, error) {
	var parsed struct {
		Model   string                     `json:"model"`
		Answers map[string]json.RawMessage `json:"answers"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, "", fmt.Errorf("malformed judge response: %w", err)
	}
	if len(parsed.Answers) == 0 {
		return nil, "", errors.New("malformed judge response: no answers")
	}
	scores := map[string]float64{}
	for id, rawAns := range parsed.Answers {
		var ans struct {
			Type string   `json:"type"`
			Noul *float64 `json:"noul"`
		}
		if err := json.Unmarshal(rawAns, &ans); err != nil {
			return nil, "", fmt.Errorf("malformed answer %s: %w", id, err)
		}
		if ans.Type == "refusal" || ans.Noul == nil {
			scores[id] = math.NaN()
			continue
		}
		scores[id] = *ans.Noul
	}
	return scores, parsed.Model, nil
}

// AuthError 是 401，或正文看不出地区限制的 403。这一次不重试，也不换槽位。
type AuthError struct{ Status int }

func (e *AuthError) Error() string { return fmt.Sprintf("auth_failed: http %d", e.Status) }

// RegionError 是 HTTP 451，或正文写明地区/地理限制的 403。这一次不重试，但可以换下一个槽位。
type RegionError struct{ Status int }

func (e *RegionError) Error() string { return fmt.Sprintf("region_blocked: http %d", e.Status) }

// classifyStatus 把非 2xx 收成认证、地区限制或普通状态错误。2xx 返回 nil。
func classifyStatus(status int, body []byte) error {
	if status == http.StatusUnauthorized {
		return &AuthError{Status: status}
	}
	if status == http.StatusUnavailableForLegalReasons || (status == http.StatusForbidden && regionRestricted(body)) {
		return &RegionError{Status: status}
	}
	if status == http.StatusForbidden {
		return &AuthError{Status: status}
	}
	if status == http.StatusBadRequest {
		return &StatusError{Status: status, Context: contextLike(body)}
	}
	if status < 200 || status >= 300 {
		return &StatusError{Status: status}
	}
	return nil
}

// regionRestricted 只认地区不可用和地理限制，避免把普通 403 当成密钥错误以外的另一种失败。
func regionRestricted(body []byte) bool {
	s := strings.ToLower(string(body))
	return strings.Contains(s, "not available in your region") ||
		strings.Contains(s, "unavailable in your region") ||
		strings.Contains(s, "geo restriction")
}

// StatusError 是其它 HTTP 状态。Context 为真时不计入冷却。
type StatusError struct {
	Status  int
	Context bool
}

func (e *StatusError) Error() string {
	if e.Context {
		return fmt.Sprintf("context error: http %d", e.Status)
	}
	return fmt.Sprintf("http %d", e.Status)
}

func contextLike(body []byte) bool {
	s := strings.ToLower(string(body))
	return strings.Contains(s, "context") || strings.Contains(s, "too long") || strings.Contains(s, "token")
}

const bailianPath = "/compatible-mode/v1/systemone"

// bailianEndpoint 把工作空间地址收成一次 POST .../compatible-mode/v1/systemone。
// 已经带了 compatible-mode、或整段路径，都不再拼第二遍。
func bailianEndpoint(base string) string {
	base = strings.TrimRight(base, "/")
	switch {
	case strings.HasSuffix(base, bailianPath):
		return base
	case strings.HasSuffix(base, "/compatible-mode/v1"):
		return base + "/systemone"
	case strings.HasSuffix(base, "/compatible-mode"):
		return base + "/v1/systemone"
	case strings.HasSuffix(base, "/v1/systemone"):
		return strings.TrimSuffix(base, "/v1/systemone") + bailianPath
	default:
		return base + bailianPath
	}
}

// sharedHTTP 是审批和摘要共用的 keep-alive 客户端。空 Client 不再每次新建连接。
var sharedHTTP = newSharedHTTP()

func newSharedHTTP() *http.Client {
	tr := &http.Transport{}
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		tr = base.Clone()
	}
	tr.DisableKeepAlives = false
	tr.MaxIdleConnsPerHost = 8
	return &http.Client{Transport: tr}
}

func httpClient(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return sharedHTTP
}

func keyFromEnv(name string) string {
	if name == "" {
		return ""
	}
	return strings.TrimSpace(os.Getenv(name))
}
