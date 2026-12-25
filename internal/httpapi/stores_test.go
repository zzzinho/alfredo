package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zzzinho/alfredo/internal/filestore"
	"github.com/zzzinho/alfredo/internal/home"
	"github.com/zzzinho/alfredo/internal/httpapi"
)

// flakyStores 는 fail 로 고른 메서드 하나만 물어볼 수 없는 저장소다.
type flakyStores struct {
	httpapi.Tokens
	httpapi.Sessions
	mute bool // Changed 가 닫히지 않는다. 서버를 만들기 전에 정한다

	mu         sync.Mutex
	down       string
	asked      int
	afterAlive func() // 다음 Alive 직후에 한 번 부른다
}

// fail 은 빈 문자열이면 모두 되살린다.
func (f *flakyStores) fail(method string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = method
}

func (f *flakyStores) onNextAlive(do func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.afterAlive = do
}

func newFlakyStores(t *testing.T) *flakyStores {
	t.Helper()
	tokens, err := filestore.OpenTokens(filepath.Join(t.TempDir(), "tokens.json"))
	if err != nil {
		t.Fatal(err)
	}
	return &flakyStores{Tokens: tokens, Sessions: filestore.NewSessions()}
}

func (f *flakyStores) handler(t *testing.T, h httpapi.Home) http.Handler {
	t.Helper()
	return newHandlerWith(t, h, flakyTokens{f}, flakySessions{f})
}

// ask 의 오류는 물어볼 때마다 글자가 다르다. 실제 연결 오류에는 매번 바뀌는 포트가 있다.
func (f *flakyStores) ask(method string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked++
	if f.down == method {
		return fmt.Errorf("%w: dial %d", home.ErrStoreDown, f.asked)
	}
	return nil
}

type flakyTokens struct{ f *flakyStores }

func (s flakyTokens) Use(ctx context.Context, raw string) (httpapi.Token, time.Duration, bool, error) {
	if err := s.f.ask("Use"); err != nil {
		return httpapi.Token{}, 0, false, err
	}
	return s.f.Tokens.Use(ctx, raw)
}

func (s flakyTokens) Exists(ctx context.Context, id string) (bool, error) {
	if err := s.f.ask("Exists"); err != nil {
		return false, err
	}
	return s.f.Tokens.Exists(ctx, id)
}

func (s flakyTokens) List(ctx context.Context) ([]httpapi.Token, error) {
	if err := s.f.ask("List"); err != nil {
		return nil, err
	}
	return s.f.Tokens.List(ctx)
}

func (s flakyTokens) Create(ctx context.Context, t httpapi.Token, raw string) error {
	if err := s.f.ask("Tokens.Create"); err != nil {
		return err
	}
	return s.f.Tokens.Create(ctx, t, raw)
}

func (s flakyTokens) Delete(ctx context.Context, id string) (httpapi.Token, bool, error) {
	if err := s.f.ask("Delete"); err != nil {
		return httpapi.Token{}, false, err
	}
	return s.f.Tokens.Delete(ctx, id)
}

type flakySessions struct{ f *flakyStores }

func (s flakySessions) Create(ctx context.Context) (string, error) {
	if err := s.f.ask("Sessions.Create"); err != nil {
		return "", err
	}
	return s.f.Sessions.Create(ctx)
}

func (s flakySessions) Alive(ctx context.Context, id string) (bool, error) {
	if err := s.f.ask("Alive"); err != nil {
		return false, err
	}
	alive, err := s.f.Sessions.Alive(ctx, id)
	s.f.mu.Lock()
	hook := s.f.afterAlive
	s.f.afterAlive = nil
	s.f.mu.Unlock()
	if hook != nil {
		hook()
	}
	return alive, err
}

func (s flakySessions) End(ctx context.Context, id string) error {
	if err := s.f.ask("End"); err != nil {
		return err
	}
	return s.f.Sessions.End(ctx, id)
}

func (s flakySessions) Changed() <-chan struct{} {
	if s.f.mute {
		return nil
	}
	return s.f.Sessions.Changed()
}

func TestStoreDown(t *testing.T) {
	const command = "/api/integrations/command"
	stored := `{"ok":false,"message":"` + home.ErrStoreDown.Error() + `"}`
	failed := func(route string) string {
		return `ERROR 저장소 연결 실패 route="` + route + `" err="` + home.ErrStoreDown.Error() + `: dial {n}" peer=192.0.2.1`
	}
	tests := []struct {
		name, down           string // down 은 물어볼 수 없는 메서드
		method, target, body string
		logs                 []string
	}{
		{"토큰을 확인할 수 없으면 틀린 토큰으로 치지 않는다", "Use", "GET", "/api/integrations/devices", "",
			[]string{failed("GET /api/integrations/devices")}},
		{"본문을 받은 뒤 토큰을 다시 확인할 수 없으면 실행하지 않는다", "Exists", "POST", command, `{"device":"1-1","action":"on"}`,
			[]string{`INFO 외부 도구 조작 token=iPhone token_id={id} device=1-1 device_id="" action=on status=503 peer=192.0.2.1`, failed("POST " + command)}},
		{"세션을 확인할 수 없으면 로그아웃된 것으로 치지 않는다", "Alive", "GET", "/api/devices", "",
			[]string{failed("GET /api/devices")}},
		{"실시간 연결도 세션을 확인할 수 없으면 열지 않는다", "Alive", "GET", "/api/events", "",
			[]string{failed("GET /api/events")}},
		{"세션을 만들지 못하면 로그인 성공으로 답하지 않는다", "Sessions.Create", "POST", "/api/login", `{"password":"` + testPassword + `"}`,
			[]string{failed("POST /api/login")}},
		{"세션을 끝내지 못하면 로그아웃 성공으로 답하지 않는다", "End", "POST", "/api/logout", "",
			[]string{failed("POST /api/logout")}},
		{"토큰 목록", "List", "GET", "/api/tokens", "", []string{failed("GET /api/tokens")}},
		{"토큰 만들기", "Tokens.Create", "POST", "/api/tokens", `{"name":"iPad"}`, []string{failed("POST /api/tokens")}},
		{"토큰 지우기", "Delete", "DELETE", "/api/tokens/{id}", "", []string{failed("DELETE /api/tokens/{id}")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			stores, fake := newFlakyStores(t), newFakeHome()
			h := stores.handler(t, fake)
			cookie := login(t, h)
			id, auth := issueToken(t, h, cookie)
			logs.Reset()

			stores.fail(tt.down)
			w := do(h, tt.method, strings.ReplaceAll(tt.target, "{id}", id), tt.body, cookie, auth)
			checkResponse(t, w, 503, stored)
			if c := w.Header().Get("Set-Cookie"); c != "" {
				t.Errorf("실패했는데 쿠키를 바꿨다: %s", c)
			}
			if len(fake.executed) != 0 {
				t.Errorf("기기가 명령을 받았다: %q", fake.executed)
			}
			var want []string
			for _, line := range tt.logs {
				line = strings.Replace(line, "token_id={id}", "token_id="+id, 1)
				want = append(want, strings.Replace(line, "{n}", fmt.Sprint(stores.asked), 1))
			}
			checkLogs(t, logs, want...)
		})
	}
}

// 인증 없는 요청이 저장소에 일을 시키지 못하게 한다.
func TestRequestsThatNeverAskTheStore(t *testing.T) {
	tests := []struct {
		name, method, target, body string
		want                       int
	}{
		{"쿠키가 없는 요청", "GET", "/api/devices", "", 401},
		{"토큰이 없는 요청", "GET", "/api/integrations/devices", "", 401},
		{"틀린 비밀번호", "POST", "/api/login", `{"password":"guess"}`, 401},
		{"상태 확인", "GET", "/healthz", "", 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stores := newFlakyStores(t)
			w := do(stores.handler(t, newFakeHome()), tt.method, tt.target, tt.body)
			if w.Code != tt.want || stores.asked != 0 {
				t.Errorf("상태 코드 = %d, 원하는 값 = %d. 저장소에 물어본 횟수 = %d", w.Code, tt.want, stores.asked)
			}
		})
	}
}

func TestStoreDownLogGroupsRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := captureLogs(t)
		stores := newFlakyStores(t)
		h := stores.handler(t, newFakeHome())
		cookie := login(t, h)
		logs.Reset()
		stores.fail("Alive")
		stores.asked = 0
		for range 1000 {
			do(h, "GET", "/api/devices", "", cookie)
		}
		time.Sleep(httpapi.FailureEvery)
		synctest.Wait()
		const text = `route="GET /api/devices" err="저장소에 연결할 수 없습니다. 잠시 뒤 다시 시도해 주세요: dial `
		checkLogs(t, logs,
			`ERROR 저장소 연결 실패 `+text+`1" peer=192.0.2.1`,
			`ERROR 저장소 연결 실패 repeated=999 within=1m0s `+text+`1000" peer=192.0.2.1`)
	})
}

// 떠난 브라우저의 로그아웃과 토큰 지우기가 도중에 버려지면 끊었다고 믿은 접근이 남는다.
func TestRevocationSurvivesDisconnect(t *testing.T) {
	tests := []struct {
		name, method, target string
		stillWorks           func(h http.Handler, cookie, auth string) bool
	}{
		{"로그아웃", "POST", "/api/logout", func(h http.Handler, cookie, _ string) bool {
			return do(h, "GET", "/api/devices", "", cookie).Code == 200
		}},
		{"토큰 지우기", "DELETE", "/api/tokens/{id}", func(h http.Handler, _, auth string) bool {
			return do(h, "GET", "/api/integrations/devices", "", auth).Code == 200
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stores := newFlakyStores(t)
			h := stores.handler(t, newFakeHome())
			cookie := login(t, h)
			id, auth := issueToken(t, h, cookie)
			ctx, leave := context.WithCancel(t.Context())
			stores.onNextAlive(leave)
			doContext(ctx, h, tt.method, strings.ReplaceAll(tt.target, "{id}", id), "", cookie)
			if tt.stillWorks(h, cookie, auth) {
				t.Error("요청한 쪽이 떠나자 끊지 않았다")
			}
		})
	}
}
