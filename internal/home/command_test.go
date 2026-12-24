package home_test

import (
	"errors"
	"math"
	"path/filepath"
	"testing"

	"github.com/zzzinho/alfredo/internal/home"
)

func TestExecuteSends(t *testing.T) {
	dimmer := node(7, attrs{"4/8/0": "10", "4/8/2": "10", "4/8/3": "200"})
	zeroMin := node(8, attrs{"1/8/0": "10", "1/8/2": "0", "1/8/3": "254"})
	tests := []struct {
		name string
		id   home.DeviceID
		cmd  home.Command
		want sent
	}{
		{"켜기", "5-1", home.Command{Action: home.ActionOn}, sent{Node: 5, Endpoint: 1, Cluster: 6, Command: "On", Payload: `{}`}},
		{"끄기", "5-1", home.Command{Action: home.ActionOff}, sent{Node: 5, Endpoint: 1, Cluster: 6, Command: "Off", Payload: `{}`}},
		{"전환", "5-1", home.Command{Action: home.ActionToggle}, sent{Node: 5, Endpoint: 1, Cluster: 6, Command: "Toggle", Payload: `{}`}},
		{"100% 는 기기의 최대 밝기다", "7-4", home.Command{Action: home.ActionSetBrightness, Value: new(100.0)},
			sent{Node: 7, Endpoint: 4, Cluster: 8, Command: "MoveToLevelWithOnOff", Payload: `{"level":200,"optionsMask":0,"optionsOverride":0,"transitionTime":0}`}},
		{"1% 는 기기의 최소 밝기다", "7-4", home.Command{Action: home.ActionSetBrightness, Value: new(1.0)},
			sent{Node: 7, Endpoint: 4, Cluster: 8, Command: "MoveToLevelWithOnOff", Payload: `{"level":10,"optionsMask":0,"optionsOverride":0,"transitionTime":0}`}},
		{"최소 밝기가 0 인 기기도 1% 로 꺼지지 않는다", "8-1", home.Command{Action: home.ActionSetBrightness, Value: new(1.0)},
			sent{Node: 8, Endpoint: 1, Cluster: 8, Command: "MoveToLevelWithOnOff", Payload: `{"level":1,"optionsMask":0,"optionsOverride":0,"transitionTime":0}`}},
		{"색온도는 mired 로, 꺼진 조명에도 적용한다", "1-1", home.Command{Action: home.ActionSetColorTemp, Value: new(2700.0)},
			sent{Node: 1, Endpoint: 1, Cluster: 768, Command: "MoveToColorTemperature", Payload: `{"colorTemperatureMireds":370,"optionsMask":1,"optionsOverride":1,"transitionTime":0}`}},
		{"색은 0~254 로 바꾼다", "1-1", home.Command{Action: home.ActionSetColor, Color: &home.Color{Hue: 360, Saturation: 50}},
			sent{Node: 1, Endpoint: 1, Cluster: 768, Command: "MoveToHueAndSaturation", Payload: `{"hue":254,"optionsMask":1,"optionsOverride":1,"saturation":127,"transitionTime":0}`}},
		{"난방 목표는 0.01도 단위로 쓴다", "3-1", home.Command{Action: home.ActionSetHeatingTarget, Value: new(21.15)},
			sent{Node: 3, Endpoint: 1, Cluster: 513, Attribute: 18, Payload: `2115`}},
	}
	s, ctrl := connected(t, append(fixtureNodes(t), dimmer, zeroMin)...)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl.sent = nil
			if err := s.Execute(t.Context(), tt.id, tt.cmd); err != nil {
				t.Fatal(err)
			}
			if len(ctrl.sent) != 1 || ctrl.sent[0] != tt.want {
				t.Errorf("\n got %+v\nwant %+v", ctrl.sent, tt.want)
			}
		})
	}
}

func TestBrightnessSurvivesRoundTrip(t *testing.T) {
	s, ctrl := connected(t, fixtureNode(t, light))
	for percent := 1; percent <= 100; percent++ {
		ctrl.sent = nil
		if err := s.Execute(t.Context(), "1-1", home.Command{Action: home.ActionSetBrightness, Value: new(float64(percent))}); err != nil {
			t.Fatal(err)
		}
		var payload struct{ Level int }
		mustUnmarshal(t, ctrl.sent[0].Payload, &payload)
		ctrl.handler.AttributeChanged(light, "1/8/0", []byte(toJSON(t, payload.Level)))
		if d, _ := s.Find(t.Context(), "1-1"); *d.State.Brightness != percent {
			t.Fatalf("%d%% 로 바꾸니 %d%% 로 보인다", percent, *d.State.Brightness)
		}
	}
}

func TestExecuteRefuses(t *testing.T) {
	offline := plugNamed(6, "꺼진 플러그")
	offline.Available = false
	s, ctrl := connected(t, append(fixtureNodes(t), offline)...)
	on := home.Command{Action: home.ActionOn}
	tests := []struct {
		name string
		id   home.DeviceID
		cmd  home.Command
		want error
	}{
		{"없는 기기", "99-1", on, home.ErrNotFound},
		{"꺼진 기기", "6-1", on, home.ErrOffline},
		{"그 기능이 없는 기기", "5-1", home.Command{Action: home.ActionSetBrightness, Value: new(50.0)}, home.ErrUnsupported},
		{"도어락", "2-1", on, home.ErrUnsupported},
		{"빠진 값", "1-1", home.Command{Action: home.ActionSetBrightness}, home.ErrInvalid},
		{"범위보다 작은 값", "1-1", home.Command{Action: home.ActionSetBrightness, Value: new(0.0)}, home.ErrInvalid},
		{"범위보다 큰 값", "3-1", home.Command{Action: home.ActionSetHeatingTarget, Value: new(30.5)}, home.ErrInvalid},
		{"숫자가 아닌 값", "1-1", home.Command{Action: home.ActionSetBrightness, Value: new(math.NaN())}, home.ErrInvalid},
		{"빠진 색", "1-1", home.Command{Action: home.ActionSetColor}, home.ErrInvalid},
		{"범위 밖 색조", "1-1", home.Command{Action: home.ActionSetColor, Color: &home.Color{Hue: 361}}, home.ErrInvalid},
		{"범위 밖 채도", "1-1", home.Command{Action: home.ActionSetColor, Color: &home.Color{Saturation: 101}}, home.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := s.Execute(t.Context(), tt.id, tt.cmd); !errors.Is(err, tt.want) {
				t.Errorf("err=%v, want %v", err, tt.want)
			}
			if len(ctrl.sent) != 0 {
				t.Errorf("명령을 보냈다: %+v", ctrl.sent)
			}
		})
	}
}

func TestExecuteNeedsController(t *testing.T) {
	tests := []struct {
		name  string
		setup func(home.Handler)
	}{
		{"아직 접속한 적이 없다", func(home.Handler) {}},
		{"접속했다가 끊겼다", func(h home.Handler) {
			h.Connected(testInfo, []home.Node{plugNamed(5, "플러그")})
			h.Disconnected(errors.New("EOF"))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, ctrl := newService(t, filepath.Join(t.TempDir(), "labels.json"))
			tt.setup(ctrl.handler)
			err := s.Execute(t.Context(), "5-1", home.Command{Action: home.ActionOn})
			if !errors.Is(err, home.ErrControllerDown) || len(ctrl.sent) != 0 {
				t.Errorf("err=%v sent=%v", err, ctrl.sent)
			}
		})
	}
}

func TestExecutePassesControllerError(t *testing.T) {
	s, ctrl := connected(t, fixtureNodes(t)...)
	ctrl.reply = home.ErrRejected
	if err := s.Execute(t.Context(), "5-1", home.Command{Action: home.ActionOn}); !errors.Is(err, home.ErrRejected) {
		t.Errorf("err=%v", err)
	}
}
