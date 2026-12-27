package httpapi_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zzzinho/alfredo/internal/filestore"
	"github.com/zzzinho/alfredo/internal/httpapi"
)

func TestAccess(t *testing.T) {
	type caller string
	const (
		anonymous caller = "인증 없음"
		session   caller = "세션"
		token     caller = "토큰"
	)
	anyone := []caller{anonymous, session, token}
	webUI := []caller{session}
	tool := []caller{token}

	tests := map[string]struct { // 키는 라우트 패턴이다
		target  string
		body    string
		success int
		allowed []caller
	}{
		"GET /healthz":                   {"/healthz", ``, 200, anyone},
		"GET /readyz":                    {"/readyz", ``, 200, anyone},
		"POST /api/login":                {"/api/login", `{"password":"` + testPassword + `"}`, 200, anyone},
		"POST /api/logout":               {"/api/logout", ``, 200, webUI},
		"GET /api/devices":               {"/api/devices", ``, 200, webUI},
		"GET /api/events":                {"/api/events", ``, 200, webUI},
		"POST /api/devices/{id}/command": {"/api/devices/1-1/command", `{"action":"on"}`, 200, webUI},
		"PATCH /api/devices/{id}":        {"/api/devices/1-1", `{"name":"침실 조명"}`, 200, webUI},
		"DELETE /api/nodes/{node_id}":    {"/api/nodes/1", ``, 200, webUI},
		"POST /api/commissions":          {"/api/commissions", `{"code":"34970112332"}`, 202, webUI},
		"GET /api/tokens":                {"/api/tokens", ``, 200, webUI},
		"POST /api/tokens":               {"/api/tokens", `{"name":"iPad"}`, 201, webUI},
		"DELETE /api/tokens/{id}":        {"/api/tokens/{id}", ``, 200, webUI},
		"GET /api/integrations/devices":  {"/api/integrations/devices", ``, 200, tool},
		"POST /api/integrations/command": {"/api/integrations/command", `{"device":"1-1","action":"on"}`, 200, tool},
		"GET /api/integrations/state":    {"/api/integrations/state?device=1-1", ``, 200, tool},
	}

	registered := httpapi.RoutePatterns()
	slices.Sort(registered)
	if listed := slices.Sorted(maps.Keys(tests)); !slices.Equal(listed, registered) {
		t.Fatalf("표와 등록된 경로가 다르다\n표: %q\n등록: %q", listed, registered)
	}

	for pattern, tt := range tests {
		for _, who := range anyone {
			t.Run(pattern+" "+string(who), func(t *testing.T) {
				fake := newFakeHome()
				close(fake.events) // SSE 가 snapshot 뒤에 끝난다
				h := newHandler(t, fake)
				cookie := login(t, h)
				id, auth := issueToken(t, h, cookie)
				headers := map[caller][]string{session: {cookie}, token: {auth}}[who]

				method, _, _ := strings.Cut(pattern, " ")
				w := do(h, method, strings.ReplaceAll(tt.target, "{id}", id), tt.body, headers...)

				want := http.StatusUnauthorized
				if slices.Contains(tt.allowed, who) {
					want = tt.success
				}
				if w.Code != want {
					t.Errorf("상태 코드 = %d, 원하는 값 = %d: %s", w.Code, want, w.Body)
				}
			})
		}
	}
}

func TestNewRejectsMissingSecrets(t *testing.T) {
	tests := []struct {
		name string
		cfg  httpapi.Config
	}{
		{"비밀번호가 없으면 거부한다", httpapi.Config{}},
		{"공개 주소가 있는데 서명 키가 없으면 거부한다", httpapi.Config{Password: testPassword, PublicURL: testPublicURL}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := httpapi.New(tt.cfg); err == nil {
				t.Error("서버가 만들어졌다")
			}
		})
	}
}

func TestLoginCookie(t *testing.T) {
	for name, secure := range map[string]bool{"HTTP 에서는 Secure 가 없다": false, "SecureCookie 면 Secure 를 붙인다": true} {
		t.Run(name, func(t *testing.T) {
			h, err := httpapi.New(httpapi.Config{Home: newFakeHome(), Password: testPassword, SecureCookie: secure,
				Sessions: filestore.NewSessions()})
			if err != nil {
				t.Fatal(err)
			}
			c := do(h, "POST", "/api/login", `{"password":"`+testPassword+`"}`).Result().Cookies()[0]
			if c.Name != "alfredo_session" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Secure != secure {
				t.Errorf("쿠키 = %s", c)
			}
		})
	}
}

func TestSessionLifetime(t *testing.T) {
	tests := []struct {
		name string
		act  func(h http.Handler, cookie string)
		want int
	}{
		{"30일이 되기 전에는 유지된다", func(http.Handler, string) { time.Sleep(30*24*time.Hour - time.Second) }, 200},
		{"30일이 지나면 만료된다", func(http.Handler, string) { time.Sleep(30 * 24 * time.Hour) }, 401},
		{"로그아웃하면 남겨 둔 쿠키도 못 쓴다", func(h http.Handler, c string) { do(h, "POST", "/api/logout", "", c) }, 401},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHandler(t, newFakeHome())
				cookie := login(t, h)
				tt.act(h, cookie)
				if w := do(h, "GET", "/api/devices", "", cookie); w.Code != tt.want {
					t.Errorf("상태 코드 = %d, 원하는 값 = %d", w.Code, tt.want)
				}
			})
		})
	}
}

func TestLoginThrottle(t *testing.T) {
	const attacker = "192.168.0.66:1000"
	tests := []struct {
		name     string
		failures int
		wait     time.Duration
		from     string
		password string
		want     int
	}{
		{"몇 번 틀려도 맞는 비밀번호는 바로 통과한다", 4, 0, attacker, testPassword, 200},
		{"틀린 비밀번호는 거부한다", 0, 0, attacker, "wrong", 401},
		{"다섯 번 틀리면 맞는 비밀번호도 기다리게 한다", 5, 0, attacker, testPassword, 429},
		{"5초 뒤에는 다시 확인한다", 5, 5 * time.Second, attacker, testPassword, 200},
		{"기다리는 동안의 시도는 대기를 늘리지 않는다", 500, 5 * time.Second, attacker, testPassword, 200},
		{"다른 주소의 실패는 로그인을 막지 않는다", 500, 0, "192.168.0.2:1000", testPassword, 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHandler(t, newFakeHome())
				try := func(from, password string) *httptest.ResponseRecorder {
					r := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"`+password+`"}`))
					r.RemoteAddr = from
					w := httptest.NewRecorder()
					h.ServeHTTP(w, r)
					return w
				}
				for range tt.failures {
					try(attacker, "wrong")
				}
				time.Sleep(tt.wait)
				if w := try(tt.from, tt.password); w.Code != tt.want {
					t.Errorf("상태 코드 = %d, 원하는 값 = %d", w.Code, tt.want)
				}
			})
		})
	}
}

func TestTokenLastUsedIsWrittenOncePerMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "tokens.json")
		h := newHandlerAt(t, newFakeHome(), path)
		_, auth := issueToken(t, h, login(t, h))
		start := time.Now()

		steps := []struct {
			name string
			at   time.Duration
			want time.Duration
		}{
			{"처음 쓰면 적는다", 0, 0},
			{"1분 안에 다시 쓰면 그대로다", 59 * time.Second, 0},
			{"1분이 지나 쓰면 새로 적는다", 60 * time.Second, 60 * time.Second},
		}
		for _, step := range steps {
			time.Sleep(time.Until(start.Add(step.at)))
			do(h, "GET", "/api/integrations/devices", "", auth)

			// 파일에서 다시 읽은 서버로 확인해 디스크에 남은 값을 본다.
			restarted := newHandlerAt(t, newFakeHome(), path)
			var list struct {
				Tokens []struct {
					LastUsedAt time.Time `json:"last_used_at"`
				}
			}
			decode(t, do(restarted, "GET", "/api/tokens", "", login(t, restarted)).Body, &list)
			if got := list.Tokens[0].LastUsedAt.Sub(start); got != step.want {
				t.Errorf("%s: 시작 뒤 %v, 원하는 값 = %v", step.name, got, step.want)
			}
		}
	})
}

func TestTokenLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	h := newHandlerAt(t, newFakeHome(), path)
	cookie := login(t, h)
	id, auth := issueToken(t, h, cookie)
	raw := strings.TrimPrefix(auth, "Authorization: Bearer ")

	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	list := do(h, "GET", "/api/tokens", "", cookie).Body.String()
	if !strings.Contains(list, `"name":"iPhone"`) || strings.Contains(list, raw) || strings.Contains(string(file), raw) {
		t.Errorf("원문은 발급 응답에만 있어야 한다\n목록: %s\n파일: %s", list, file)
	}

	restarted := newHandlerAt(t, newFakeHome(), path)
	if w := do(restarted, "GET", "/api/integrations/devices", "", auth); w.Code != 200 {
		t.Errorf("재시작 뒤 토큰 = %d", w.Code)
	}

	do(h, "DELETE", "/api/tokens/"+id, "", cookie)
	if w := do(h, "GET", "/api/integrations/devices", "", auth); w.Code != 401 {
		t.Errorf("지운 토큰 = %d", w.Code)
	}
	if w := do(h, "DELETE", "/api/tokens/"+id, "", cookie); w.Code != 404 {
		t.Errorf("없는 토큰 삭제 = %d", w.Code)
	}
	if w := do(h, "POST", "/api/tokens", `{"name":" "}`, cookie); w.Code != 400 {
		t.Errorf("이름 없는 토큰 = %d", w.Code)
	}
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestSecretsStayOutOfLogs(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	const code = "34970112332"
	fake := newFakeHome()
	fake.err = errors.New("dial failed for " + code)
	h := newHandler(t, fake)
	cookie := login(t, h)
	id, auth := issueToken(t, h, cookie)
	do(h, "POST", "/api/login", `{"password":"wrong-password"}`)
	do(h, "POST", "/api/commissions", `{"code":"`+code+`"}`, cookie)
	do(h, "GET", "/api/integrations/nope", "", auth)
	raw := strings.TrimPrefix(auth, "Authorization: Bearer ")
	do(h, "POST", "/api/integrations/command", `{"device":"`+raw+`","action":"`+raw+`"}`, auth)
	do(h, "GET", "/api/integrations/state?device="+raw, "", auth)
	do(h, "GET", "/api/integrations/devices", "", "Authorization: Bearer wrong-token", cookie)
	do(h, "DELETE", "/api/tokens/"+id, "", cookie)
	fake.err = nil
	do(h, "POST", "/api/commissions", `{"code":"`+code+`"}`, cookie)

	if !strings.Contains(logs.String(), "dial failed for ***") {
		t.Errorf("실패 원인이 로그에 없다: %s", &logs)
	}
	for _, secret := range []string{testPassword, "wrong-password", code, raw, sha256Hex(raw), "wrong-token", sha256Hex("wrong-token"), strings.TrimPrefix(cookie, "Cookie: alfredo_session=")} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("로그에 %q 가 남았다", secret)
		}
	}
}
