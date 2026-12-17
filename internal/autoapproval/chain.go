package autoapproval

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"time"
)

// Chain 在一条 primary + fallback 上做重试、退避和冷却。
type Chain struct {
	Slots  []Slot
	Judge  Judge
	Health *Health
	Log    *slog.Logger
	// Now 和 Sleep 只给测试替换。
	Now   func() time.Time
	Sleep func(context.Context, time.Duration) error
}

// Health 记录每个槽位连续失败的审批次数。同一次审批里的重试只算一次。
type Health struct {
	fails map[string]int
	until map[string]time.Time
}

func NewHealth() *Health {
	return &Health{fails: map[string]int{}, until: map[string]time.Time{}}
}

func (h *Health) cooling(id string, now time.Time) bool {
	if h == nil {
		return false
	}
	u, ok := h.until[id]
	return ok && now.Before(u)
}

func (h *Health) success(id string) {
	if h == nil {
		return
	}
	delete(h.fails, id)
	delete(h.until, id)
}

func (h *Health) failure(id string, threshold int, cool time.Duration, now time.Time, count bool) {
	if h == nil || !count {
		return
	}
	h.fails[id]++
	if threshold > 0 && h.fails[id] >= threshold {
		h.until[id] = now.Add(cool)
		h.fails[id] = 0
	}
}

type CallResult struct {
	Scores        map[string]float64
	Model         string
	Slot          Slot
	Latency       time.Duration
	AuthFailed    bool
	RegionBlocked bool
}

// Call 在总预算内依次试槽位。全部失败返回错误，调用方问人。
func (c *Chain) Call(ctx context.Context, cfg Config, state string, questions []Question) (CallResult, error) {
	if c.Judge == nil {
		return CallResult{}, errors.New("no judge")
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	sleep := sleepCtx
	if c.Sleep != nil {
		sleep = c.Sleep
	}
	deadline := now().Add(cfg.Budget)
	var last error
	for i, slot := range c.Slots {
		if slot.Refused || slot.Model == "" {
			continue
		}
		id := slotID(i, slot)
		if c.Health.cooling(id, now()) {
			continue
		}
		scores, model, err := c.trySlot(ctx, cfg, slot, state, questions, deadline, now, sleep)
		if err == nil {
			c.Health.success(id)
			return CallResult{Scores: scores, Model: model, Slot: slot, Latency: now().Sub(deadline.Add(-cfg.Budget))}, nil
		}
		var auth *AuthError
		if errors.As(err, &auth) {
			if c.Log != nil {
				c.Log.Warn("auth_failed", "provider", slot.Provider, "model", slot.Model)
			}
			return CallResult{AuthFailed: true, Slot: slot}, err
		}
		var region *RegionError
		if errors.As(err, &region) {
			// 这一次不再打同一个被地区拦住的槽位，换链上的下一个。
			if c.Log != nil {
				c.Log.Warn("region_blocked", "provider", slot.Provider, "model", slot.Model, "status", region.Status)
			}
			c.Health.failure(id, cfg.FailoverThreshold, cfg.FailoverCooldown, now(), true)
			last = err
			if now().After(deadline) {
				break
			}
			continue
		}
		var st *StatusError
		count := true
		if errors.As(err, &st) && st.Context {
			count = false
		}
		c.Health.failure(id, cfg.FailoverThreshold, cfg.FailoverCooldown, now(), count)
		last = err
		if now().After(deadline) {
			break
		}
	}
	if last == nil {
		last = errors.New("no judge slot available")
	}
	var region *RegionError
	return CallResult{RegionBlocked: errors.As(last, &region)}, last
}

func (c *Chain) trySlot(ctx context.Context, cfg Config, slot Slot, state string, questions []Question, deadline time.Time, now func() time.Time, sleep func(context.Context, time.Duration) error) (map[string]float64, string, error) {
	attempts := cfg.MaxRetries + 1
	if attempts < 1 {
		attempts = 1
	}
	var last error
	for n := 0; n < attempts; n++ {
		if n > 0 {
			wait := backoff(cfg.Backoff, n-1)
			if err := sleep(ctx, wait); err != nil {
				return nil, "", err
			}
		}
		remain := deadline.Sub(now())
		if remain <= 0 {
			return nil, "", context.DeadlineExceeded
		}
		limit := cfg.AttemptTimeout
		if limit <= 0 || remain < limit {
			limit = remain
		}
		actx, cancel := context.WithTimeout(ctx, limit)
		scores, model, err := c.Judge.Ask(actx, slot, state, questions)
		cancel()
		if err == nil {
			if model == "" {
				model = slot.Model
			}
			return scores, model, nil
		}
		last = err
		var auth *AuthError
		if errors.As(err, &auth) {
			return nil, "", err
		}
		var region *RegionError
		if errors.As(err, &region) {
			return nil, "", err
		}
		var st *StatusError
		if errors.As(err, &st) && st.Status == 400 {
			return nil, "", err
		}
		if !retryable(err) && !errors.Is(err, context.DeadlineExceeded) {
			// 畸形响应也重试，算传输失败的一种。
		}
	}
	return nil, "", last
}

func backoff(steps []time.Duration, i int) time.Duration {
	if len(steps) == 0 {
		return 0
	}
	if i >= len(steps) {
		return steps[len(steps)-1]
	}
	return steps[i]
}

func retryable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	var st *StatusError
	if errors.As(err, &st) {
		return st.Status == 429 || st.Status >= 500
	}
	// 畸形 JSON、连接错误都换一次再试。
	return true
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func slotID(i int, s Slot) string {
	return s.Provider + "|" + s.BaseURL + "|" + s.Model + "|" + itoa(i)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [16]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
