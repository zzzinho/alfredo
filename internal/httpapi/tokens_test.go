package httpapi_test

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zzzinho/alfredo/internal/httpapi"
)

func TestTokenRequestLimit(t *testing.T) {
	const (
		devices = "/api/integrations/devices"
		limited = `{"ok":false,"message":"요청이 너무 많습니다. 1초 뒤 다시 시도해 주세요"}`
	)
	synctest.Test(t, func(t *testing.T) {
		h := newHandler(t, newFakeHome())
		cookie := login(t, h)
		_, one := issueToken(t, h, cookie)
		_, two := issueToken(t, h, cookie)
		steps := []struct {
			name     string
			wait     time.Duration
			token    string
			requests int
			allowed  int // 앞에서부터 이만큼만 통과해야 한다
		}{
			{"한꺼번에 60번까지 받고 61번째부터 막는다", 0, one, 62, 60},
			{"다른 토큰은 영향을 받지 않는다", 0, two, 1, 1},
			{"1초가 되기 전에는 계속 막는다", 999 * time.Millisecond, one, 1, 0},
			{"1초가 지나면 한 번 회복한다", time.Millisecond, one, 2, 1},
			{"막힌 요청은 회복을 늦추지 않는다", 3 * time.Second, one, 4, 3},
			{"오래 쉬어도 60번을 넘게 모이지 않는다", time.Hour, one, 61, 60},
		}
		for _, step := range steps {
			time.Sleep(step.wait)
			for i := range step.requests {
				w := do(h, "GET", devices, "", step.token)
				if i < step.allowed {
					if w.Code != 200 {
						t.Errorf("%s: %d번째 = %d %s", step.name, i+1, w.Code, w.Body)
					}
					continue
				}
				if w.Code != 429 || w.Body.String() != limited || w.Header().Get("Retry-After") != "1" {
					t.Errorf("%s: %d번째 = %d %s Retry-After=%q", step.name, i+1, w.Code, w.Body, w.Header().Get("Retry-After"))
				}
			}
		}
	})
}

func TestLimitedCommandsReachNeitherDeviceNorCommandLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := captureLogs(t)
		fake := newFakeHome()
		h := newHandler(t, fake)
		id, auth := issueToken(t, h, login(t, h))
		// 세 경로가 버킷 하나를 나눠 쓴다.
		for range 30 {
			do(h, "GET", "/api/integrations/devices", "", auth)
			do(h, "GET", "/api/integrations/state?device=1-1", "", auth)
		}
		logs.Reset()
		for range 1000 {
			do(h, "POST", "/api/integrations/command", `{"device":"1-1","action":"on"}`, auth)
		}
		time.Sleep(httpapi.FailureEvery)
		synctest.Wait()
		if len(fake.executed) != 0 {
			t.Errorf("기기가 명령 %d개를 받았다", len(fake.executed))
		}
		const attrs = `route="POST /api/integrations/command" peer=192.0.2.1`
		checkLogs(t, logs,
			"WARN 외부 도구 요청 제한 token=iPhone token_id="+id+" "+attrs,
			"WARN 외부 도구 요청 제한 repeated=999 within=1m0s token=iPhone token_id="+id+" "+attrs)
	})
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestTokenDeletedWhileBodyArrives(t *testing.T) {
	const line = `INFO 외부 도구 조작 token=iPhone token_id={id} device="거실 조명" device_id=`
	tests := []struct {
		name      string
		deleteOwn bool // 아니면 다른 토큰을 지운다
		status    int
		body      string
		executed  int
		log       string
	}{
		{"다른 토큰을 지우면 그대로 실행한다", false, 200, `{"ok":true,"message":"거실 조명 켰습니다"}`, 1,
			line + `1-1 action=on status=200 peer=192.0.2.1`},
		{"그 토큰을 지우면 틀린 토큰과 똑같이 거부하고 조작 로그 한 줄만 남긴다", true, 401, `{"ok":false,"message":"토큰이 올바르지 않습니다. 웹 UI에서 새 토큰을 만들어 주세요"}`, 0,
			line + `"" action=on status=401 peer=192.0.2.1`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			fake := newFakeHome()
			h := newHandler(t, fake)
			cookie := login(t, h)
			id, auth := issueToken(t, h, cookie)
			deleted, _ := issueToken(t, h, cookie)
			if tt.deleteOwn {
				deleted = id
			}
			deleteToken := readerFunc(func([]byte) (int, error) {
				if w := do(h, "DELETE", "/api/tokens/"+deleted, "", cookie); w.Code != 200 {
					t.Errorf("토큰 지우기 = %d %s", w.Code, w.Body)
				}
				logs.Reset()
				return 0, io.EOF
			})
			r := httptest.NewRequest("POST", "/api/integrations/command",
				io.MultiReader(strings.NewReader(`{"device":`), deleteToken, strings.NewReader(`"거실 조명","action":"on"}`)))
			r.Header.Set("Authorization", strings.TrimPrefix(auth, "Authorization: "))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			checkResponse(t, w, tt.status, tt.body)
			if len(fake.executed) != tt.executed {
				t.Errorf("기기가 받은 명령 = %q, 원하는 값 = %d개", fake.executed, tt.executed)
			}
			checkLogs(t, logs, strings.ReplaceAll(tt.log, "{id}", id))
		})
	}
}

func TestTokenHeaders(t *testing.T) {
	const good = "{token}"
	tests := []struct {
		name          string
		alfredo       []string // X-Alfredo-Token
		authorization string
		want          int
	}{
		{"X-Alfredo-Token 만 보내도 된다", []string{good}, "", 200},
		{"Authorization 만 보내도 된다", nil, "Bearer " + good, 200},
		{"X-Alfredo-Token 이 맞으면 Authorization 은 보지 않는다", []string{good}, "Bearer guess", 200},
		{"X-Alfredo-Token 이 틀리면 맞는 Authorization 도 소용없다", []string{"guess"}, "Bearer " + good, 401},
		{"빈 X-Alfredo-Token 도 보낸 것으로 본다", []string{""}, "Bearer " + good, 401},
		{"X-Alfredo-Token 을 여러 번 보내면 거부한다", []string{good, "guess"}, "", 401},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHandler(t, newFakeHome())
			_, auth := issueToken(t, h, login(t, h))
			fill := strings.NewReplacer(good, strings.TrimPrefix(auth, "Authorization: Bearer "))
			r := httptest.NewRequest("GET", "/api/integrations/devices", nil)
			for _, v := range tt.alfredo {
				r.Header.Add("X-Alfredo-Token", fill.Replace(v))
			}
			if tt.authorization != "" {
				r.Header.Set("Authorization", fill.Replace(tt.authorization))
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tt.want {
				t.Errorf("상태 코드 = %d, 원하는 값 = %d", w.Code, tt.want)
			}
		})
	}
}
