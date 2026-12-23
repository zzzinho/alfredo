package matterjs

import (
	"encoding/json"
	"fmt"

	"github.com/zzzinho/alfredo/internal/home"
)

// matterjs-server 와 go-fabric-server 가 함께 쓰는 번호다.
const (
	codeNodeNotExists    = 5
	codeInvalidArguments = 8
)

// message 는 서버가 보내는 모든 메시지다. MessageID 가 있으면 응답, Event 가 있으면 이벤트,
// 둘 다 없으면 접속 직후의 서버 정보다.
type message struct {
	MessageID  string          `json:"message_id"`
	Result     json.RawMessage `json:"result"`
	ErrorCode  *int            `json:"error_code"` // 0 도 실패다
	Details    string          `json:"details"`
	Reason     string          `json:"reason"`
	Status     *int            `json:"status"` // 기기가 답한 Matter 상태 코드
	Event      string          `json:"event"`
	Data       json.RawMessage `json:"data"`
	SDKVersion string          `json:"sdk_version"`
	FabricID   uint64          `json:"compressed_fabric_id"`
}

func (m message) outcome(command string) (json.RawMessage, error) {
	if m.ErrorCode == nil {
		return m.Result, nil
	}
	err := newServerError(command, m)
	switch {
	case err.status != nil:
		return nil, fmt.Errorf("%w: %w", home.ErrRejected, err)
	case err.code == codeNodeNotExists:
		return nil, fmt.Errorf("%w: %w", home.ErrNotFound, err)
	default:
		return nil, err
	}
}

// serverError 는 서버가 실패로 답한 명령이다.
type serverError struct {
	command string
	code    int
	details string
	reason  string
	status  *int
}

func newServerError(command string, m message) *serverError {
	return &serverError{command, *m.ErrorCode, m.Details, m.Reason, m.Status}
}

func (e *serverError) Error() string {
	s := fmt.Sprintf("%s: %s (오류 코드 %d", e.command, e.details, e.code)
	if e.status != nil {
		s += fmt.Sprintf(", Matter 상태 %d", *e.status)
	}
	return s + ")"
}

func (e *serverError) commissionReason() home.CommissionReason {
	switch r := home.CommissionReason(e.reason); r {
	case home.ReasonInvalidCode, home.ReasonNotDiscovered, home.ReasonWrongPasscode,
		home.ReasonTimeout, home.ReasonAttestation:
		return r
	}
	// 코드 말고는 우리가 정한 인자뿐이므로, 이유 없는 인자 오류는 코드가 잘못된 것이다.
	if e.reason == "" && e.code == codeInvalidArguments {
		return home.ReasonInvalidCode
	}
	return home.ReasonOther
}

// decodeEvent 는 이벤트를 Handler 호출로 바꾼다. 쓰지 않는 이벤트는 nil 이다.
func decodeEvent(m message) (func(home.Handler), error) {
	switch m.Event {
	case "node_added", "node_updated":
		var node home.Node
		if err := json.Unmarshal(m.Data, &node); err != nil {
			return nil, err
		}
		return func(h home.Handler) { h.NodeChanged(node) }, nil

	case "node_removed":
		var id uint64
		if err := json.Unmarshal(m.Data, &id); err != nil {
			return nil, err
		}
		return func(h home.Handler) { h.NodeRemoved(id) }, nil

	case "attribute_updated": // [node_id, "1/6/0", 값]
		var (
			id    uint64
			path  string
			parts []json.RawMessage
		)
		if err := json.Unmarshal(m.Data, &parts); err != nil {
			return nil, err
		}
		if len(parts) != 3 {
			return nil, fmt.Errorf("항목이 3개가 아니라 %d개다", len(parts))
		}
		if err := json.Unmarshal(parts[0], &id); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(parts[1], &path); err != nil {
			return nil, err
		}
		return func(h home.Handler) { h.AttributeChanged(id, path, parts[2]) }, nil

	default:
		return nil, nil
	}
}
