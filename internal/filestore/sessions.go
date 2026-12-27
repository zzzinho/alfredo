package filestore

import (
	"context"
	"crypto/sha256"
	"sync"
	"time"

	"github.com/zzzinho/alfredo/internal/httpapi"
)

// Sessions 는 메모리에만 두는 httpapi.Sessions 다. 앱을 다시 시작하면 모든 로그인이 풀린다.
type Sessions struct {
	mu      sync.Mutex
	expires map[[sha256.Size]byte]time.Time // 키는 세션 ID 의 해시
	changed chan struct{}
}

func NewSessions() *Sessions {
	return &Sessions{expires: map[[sha256.Size]byte]time.Time{}, changed: make(chan struct{})}
}

func (s *Sessions) Create(ctx context.Context) (id string, err error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id = httpapi.NewSecret()
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, at := range s.expires {
		if !now.Before(at) {
			delete(s.expires, key)
		}
	}
	s.expires[sha256.Sum256([]byte(id))] = now.Add(httpapi.SessionTTL)
	return id, nil
}

func (s *Sessions) Alive(ctx context.Context, id string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Now().Before(s.expires[sha256.Sum256([]byte(id))]), nil
}

func (s *Sessions) End(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	key := sha256.Sum256([]byte(id))
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.expires[key]; !ok {
		return nil
	}
	delete(s.expires, key)
	close(s.changed)
	s.changed = make(chan struct{})
	return nil
}

func (s *Sessions) Changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}
