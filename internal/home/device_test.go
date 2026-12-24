package home_test

import (
	"slices"
	"testing"

	"github.com/zzzinho/alfredo/internal/home"
)

func TestDevicesFromRealNodes(t *testing.T) {
	const onOff = `{"name":"on"},{"name":"off"},{"name":"toggle"}`
	const brightness = `{"name":"set_brightness","min":1,"max":100,"step":1,"unit":"%"}`
	tests := []struct {
		name    string
		node    uint64
		id      home.DeviceID
		kind    home.Kind
		state   string
		actions string
	}{
		{"색 조명은 밝기, 색온도, 색을 조작한다", light, "1-1", home.KindLight,
			`{"on":false,"brightness":100,"color_temp":4000}`,
			`[` + onOff + `,` + brightness + `,{"name":"set_color_temp","min":2203,"max":6494,"step":1,"unit":"K"},{"name":"set_color"}]`},
		{"도어락은 상태만 보인다", lock, "2-1", home.KindLock, `{"lock":"locked"}`, `[]`},
		{"온도조절기는 난방 목표를 조작한다", thermostat, "3-1", home.KindThermostat,
			`{"heating_target":20,"temperature":0}`,
			`[{"name":"set_heating_target","min":7,"max":30,"step":0.5,"unit":"°C"}]`},
		{"접촉 센서는 닿으면 닫힘이다", sensor, "4-1", home.KindContactSensor, `{"contact":"closed"}`, `[]`},
		{"온도 센서는 0.01도 단위를 바꾼다", sensor, "4-2", home.KindTemperatureSensor, `{"temperature":21.5}`, `[]`},
		{"습도 센서는 0.01% 단위를 바꾼다", sensor, "4-3", home.KindHumiditySensor, `{"humidity":45}`, `[]`},
		{"플러그는 켜고 끈다", plug, "5-1", home.KindPlug, `{"on":false}`, `[` + onOff + `]`},
	}
	s, _ := connected(t, fixtureNodes(t)...)
	if got := len(s.Snapshot().Devices); got != len(tests) {
		t.Errorf("기기 %d개, want %d (endpoint 0 은 기기가 아니다)", got, len(tests))
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := s.Find(t.Context(), string(tt.id))
			if err != nil {
				t.Fatal(err)
			}
			if d.NodeID != tt.node || d.Kind != tt.kind || !d.Online {
				t.Errorf("node=%d kind=%s online=%v", d.NodeID, d.Kind, d.Online)
			}
			if got := toJSON(t, d.State); got != tt.state {
				t.Errorf("state\n got %s\nwant %s", got, tt.state)
			}
			if got := toJSON(t, d.Actions); got != tt.actions {
				t.Errorf("actions\n got %s\nwant %s", got, tt.actions)
			}
		})
	}
	if d, _ := s.Find(t.Context(), "5-1"); d.Vendor != "R2 Test" || d.Product != "R2 plug" {
		t.Errorf("vendor=%q product=%q", d.Vendor, d.Product)
	}
}

func TestStateFromAttributes(t *testing.T) {
	tests := []struct {
		name  string
		attrs attrs
		state string
	}{
		{"최소 밝기는 1%다", attrs{"1/8/0": "10", "1/8/2": "10", "1/8/3": "200"}, `{"brightness":1}`},
		{"최대 밝기는 100%다", attrs{"1/8/0": "200", "1/8/2": "10", "1/8/3": "200"}, `{"brightness":100}`},
		{"밝기 범위를 모르면 1~254 로 본다", attrs{"1/8/0": "128"}, `{"brightness":51}`},
		{"색조와 채도는 최댓값이 360 과 100 이다", attrs{"1/768/65532": "1", "1/768/0": "254", "1/768/1": "254"}, `{"color":{"hue":360,"saturation":100}}`},
		{"색온도로 켜진 조명은 예전 색을 보여 주지 않는다", attrs{"1/768/65532": "17", "1/768/8": "2", "1/768/7": "250", "1/768/0": "169", "1/768/1": "254"}, `{"color_temp":4000}`},
		{"색으로 켜진 조명은 예전 색온도를 보여 주지 않는다", attrs{"1/768/65532": "17", "1/768/8": "0", "1/768/7": "250", "1/768/0": "169", "1/768/1": "254"}, `{"color":{"hue":240,"saturation":100}}`},
		{"null 인 값은 비운다", attrs{"1/6/0": "null", "1/8/0": "null", "1/513/0": "null", "1/768/65532": "17", "1/768/0": "null", "1/768/7": "null", "1/257/0": "null", "1/69/0": "null"}, `{}`},
		{"색온도 0 은 모르는 값이다", attrs{"1/768/65532": "16", "1/768/7": "0"}, `{}`},
		{"래치까지 풀린 도어락은 unlocked 다", attrs{"1/257/0": "3"}, `{"lock":"unlocked"}`},
		{"풀린 도어락은 unlocked 다", attrs{"1/257/0": "2"}, `{"lock":"unlocked"}`},
		{"떨어진 접촉 센서는 열림이다", attrs{"1/69/0": "false"}, `{"contact":"open"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := connected(t, node(7, tt.attrs))
			d, err := s.Find(t.Context(), "7-1")
			if err != nil {
				t.Fatal(err)
			}
			if got := toJSON(t, d.State); got != tt.state {
				t.Errorf("got %s, want %s", got, tt.state)
			}
		})
	}
}

func TestCapabilitiesComeFromClusters(t *testing.T) {
	onOff := []home.Action{home.ActionOn, home.ActionOff, home.ActionToggle}
	tests := []struct {
		name    string
		attrs   attrs
		kind    home.Kind
		actions []home.Action
	}{
		{"모르는 종류도 OnOff 가 있으면 켜고 끈다", attrs{"1/29/0": `[{"0":9999,"1":1}]`, "1/6/0": "true"}, home.KindOther, onOff},
		{"조명이라도 밝기 cluster 가 없으면 밝기를 못 바꾼다", attrs{"1/29/0": `[{"0":257,"1":1}]`, "1/6/0": "true"}, home.KindLight, onOff},
		{"색온도만 되는 조명은 색을 못 바꾼다", attrs{"1/768/65532": "16", "1/768/0": "0", "1/768/1": "0"}, home.KindOther, []home.Action{home.ActionSetColorTemp}},
		{"FeatureMap 이 없으면 지원 기능 attribute 를 본다", attrs{"1/768/16394": "1"}, home.KindOther, []home.Action{home.ActionSetColor}},
		{"냉방만 되는 온도조절기는 난방 목표가 없다", attrs{"1/513/65532": "2", "1/513/18": "2000"}, home.KindOther, nil},
		{"도어락에 다른 기능이 있어도 조작은 없다", attrs{"1/257/0": "1", "1/6/0": "true"}, home.KindOther, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := connected(t, node(7, tt.attrs))
			d, err := s.Find(t.Context(), "7-1")
			if err != nil {
				t.Fatal(err)
			}
			var got []home.Action
			for _, a := range d.Actions {
				got = append(got, a.Name)
			}
			if d.Kind != tt.kind || !slices.Equal(got, tt.actions) || d.Actions == nil {
				t.Errorf("kind=%s actions=%v (nil=%v), want %s %v", d.Kind, got, d.Actions == nil, tt.kind, tt.actions)
			}
		})
	}
}

func TestWhichEndpointsAreShown(t *testing.T) {
	tests := []struct {
		name  string
		attrs attrs
		want  []home.DeviceID
	}{
		{"아는 상태가 없는 endpoint 는 숨긴다", attrs{"0/6/0": "true", "1/29/0": "[]", "2/6/0": "true"}, []home.DeviceID{"7-2"}},
		{"값이 아직 null 인 센서는 숨기지 않는다", attrs{"1/1026/0": "null"}, []home.DeviceID{"7-1"}},
		{"보여 줄 것이 없는 노드는 하나로 보인다", attrs{"3/29/0": "[]", "2/29/0": "[]"}, []home.DeviceID{"7-2"}},
		{"endpoint 0 뿐인 노드도 하나로 보인다", attrs{"0/40/3": `"허브"`}, []home.DeviceID{"7-1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := connected(t, node(7, tt.attrs))
			var got []home.DeviceID
			for _, d := range s.Snapshot().Devices {
				got = append(got, d.ID)
				if d.Kind != home.KindOther {
					t.Errorf("kind=%s", d.Kind)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
