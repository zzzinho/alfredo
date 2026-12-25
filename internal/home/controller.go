package home

import (
	"context"
	"encoding/json"
)

// Controller 는 Matter fabric 을 가진 컨트롤러다. 구현은 internal/matterjs 에 있다.
//
// 끊겨 있으면 ErrControllerDown, ctx 가 끝나면 ErrTimeout, 기기가 거부하면 ErrRejected 를 감싼 오류를 돌려준다.
type Controller interface {
	// Run 은 ctx 가 끝날 때까지 접속을 유지하고 다시 접속하며, 변화를 h 로 차례대로 알린다.
	Run(ctx context.Context, h Handler) error
	// Reconnect 는 다시 접속하기 전에 쉬는 중이면 바로 접속하게 한다. 결과를 기다리지 않는다.
	Reconnect()
	Invoke(ctx context.Context, node uint64, endpoint uint16, cluster uint32, command string, payload any) error
	Write(ctx context.Context, node uint64, endpoint uint16, cluster, attribute uint32, value any) error
	// ParseCode 는 코드에 담긴 값을 푼다. 기기를 찾지 않는다. 잘못된 코드는 ReasonInvalidCode 인 *CommissionError 다.
	ParseCode(ctx context.Context, code string) (PairingCode, error)
	// Commission 은 같은 네트워크에서 코드의 기기를 찾아 등록한다. 실패는 *CommissionError 다.
	Commission(ctx context.Context, code string) (Node, error)
	Remove(ctx context.Context, node uint64) error
	// NodeExists 는 노드가 지금 fabric 에 있는지 컨트롤러에 묻는다. 꺼진 노드도 있는 것이다.
	NodeExists(ctx context.Context, node uint64) (bool, error)
}

// ControllerInfo 는 접속할 때 컨트롤러가 알려 주는 자기 정보다.
type ControllerInfo struct {
	Version string
	// FabricID 는 fabric 마다 다른 값(compressed fabric id)이다. 노드 번호는 한 fabric 안에서만 유일하다.
	FabricID uint64
}

// PairingCode 는 페어링 코드에 담긴 값이다. PIN 은 비밀이라 로그와 파일에 남기지 않는다.
type PairingCode struct {
	ShortDiscriminator uint8 // discriminator 의 위 4비트. 숫자 코드에는 이것만 있다
	PIN                uint32
}

// Handler 는 컨트롤러의 변화를 받는다. 한 goroutine 에서 순서대로 불린다. 오래 막으면 안 된다.
type Handler interface {
	// Connected 는 접속할 때마다 전체 노드로 불린다. 목록에 없는 노드는 사라진 것이다.
	Connected(info ControllerInfo, nodes []Node)
	Disconnected(err error)
	NodeChanged(n Node) // 추가와 갱신 모두
	NodeRemoved(id uint64)
	AttributeChanged(node uint64, path string, value json.RawMessage)
}

// CommissionReason 은 등록 실패를 사용자가 할 일로 바꾸는 데 쓴다.
type CommissionReason string

const (
	ReasonInvalidCode   CommissionReason = "invalid-payload"
	ReasonNotDiscovered CommissionReason = "not-discovered"
	ReasonWrongPasscode CommissionReason = "passcode-mismatch"
	ReasonTimeout       CommissionReason = "timeout"
	ReasonAttestation   CommissionReason = "attestation-rejected"
	ReasonOther         CommissionReason = "other"
)

type CommissionError struct {
	Reason CommissionReason
	Detail string // 로그용. 페어링 코드를 담지 않는다
}

func (e *CommissionError) Error() string {
	return "기기 등록 실패 (" + string(e.Reason) + "): " + e.Detail
}
