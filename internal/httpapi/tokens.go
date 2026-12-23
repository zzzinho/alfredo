package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/zzzinho/alfredo/internal/jsonfile"
)

const (
	maxTokenName  = 50
	lastUsedEvery = time.Minute
)

type tokenInfo struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"` // 쓴 적이 없으면 null
}

type storedToken struct {
	tokenInfo
	SHA256 string `json:"sha256"`
}

type tokenFile struct {
	Tokens []storedToken `json:"tokens"`
}

type tokenStore struct {
	path string

	mu     sync.Mutex
	tokens []storedToken
}

func openTokenStore(path string) (*tokenStore, error) {
	if path == "" {
		return nil, errors.New("httpapi: 토큰 파일 경로가 비어 있습니다")
	}
	var f tokenFile
	if err := jsonfile.Load(path, &f); err != nil {
		return nil, fmt.Errorf("httpapi: 토큰 파일 읽기: %w", err)
	}
	return &tokenStore{path: path, tokens: f.Tokens}, nil
}

// replace 는 파일에 쓴 뒤에만 메모리를 바꾼다. mu 를 잡고 부른다.
func (s *tokenStore) replace(tokens []storedToken) error {
	if err := jsonfile.Save(s.path, tokenFile{tokens}); err != nil {
		return fmt.Errorf("토큰 저장: %w", err)
	}
	s.tokens = tokens
	return nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (s *tokenStore) authenticate(raw string) (tokenInfo, bool) {
	hash := []byte(hashToken(raw))
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.tokens, func(t storedToken) bool {
		return subtle.ConstantTimeCompare([]byte(t.SHA256), hash) == 1
	})
	if i < 0 {
		return tokenInfo{}, false
	}
	now := time.Now().UTC()
	if last := s.tokens[i].LastUsedAt; last == nil || now.Sub(*last) >= lastUsedEvery {
		s.tokens[i].LastUsedAt = &now
		// 사용 시각을 못 적었다고 명령을 막지는 않는다.
		if err := s.replace(s.tokens); err != nil {
			slog.Error("토큰 사용 시각을 저장하지 못했습니다", "err", err)
		}
	}
	return s.tokens[i].tokenInfo, true
}

func bearerToken(r *http.Request) string {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

func (s *server) listTokens(w http.ResponseWriter, _ *http.Request) error {
	s.tokens.mu.Lock()
	list := make([]tokenInfo, 0, len(s.tokens.tokens))
	for _, t := range s.tokens.tokens {
		list = append(list, t.tokenInfo)
	}
	s.tokens.mu.Unlock()
	return writeJSON(w, http.StatusOK, map[string]any{"tokens": list})
}

func (s *server) createToken(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || utf8.RuneCountInString(name) > maxTokenName {
		return &apiError{http.StatusBadRequest, fmt.Sprintf("토큰 이름은 1~%d자로 써 주세요", maxTokenName)}
	}
	raw := newSecret()
	t := storedToken{
		tokenInfo: tokenInfo{ID: rand.Text(), Name: name, CreatedAt: time.Now().UTC()},
		SHA256:    hashToken(raw),
	}
	s.tokens.mu.Lock()
	err := s.tokens.replace(append(slices.Clone(s.tokens.tokens), t))
	s.tokens.mu.Unlock()
	if err != nil {
		return err
	}
	logEvent(r, "연결 토큰 만들기", "token", logText(t.Name), "token_id", t.ID)
	return writeJSON(w, http.StatusCreated, map[string]any{
		"id": t.ID, "name": t.Name, "created_at": t.CreatedAt, "token": raw,
	})
}

func (s *server) deleteToken(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	s.tokens.mu.Lock()
	defer s.tokens.mu.Unlock()
	i := slices.IndexFunc(s.tokens.tokens, func(t storedToken) bool { return t.ID == id })
	if i < 0 {
		return &apiError{http.StatusNotFound, "토큰을 찾을 수 없습니다"}
	}
	t := s.tokens.tokens[i]
	if err := s.tokens.replace(slices.Delete(slices.Clone(s.tokens.tokens), i, i+1)); err != nil {
		return err
	}
	logEvent(r, "연결 토큰 지우기", "token", logText(t.Name), "token_id", t.ID)
	return writeOK(w)
}
