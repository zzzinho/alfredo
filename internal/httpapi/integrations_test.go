package httpapi_test

import (
	"slices"
	"testing"

	"github.com/zzzinho/alfredo/internal/home"
)

func TestIntegrationCommand(t *testing.T) {
	tests := []struct {
		name, body string
		executed   string // 기기가 받은 명령. 빈 값이면 받지 않아야 한다
		status     int
		message    string
	}{
		{"영어 동작", `{"device":"거실 조명","action":"on"}`, `1-1 {"action":"on"}`, 200, "거실 조명 켰습니다"},
		{"켜기", `{"device":"거실 조명","action":"켜기"}`, `1-1 {"action":"on"}`, 200, "거실 조명 켰습니다"},
		{"끄기, 비워 둔 값은 없는 것으로 본다", `{"device":"거실 조명","action":"끄기","value":""}`, `1-1 {"action":"off"}`, 200, "거실 조명 껐습니다"},
		{"전환", `{"device":"1-1","action":"전환"}`, `1-1 {"action":"toggle"}`, 200, "거실 조명 전환했습니다"},
		{"숫자 값", `{"device":"거실 조명","action":"set_brightness","value":40}`, `1-1 {"action":"set_brightness","value":40}`, 200, "거실 조명 밝기를 40%로 바꿨습니다"},
		{"문자열로 온 값", `{"device":"거실 조명","action":"set_color_temp","value":"2700"}`, `1-1 {"action":"set_color_temp","value":2700}`, 200, "거실 조명 색온도를 2700K로 바꿨습니다"},
		{"소수 값", `{"device":"거실 조명","action":"set_heating_target","value":"21.5"}`, `1-1 {"action":"set_heating_target","value":21.5}`, 200, "거실 조명 목표 온도를 21.5도로 바꿨습니다"},
		{"숫자가 아닌 값", `{"device":"거실 조명","action":"set_brightness","value":"밝게"}`, "", 400, "요청 형식이 올바르지 않습니다"},
		{"없는 기기", `{"device":"다락","action":"on"}`, "", 404, "기기를 찾을 수 없습니다"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeHome()
			h := newHandler(t, fake)
			_, auth := issueToken(t, h, login(t, h))
			w := do(h, "POST", "/api/integrations/command", tt.body, auth, "Accept: text/plain")
			checkResponse(t, w, tt.status, tt.message)
			var want []string
			if tt.executed != "" {
				want = []string{tt.executed}
			}
			if !slices.Equal(fake.executed, want) {
				t.Errorf("기기가 받은 명령 = %q, 원하는 값 = %q", fake.executed, want)
			}
		})
	}
}

func TestIntegrationResponseFormat(t *testing.T) {
	const (
		found   = "/api/integrations/state?device=1-1"
		missing = "/api/integrations/state?device=9-9"
	)
	tests := []struct {
		name, target, accept, contentType string
		status                            int
		body                              string
	}{
		{"Accept 가 없으면 JSON", found, "", "application/json; charset=utf-8", 200, `{"ok":true,"message":"거실 조명 켜짐, 밝기 80%"}`},
		{"*/* 는 JSON", found, "*/*", "application/json; charset=utf-8", 200, `{"ok":true,"message":"거실 조명 켜짐, 밝기 80%"}`},
		{"text/plain 은 문장만", found, "text/plain", "text/plain; charset=utf-8", 200, "거실 조명 켜짐, 밝기 80%"},
		{"JSON 을 먼저 적으면 JSON", found, "application/json, text/plain, */*", "application/json; charset=utf-8", 200, `{"ok":true,"message":"거실 조명 켜짐, 밝기 80%"}`},
		{"오류도 JSON", missing, "*/*", "application/json; charset=utf-8", 404, `{"ok":false,"message":"기기를 찾을 수 없습니다"}`},
		{"오류도 문장만", missing, "text/plain", "text/plain; charset=utf-8", 404, "기기를 찾을 수 없습니다"},
		{"없는 경로도 문장만", "/api/integrations/nope", "text/plain", "text/plain; charset=utf-8", 404, "없는 API 경로입니다"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHandler(t, newFakeHome())
			_, auth := issueToken(t, h, login(t, h))
			w := do(h, "GET", tt.target, "", auth, "Accept: "+tt.accept)
			checkResponse(t, w, tt.status, tt.body)
			if got := w.Header().Get("Content-Type"); got != tt.contentType {
				t.Errorf("Content-Type = %q, 원하는 값 = %q", got, tt.contentType)
			}
		})
	}
}

func TestIntegrationState(t *testing.T) {
	tests := []struct {
		name   string
		online bool
		state  home.State
		want   string
	}{
		{"색 조명", true, home.State{On: ptr(false), Brightness: ptr(30), ColorTemp: ptr(2700), Color: &home.Color{Hue: 120, Saturation: 50}},
			"기기 꺼짐, 밝기 30%, 색온도 2700K, 색상 120도, 채도 50%"},
		{"잠긴 도어락", true, home.State{Lock: "locked"}, "기기 잠김"},
		{"풀린 도어락", true, home.State{Lock: "unlocked"}, "기기 잠금 풀림"},
		{"열린 문", true, home.State{Contact: "open"}, "기기 열림"},
		{"닫힌 문", true, home.State{Contact: "closed"}, "기기 닫힘"},
		{"온도조절기와 센서", true, home.State{HeatingTarget: ptr(22.0), Temperature: ptr(21.46), Humidity: ptr(45.0)},
			"기기 목표 온도 22도, 온도 21.5도, 습도 45%"},
		{"오프라인이면 마지막 상태를 말하지 않는다", false, home.State{On: ptr(true)}, "기기 오프라인, 전원이 꺼져 있거나 연결이 끊겼습니다"},
		{"아는 값이 없다", true, home.State{}, "기기 상태를 알 수 없습니다"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeHome()
			fake.devices = []home.Device{{ID: "5-1", Name: "기기", Online: tt.online, State: tt.state}}
			h := newHandler(t, fake)
			_, auth := issueToken(t, h, login(t, h))
			checkResponse(t, do(h, "GET", "/api/integrations/state?device=5-1", "", auth, "Accept: text/plain"), 200, tt.want)
		})
	}
}

func TestIntegrationDevicesListsOnlyControllable(t *testing.T) {
	h := newHandler(t, newFakeHome())
	_, auth := issueToken(t, h, login(t, h))
	checkResponse(t, do(h, "GET", "/api/integrations/devices", "", auth), 200, `{"devices":["거실 조명"]}`)
}

// 끊긴 것은 컨트롤러인데 기기 탓으로 말하면 사용자가 엉뚱한 곳을 고친다.
func TestIntegrationsBlameControllerWhenItIsDown(t *testing.T) {
	tests := []struct {
		name, method, target, body string
	}{
		{"아는 기기의 상태", "GET", "/api/integrations/state?device=1-1", ""},
		{"서버를 다시 켠 뒤라 아직 모르는 기기의 상태", "GET", "/api/integrations/state?device=9-9", ""},
		{"서버를 다시 켠 뒤라 아직 모르는 기기의 조작", "POST", "/api/integrations/command", `{"device":"9-9","action":"on"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeHome()
			fake.down = true
			h := newHandler(t, fake)
			_, auth := issueToken(t, h, login(t, h))
			w := do(h, tt.method, tt.target, tt.body, auth, "Accept: text/plain")
			checkResponse(t, w, 503, home.ErrControllerDown.Error())
		})
	}
}
