package httpapi

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxTokenName = 50

	// 토큰마다 한꺼번에 60번까지 받고, 1초에 1번씩 회복한다.
	RequestBurst = 60
	RequestEvery = time.Second

	// Authorization 과 달리 게이트웨이가 같은 주소의 다른 서비스를 건드리지 않고 검사할 수 있다.
	tokenHeader = "X-Alfredo-Token"
)

// requestToken 은 tokenHeader 가 있으면 Authorization 을 보지 않는다. 게이트웨이가 검사한 값과 앱이 믿는 값이 같아야 한다.
func requestToken(r *http.Request) string {
	if values := r.Header.Values(tokenHeader); len(values) > 0 {
		return strings.Join(values, ",") // 여러 번 보내면 어느 토큰과도 맞지 않는다
	}
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

func (s *server) listTokens(w http.ResponseWriter, r *http.Request) error {
	list, err := s.tokens.List(r.Context())
	if err != nil {
		return err
	}
	body := map[string]any{"tokens": append([]Token{}, list...)} // 없으면 null 이 아니라 [] 다
	if s.signer != nil {
		body["public_url"] = "https://" + s.signer.host
	}
	return writeJSON(w, http.StatusOK, body)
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
	t := Token{ID: rand.Text(), Name: name, CreatedAt: time.Now().UTC()}
	raw := NewSecret()
	if s.signer != nil {
		var err error
		if raw, err = s.signer.sign(t.ID, t.CreatedAt); err != nil {
			return fmt.Errorf("토큰 서명: %w", err)
		}
	}
	if err := s.tokens.Create(r.Context(), t, raw); err != nil {
		return err
	}
	logEvent(r, "연결 토큰 만들기", "token", logText(t.Name), "token_id", t.ID)
	return writeJSON(w, http.StatusCreated, map[string]any{
		"id": t.ID, "name": t.Name, "created_at": t.CreatedAt, "token": raw,
	})
}

func (s *server) deleteToken(w http.ResponseWriter, r *http.Request) error {
	// 응답을 기다리지 않고 떠나도 지우기는 끝까지 한다.
	t, ok, err := s.tokens.Delete(context.WithoutCancel(r.Context()), r.PathValue("id"))
	if err != nil {
		return err
	}
	if !ok {
		return &apiError{http.StatusNotFound, "토큰을 찾을 수 없습니다"}
	}
	logEvent(r, "연결 토큰 지우기", "token", logText(t.Name), "token_id", t.ID)
	return writeOK(w)
}
