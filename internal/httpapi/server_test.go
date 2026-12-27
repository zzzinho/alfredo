package httpapi_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
	"github.com/zzzinho/alfredo/internal/httpapi"
)

func TestHomeErrors(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		status  int
		message string
	}{
		{"값이 틀리면 이유를 그대로 보여 준다", fmt.Errorf("%w: 밝기는 1~100 입니다", home.ErrInvalid), 400, "값이 올바르지 않습니다: 밝기는 1~100 입니다"},
		{"없는 기기", home.ErrNotFound, 404, home.ErrNotFound.Error()},
		{"겹치는 이름", home.ErrNameTaken, 409, home.ErrNameTaken.Error()},
		{"할 수 없는 조작", home.ErrUnsupported, 422, home.ErrUnsupported.Error()},
		{"거부한 기기의 내부 원문은 숨긴다", fmt.Errorf("%w: cluster status 0x87", home.ErrRejected), 502, home.ErrRejected.Error()},
		{"꺼진 기기", home.ErrOffline, 503, home.ErrOffline.Error()},
		{"끊긴 컨트롤러", home.ErrControllerDown, 503, home.ErrControllerDown.Error()},
		{"늦은 기기", home.ErrTimeout, 504, home.ErrTimeout.Error()},
		{"모르는 오류의 원문은 숨긴다", errors.New("open /data/x: permission denied"), 500, "서버에서 문제가 생겼습니다. 잠시 뒤 다시 시도해 주세요"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeHome()
			fake.err = tt.err
			h := newHandler(t, fake)
			w := do(h, "POST", "/api/devices/1-1/command", `{"action":"on"}`, login(t, h))
			checkResponse(t, w, tt.status, `{"ok":false,"message":"`+tt.message+`"}`)
		})
	}
}

func TestRejectedRequests(t *testing.T) {
	const command = "/api/devices/1-1/command"
	tests := []struct {
		name, method, target, body, header string
		status                             int
		message                            string
	}{
		{"없는 API 경로", "GET", "/api/nope", "", "", 404, "없는 API 경로입니다"},
		{"이름을 바꾸기 전의 외부 도구 경로", "POST", "/api/shortcuts/command", `{"device":"1-1","action":"on"}`, "", 404, "없는 API 경로입니다"},
		{"받지 않는 메서드", "PUT", "/api/devices", "", "", 405, "이 경로에서 받지 않는 메서드입니다"},
		{"정적 경로에 POST", "POST", "/", "", "", 405, "이 경로에서 받지 않는 메서드입니다"},
		{"없는 정적 파일", "GET", "/nope.js", "", "", 404, "없는 페이지입니다"},
		{"폴더 목록은 보여 주지 않는다", "GET", "/css/", "", "", 404, "없는 페이지입니다"},
		{"JSON 이 아닌 본문", "POST", command, `action=on`, "", 400, "요청 형식이 올바르지 않습니다"},
		{"JSON 뒤에 붙은 글자", "POST", command, `{"action":"on"} x`, "", 400, "요청 형식이 올바르지 않습니다"},
		{"64KB 를 넘는 본문", "POST", command, `{"action":"` + strings.Repeat("a", 64<<10) + `"}`, "", 413, "요청이 너무 큽니다"},
		{"숫자가 아닌 노드", "DELETE", "/api/nodes/abc", "", "", 400, "node_id 는 숫자여야 합니다"},
		{"빈 페어링 코드", "POST", "/api/commissions", `{}`, "", 400, "페어링 코드를 넣어 주세요"},
		{"다른 출처의 요청", "POST", command, `{"action":"on"}`, "Origin: http://evil.example", 403, "다른 사이트에서 보낸 요청은 받지 않습니다"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHandler(t, newFakeHome())
			w := do(h, tt.method, tt.target, tt.body, login(t, h), tt.header)
			checkResponse(t, w, tt.status, `{"ok":false,"message":"`+tt.message+`"}`)
		})
	}
}

func TestStaticFiles(t *testing.T) {
	tests := []struct{ name, target, contentType, cacheControl string }{
		{"첫 화면은 열 때마다 새로 확인한다", "/", "text/html; charset=utf-8", "no-cache"},
		{"iPhone 단축어 파일은 내려받게 한다", "/alfredo.shortcut", "application/octet-stream", "no-cache"},
		{"켜기 단축어 파일은 내려받게 한다", "/alfredo-on.shortcut", "application/octet-stream", "no-cache"},
		{"끄기 단축어 파일은 내려받게 한다", "/alfredo-off.shortcut", "application/octet-stream", "no-cache"},
		{"글꼴은 한 번만 받는다", "/font.woff2", "font/woff2", "public, max-age=31536000, immutable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(newHandler(t, newFakeHome()), "GET", tt.target, "")
			csp := w.Header().Get("Content-Security-Policy")
			if w.Code != 200 || w.Header().Get("Content-Type") != tt.contentType ||
				w.Header().Get("Cache-Control") != tt.cacheControl ||
				w.Header().Get("X-Content-Type-Options") != "nosniff" ||
				!strings.Contains(csp, "default-src 'self'") || strings.Contains(csp, "unsafe-inline") {
				t.Errorf("응답 = %d %v", w.Code, w.Header())
			}
		})
	}
}

func TestDeviceRequests(t *testing.T) {
	fake := newFakeHome()
	h := newHandler(t, fake)
	cookie := login(t, h)

	checkResponse(t, do(h, "POST", "/api/devices/1-1/command", `{"action":"set_brightness","value":40}`, cookie), 200, `{"ok":true}`)
	if want := `1-1 {"action":"set_brightness","value":40}`; len(fake.executed) != 1 || fake.executed[0] != want {
		t.Errorf("기기가 받은 명령 = %q, 원하는 값 = %q", fake.executed, want)
	}
	var renamed home.Device
	decode(t, do(h, "PATCH", "/api/devices/1-1", `{"name":"침실 조명"}`, cookie).Body, &renamed)
	if renamed.ID != "1-1" || renamed.Name != "침실 조명" {
		t.Errorf("바꾼 기기 = %+v", renamed)
	}
	var snap home.Snapshot
	decode(t, do(h, "GET", "/api/devices", "", cookie).Body, &snap)
	if len(snap.Devices) != 2 || !snap.Controller.Connected {
		t.Errorf("스냅샷 = %+v", snap)
	}
}

func TestCommandTimeout(t *testing.T) {
	tests := []struct {
		name, target, body string
		want               time.Duration
	}{
		{"웹 UI 는 10초", "/api/devices/1-1/command", `{"action":"on"}`, 10 * time.Second},
		{"외부 도구는 5초", "/api/integrations/command", `{"device":"1-1","action":"on"}`, 5 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fake := newFakeHome()
				fake.execute = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
				h := newHandler(t, fake)
				cookie := login(t, h)
				_, auth := issueToken(t, h, cookie)

				start := time.Now()
				w := do(h, "POST", tt.target, tt.body, cookie, auth)
				checkResponse(t, w, 504, `{"ok":false,"message":"`+home.ErrTimeout.Error()+`"}`)
				if got := time.Since(start); got != tt.want {
					t.Errorf("걸린 시간 = %v, 원하는 값 = %v", got, tt.want)
				}
			})
		})
	}
}

// 등록을 시작하지 못한 이유는 home 의 문장 그대로, 입력한 코드만 가리고 보여 준다.
func TestCommissionResponses(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		status int
		body   string
	}{
		{"시작한 작업", nil, 202, `{"id":"c1","status":"running","message":"","started_at":"0001-01-01T00:00:00Z"}`},
		{"등록할 수 없는 기기", refused("이미 등록한 기기입니다: 34970112332"), 400, `{"ok":false,"message":"이미 등록한 기기입니다: ***"}`},
		{"끝까지 연결되지 않은 컨트롤러", home.ErrControllerDown, 503, `{"ok":false,"message":"` + home.ErrControllerDown.Error() + `"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeHome()
			fake.err = tt.err
			h := newHandler(t, fake)
			w := do(h, "POST", "/api/commissions", `{"code":"34970112332"}`, login(t, h))
			checkResponse(t, w, tt.status, tt.body)
		})
	}
}

// refused 는 home 이 등록을 거부할 때 주는 오류의 모양이다.
type refused string

func (r refused) Error() string        { return string(r) }
func (r refused) Is(target error) bool { return target == home.ErrInvalid }

// pipeListener 는 synctest 의 가짜 시간으로 실제 http.Server 를 돌리려고 쓴다.
type pipeListener struct{ conns chan net.Conn }

func (l pipeListener) Accept() (net.Conn, error) {
	c, ok := <-l.conns
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}
func (l pipeListener) Close() error   { close(l.conns); return nil }
func (l pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

func TestSlowBodyIsCutOff(t *testing.T) {
	tests := []struct {
		name, target string
		status       int
	}{
		{"본문을 읽는 경로", "/api/login", 400},
		{"인증에서 거부해 본문을 읽지 않는 경로", "/api/integrations/command", 401},
		{"없는 경로", "/api/none", 404},
		{"정적 파일 경로", "/", 405},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := pipeListener{make(chan net.Conn, 1)}
				srv := &http.Server{Handler: newHandler(t, newFakeHome())}
				go srv.Serve(l)
				client, conn := net.Pipe()
				l.conns <- conn
				defer func() { client.Close(); srv.Close() }()

				start := time.Now()
				fmt.Fprintf(client, "POST %s HTTP/1.1\r\nHost: a\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{", tt.target)
				reply, err := io.ReadAll(client) // 서버가 연결을 닫아야 끝난다
				if err != nil {
					t.Fatal(err)
				}
				if want := fmt.Sprintf("HTTP/1.1 %d ", tt.status); !strings.HasPrefix(string(reply), want) {
					t.Errorf("응답 %.60q, want %q", reply, want)
				}
				// 핸들러가 읽는 시간에, 응답 뒤 남은 본문을 버리는 시간이 이어질 수 있다.
				if took := time.Since(start); took > 2*httpapi.BodyTimeout+time.Second {
					t.Errorf("연결을 %v 동안 붙잡았다", took)
				}
			})
		})
	}
}
