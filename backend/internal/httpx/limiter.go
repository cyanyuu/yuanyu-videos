package httpx

import (
	"sync"
	"time"
)

type throttleEntry struct {
	count int
	until time.Time
}

type Limiter struct {
	mu        sync.Mutex
	throttles map[string]throttleEntry
}

// Limited 记录当前请求并判断是否超出时间窗内的配额。
func (a *Limiter) Limited(key string, maxCount int, window time.Duration) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.throttles == nil {
		a.throttles = make(map[string]throttleEntry)
	}
	now := time.Now()
	if len(a.throttles) > 10000 {
		for k, v := range a.throttles {
			if now.After(v.until) {
				delete(a.throttles, k)
			}
		}
		if len(a.throttles) > 10000 {
			return true
		}
	}
	v := a.throttles[key]
	if now.After(v.until) {
		v = throttleEntry{until: now.Add(window)}
	}
	v.count++
	a.throttles[key] = v
	return v.count > maxCount
}
