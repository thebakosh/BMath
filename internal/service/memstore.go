package service

import (
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// CredStore временно держит в памяти пароли только что созданных учеников,
// чтобы показать их на странице карточек (POST → redirect → GET).
// В базу пароли в открытом виде не попадают. После рестарта сервера данные теряются —
// тогда учитель просто сбрасывает пароли.
type CredStore struct {
	mu    sync.Mutex
	items map[string]credBatch
	ttl   time.Duration
}

type credBatch struct {
	adminID bson.ObjectID
	creds   []Credentials
	expires time.Time
}

func NewCredStore(ttl time.Duration) *CredStore {
	return &CredStore{items: make(map[string]credBatch), ttl: ttl}
}

// Put сохраняет пачку и возвращает её ключ.
func (s *CredStore) Put(adminID bson.ObjectID, creds []Credentials) string {
	key := randomString("abcdefghijklmnopqrstuvwxyz0123456789", 24)
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, b := range s.items { // заодно чистим просроченные
		if now.After(b.expires) {
			delete(s.items, k)
		}
	}
	s.items[key] = credBatch{adminID: adminID, creds: creds, expires: now.Add(s.ttl)}
	return key
}

// Get возвращает пачку, если она не истекла и принадлежит этому админу.
func (s *CredStore) Get(adminID bson.ObjectID, key string) ([]Credentials, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.items[key]
	if !ok || b.adminID != adminID || time.Now().After(b.expires) {
		return nil, false
	}
	return b.creds, true
}

// LoginGuard ограничивает число неудачных входов: не больше max за window
// с одного IP для одного логина. Защищает от подбора паролей.
type LoginGuard struct {
	mu     sync.Mutex
	fails  map[string][]time.Time
	max    int
	window time.Duration
}

func NewLoginGuard(max int, window time.Duration) *LoginGuard {
	return &LoginGuard{fails: make(map[string][]time.Time), max: max, window: window}
}

func (g *LoginGuard) recent(key string, now time.Time) []time.Time {
	ts := g.fails[key]
	i := 0
	for i < len(ts) && now.Sub(ts[i]) > g.window {
		i++
	}
	ts = ts[i:]
	if len(ts) == 0 {
		delete(g.fails, key)
	} else {
		g.fails[key] = ts
	}
	return ts
}

// Allowed сообщает, можно ли сейчас пробовать войти.
func (g *LoginGuard) Allowed(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.recent(key, time.Now())) < g.max
}

func (g *LoginGuard) Fail(key string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	g.fails[key] = append(g.recent(key, now), now)
}

func (g *LoginGuard) Reset(key string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.fails, key)
}
