// Package filestore 는 앱이 하나일 때 쓰는 저장소다. JSON 파일과 메모리에 둔다.
package filestore

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/zzzinho/alfredo/internal/httpapi"
	"github.com/zzzinho/alfredo/internal/jsonfile"
)

const lastUsedEvery = time.Minute

// Tokens 는 토큰을 파일에, 요청 제한을 메모리에 두는 httpapi.Tokens 다.
type Tokens struct {
	path string

	mu     sync.Mutex
	tokens []storedToken
}

type storedToken struct {
	httpapi.Token
	SHA256 string `json:"sha256"`

	restedAt time.Time // 요청 제한이 다 회복되는 때. 토큰과 함께 사라지도록 여기 둔다
}

type tokenFile struct {
	Tokens []storedToken `json:"tokens"`
}

func OpenTokens(path string) (*Tokens, error) {
	if path == "" {
		return nil, errors.New("filestore: 토큰 파일 경로가 비어 있습니다")
	}
	var f tokenFile
	if err := jsonfile.Load(path, &f); err != nil {
		return nil, fmt.Errorf("filestore: 토큰 파일 읽기: %w", err)
	}
	return &Tokens{path: path, tokens: f.Tokens}, nil
}

func (s *Tokens) Use(ctx context.Context, raw string) (t httpapi.Token, wait time.Duration, ok bool, err error) {
	if err := ctx.Err(); err != nil {
		return httpapi.Token{}, 0, false, err
	}
	hash := []byte(hashToken(raw))
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.tokens, func(t storedToken) bool {
		return subtle.ConstantTimeCompare([]byte(t.SHA256), hash) == 1
	})
	if i < 0 {
		return httpapi.Token{}, 0, false, nil
	}
	now := time.Now().UTC()
	if wait := s.tokens[i].take(now); wait > 0 {
		return s.tokens[i].Token, wait, true, nil
	}
	if last := s.tokens[i].LastUsedAt; last == nil || now.Sub(*last) >= lastUsedEvery {
		s.tokens[i].LastUsedAt = &now
		// 사용 시각을 못 적었다고 명령을 막지는 않는다.
		if err := s.replace(s.tokens); err != nil {
			slog.Error("토큰 사용 시각을 저장하지 못했습니다", "err", err)
		}
	}
	return s.tokens[i].Token, 0, true, nil
}

func (s *Tokens) Exists(ctx context.Context, id string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.index(id) >= 0, nil
}

func (s *Tokens) List(ctx context.Context) ([]httpapi.Token, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []httpapi.Token
	for _, t := range s.tokens {
		list = append(list, t.Token)
	}
	return list, nil
}

func (s *Tokens) Create(ctx context.Context, t httpapi.Token, raw string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.replace(append(slices.Clone(s.tokens), storedToken{Token: t, SHA256: hashToken(raw)}))
}

func (s *Tokens) Delete(ctx context.Context, id string) (t httpapi.Token, ok bool, err error) {
	if err := ctx.Err(); err != nil {
		return httpapi.Token{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return httpapi.Token{}, false, nil
	}
	t = s.tokens[i].Token
	if err := s.replace(slices.Delete(slices.Clone(s.tokens), i, i+1)); err != nil {
		return httpapi.Token{}, false, err
	}
	return t, true, nil
}

// index 는 없으면 -1 이다. mu 를 잡고 부른다.
func (s *Tokens) index(id string) int {
	return slices.IndexFunc(s.tokens, func(t storedToken) bool { return t.ID == id })
}

// replace 는 파일에 쓴 뒤에만 메모리를 바꾼다. mu 를 잡고 부른다.
func (s *Tokens) replace(tokens []storedToken) error {
	if err := jsonfile.Save(s.path, tokenFile{tokens}); err != nil {
		return fmt.Errorf("토큰 저장: %w", err)
	}
	s.tokens = tokens
	return nil
}

// take 는 요청 한 번을 쓴다. 넘쳤으면 쓰지 않고 기다릴 시간을 돌려준다.
func (t *storedToken) take(now time.Time) (wait time.Duration) {
	next := t.restedAt
	if next.Before(now) {
		next = now
	}
	next = next.Add(httpapi.RequestEvery)
	if wait := next.Sub(now) - httpapi.RequestBurst*httpapi.RequestEvery; wait > 0 {
		return wait
	}
	t.restedAt = next
	return 0
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
