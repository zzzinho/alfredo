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
	Invoke(ctx context.Context, node uint64, endpoint uint16, cluster uint32, command string, payload any) error
	Write(ctx context.Context, node uint64, endpoint uint16, cluster, attribute uint32, value any) error
	// Commission 은 같은 네트워크에서 코드의 기기를 찾아 등록한다. 실패는 *CommissionError 다.
	Commission(ctx context.Context, code string) (Node, error)
	Remove(ctx context.Context, node uint64) error
}

// ControllerInfo 는 접속할 때 컨트롤러가 알려 주는 자기 정보다.
type ControllerInfo struct {
	Version string
	// FabricID 는 fabric 마다 다른 값(compressed fabric id)이다. 노드 번호는 한 fabric 안에서만 유일하다.
	FabricID uint64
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
