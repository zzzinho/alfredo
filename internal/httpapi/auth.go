package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

const (
	sessionCookie = "alfredo_session"
	sessionTTL    = 30 * 24 * time.Hour

	freeLoginFailures = 5
	loginDelay        = 5 * time.Second
	loginForgetAfter  = 10 * time.Minute
)

// newSecret 은 32바이트 난수를 URL 에 안전한 글자로 돌려준다.
func newSecret() string {
	b := make([]byte, 32)
	rand.Read(b) // 실패하면 돌아오지 않고 프로그램을 끝낸다
	return base64.RawURLEncoding.EncodeToString(b)
}

// sessionStore 는 세션을 context 로 갖는다. 로그아웃과 만료가 모두 취소라서 열린 SSE 가 같은 신호로 끝난다.
type sessionStore struct {
	mu   sync.Mutex
	byID map[[sha256.Size]byte]session
}

type session struct {
	ctx context.Context
	end context.CancelFunc
}

func newSessionStore() *sessionStore {
	return &sessionStore{byID: map[[sha256.Size]byte]session{}}
}

func (s *sessionStore) create() (id string) {
	id = newSecret()
	key := sha256.Sum256([]byte(id))
	ctx, cancel := context.WithTimeout(context.Background(), sessionTTL)
	s.mu.Lock()
	s.byID[key] = session{ctx, cancel}
	s.mu.Unlock()
	context.AfterFunc(ctx, func() {
		s.mu.Lock()
		delete(s.byID, key)
		s.mu.Unlock()
	})
	return id
}

// session 은 요청의 살아 있는 세션이다. 없으면 nil 이다.
func (s *server) session(r *http.Request) *session {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil
	}
	s.sessions.mu.Lock()
	defer s.sessions.mu.Unlock()
	sess, ok := s.sessions.byID[sha256.Sum256([]byte(c.Value))]
	if !ok || sess.ctx.Err() != nil {
		return nil
	}
	return &sess
}

// loginGate 는 비밀번호를 확인하고, 실패가 이어지는 주소를 늦춘다.
// 주소별로 세서 한 기기의 무차별 대입이 다른 기기의 로그인을 막지 못한다.
type loginGate struct {
	password [sha256.Size]byte

	mu       sync.Mutex
	failures map[string]loginFailures
}

type loginFailures struct {
	count int
	last  time.Time
}

func newLoginGate(password string) *loginGate {
	return &loginGate{password: sha256.Sum256([]byte(password)), failures: map[string]loginFailures{}}
}

// check 는 기다려야 하면 비밀번호를 보지 않고 남은 시간을 돌려준다.
func (g *loginGate) check(client, password string) (ok bool, wait time.Duration) {
	given := sha256.Sum256([]byte(password))
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	for c, f := range g.failures {
		if now.Sub(f.last) >= loginForgetAfter {
			delete(g.failures, c)
		}
	}
	f := g.failures[client]
	if f.count >= freeLoginFailures {
		if wait := loginDelay - now.Sub(f.last); wait > 0 {
			return false, wait
		}
	}
	if subtle.ConstantTimeCompare(given[:], g.password[:]) == 1 {
		delete(g.failures, client)
		return true, 0
	}
	g.failures[client] = loginFailures{f.count + 1, now}
	return false, 0
}

// clientKey 는 접속한 주소다. IPv6 는 한 기기가 마음대로 바꿀 수 있는 뒤 64비트를 뺀다.
func clientKey(r *http.Request) string {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	addr := ap.Addr().Unmap()
	if addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr.WithZone(""), 64).Masked().String()
}

func (s *server) login(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	ok, wait := s.logins.check(clientKey(r), body.Password)
	if wait > 0 {
		s.loginFailures.add(r, "reason", "실패가 이어져 확인하지 않음")
		seconds := strconv.Itoa(int((wait + time.Second - 1) / time.Second))
		w.Header().Set("Retry-After", seconds)
		return &apiError{http.StatusTooManyRequests, "로그인 실패가 이어졌습니다. " + seconds + "초 뒤 다시 시도해 주세요"}
	}
	if !ok {
		s.loginFailures.add(r, "reason", "비밀번호 틀림")
		return &apiError{http.StatusUnauthorized, "비밀번호가 올바르지 않습니다"}
	}
	logEvent(r, "웹 로그인 성공")
	s.setSessionCookie(w, s.sessions.create(), int(sessionTTL/time.Second))
	return writeOK(w)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) error {
	if sess := s.session(r); sess != nil {
		sess.end()
	}
	s.setSessionCookie(w, "", -1)
	return writeOK(w)
}

func (s *server) setSessionCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.secureCookie,
		SameSite: http.SameSiteLaxMode,
	})
}
