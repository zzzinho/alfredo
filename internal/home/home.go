// Package home 은 집 안 기기의 모델과 조작 규칙이다.
// Matter 데이터 모델(cluster, attribute)은 알지만 컨트롤러와 통신하는 방법과 HTTP 는 모른다.
package home

import (
	"encoding/json"
	"errors"
	"time"
)

// DeviceID 는 "<node id>-<endpoint>" 이다. 기기를 지우고 다시 등록하면 바뀐다.
type DeviceID string

// Kind 는 화면에 보일 종류다. 할 수 있는 일은 Kind 가 아니라 Device.Actions 로 판단한다.
type Kind string

const (
	KindLight             Kind = "light"
	KindPlug              Kind = "plug"
	KindLock              Kind = "lock"
	KindThermostat        Kind = "thermostat"
	KindContactSensor     Kind = "contact_sensor"
	KindTemperatureSensor Kind = "temperature_sensor"
	KindHumiditySensor    Kind = "humidity_sensor"
	KindOther             Kind = "other"
)

// Device 는 Matter endpoint 하나다. 한 제품이 센서 셋을 가지면 Device 도 셋이다.
type Device struct {
	ID      DeviceID     `json:"id"`
	NodeID  uint64       `json:"node_id,string"`
	Name    string       `json:"name"` // 항상 집 안에서 유일하다
	Kind    Kind         `json:"kind"`
	Vendor  string       `json:"vendor"`
	Product string       `json:"product"`
	Online  bool         `json:"online"`
	State   State        `json:"state"`
	Actions []ActionSpec `json:"actions"` // 조작할 수 없는 기기는 빈 배열
}

// State 는 기기가 가진 값만 채운다. nil 은 "그 기능이 없거나 값을 모름" 이다.
type State struct {
	On            *bool    `json:"on,omitempty"`
	Brightness    *int     `json:"brightness,omitempty"`     // 1~100 %
	ColorTemp     *int     `json:"color_temp,omitempty"`     // 켈빈. Color 와 함께 채워지지 않는다
	Color         *Color   `json:"color,omitempty"`          // 색으로 빛날 때만
	Lock          string   `json:"lock,omitempty"`           // "locked" | "unlocked"
	Contact       string   `json:"contact,omitempty"`        // "open" | "closed"
	HeatingTarget *float64 `json:"heating_target,omitempty"` // 섭씨
	Temperature   *float64 `json:"temperature,omitempty"`    // 섭씨
	Humidity      *float64 `json:"humidity,omitempty"`       // %
}

type Color struct {
	Hue        int `json:"hue"`        // 0~360
	Saturation int `json:"saturation"` // 0~100
}

type Action string

const (
	ActionOn               Action = "on"
	ActionOff              Action = "off"
	ActionToggle           Action = "toggle"
	ActionSetBrightness    Action = "set_brightness"
	ActionSetColorTemp     Action = "set_color_temp"
	ActionSetColor         Action = "set_color"
	ActionSetHeatingTarget Action = "set_heating_target"
)

// ActionSpec 은 기기가 받는 조작 하나와 값의 범위다. 값이 없는 조작은 범위가 nil 이다.
type ActionSpec struct {
	Name Action   `json:"name"`
	Min  *float64 `json:"min,omitempty"`
	Max  *float64 `json:"max,omitempty"`
	Step *float64 `json:"step,omitempty"`
	Unit string   `json:"unit,omitempty"`
}

// Command 는 조작 하나다. Value 는 밝기·색온도·온도에, Color 는 set_color 에만 쓴다.
type Command struct {
	Action Action   `json:"action"`
	Value  *float64 `json:"value,omitempty"`
	Color  *Color   `json:"color,omitempty"`
}

type ControllerStatus struct {
	Connected bool   `json:"connected"`
	Version   string `json:"version,omitempty"`
}

type CommissionStatus string

const (
	CommissionRunning   CommissionStatus = "running"
	CommissionSucceeded CommissionStatus = "succeeded"
	CommissionFailed    CommissionStatus = "failed"
)

// Commission 은 기기 등록 작업 하나다. 몇 분 걸릴 수 있어 비동기로 돈다. 페어링 코드는 담지 않는다.
type Commission struct {
	ID        string           `json:"id"`
	Status    CommissionStatus `json:"status"`
	Message   string           `json:"message"` // 사용자가 다음에 할 일까지 담은 문장
	DeviceIDs []DeviceID       `json:"device_ids,omitempty"`
	StartedAt time.Time        `json:"started_at"`
}

// Snapshot 은 구독을 시작한 순간의 전체 상태다.
type Snapshot struct {
	Controller  ControllerStatus `json:"controller"`
	Devices     []Device         `json:"devices"`
	Commissions []Commission     `json:"commissions"`
}

// Event 는 Snapshot 뒤에 생긴 변화다. 필드 하나만 채워진다.
type Event struct {
	Device     *Device
	Removed    DeviceID
	Controller *ControllerStatus
	Commission *Commission
}

var (
	ErrNotFound       = errors.New("기기를 찾을 수 없습니다")
	ErrOffline        = errors.New("기기가 꺼져 있거나 연결이 끊겼습니다")
	ErrTimeout        = errors.New("기기가 제시간에 응답하지 않았습니다. 명령이 늦게 실행될 수 있습니다")
	ErrUnsupported    = errors.New("이 기기에서 할 수 없는 조작입니다")
	ErrInvalid        = errors.New("값이 올바르지 않습니다")
	ErrNameTaken      = errors.New("이미 쓰고 있는 이름입니다")
	ErrControllerDown = errors.New("Matter 컨트롤러에 연결되어 있지 않습니다")
	ErrRejected       = errors.New("기기가 명령을 거부했습니다")
)

// Node 는 컨트롤러가 알려 주는 Matter 노드다.
// Attributes 의 키는 "<endpoint>/<cluster>/<attribute>" (모두 10진수) 이고 값은 원본 JSON 이다.
type Node struct {
	ID         uint64                     `json:"node_id"`
	Available  bool                       `json:"available"`
	Attributes map[string]json.RawMessage `json:"attributes"`
}
