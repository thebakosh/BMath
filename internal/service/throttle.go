package service

import (
	"sync"
	"time"
)

// Throttle пропускает не больше одного события на ключ за interval.
// Хранится в памяти: для одного инстанса на Render этого достаточно.
type Throttle struct {
	mu       sync.Mutex
	last     map[string]time.Time
	interval time.Duration
	now      func() time.Time
}

func NewThrottle(interval time.Duration) *Throttle {
	return &Throttle{last: make(map[string]time.Time), interval: interval, now: time.Now}
}

// Allow возвращает true и запоминает время, если с прошлого раза прошло не меньше interval.
func (t *Throttle) Allow(key string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if prev, ok := t.last[key]; ok && now.Sub(prev) < t.interval {
		return false
	}
	t.last[key] = now
	if len(t.last) > 10000 { // не даём карте расти бесконечно
		for k, ts := range t.last {
			if now.Sub(ts) >= t.interval {
				delete(t.last, k)
			}
		}
	}
	return true
}
