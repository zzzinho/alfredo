package home

import (
	"context"
	"errors"
	"time"
)

// ErrStoreDown 은 저장소에 물어볼 수 없다는 뜻이다. 요청을 허용하지도, 없는 것으로 치지도 않는다.
var ErrStoreDown = errors.New("저장소에 연결할 수 없습니다. 잠시 뒤 다시 시도해 주세요")

// Registry 는 집에 하나뿐인 기록이다. 앱이 여러 개면 모두 같은 Registry 를 본다.
// 읽고 나서 쓰면 다른 앱과 겹치므로, 메서드 하나가 지켜야 할 약속 하나를 끝까지 지킨다.
//
// 물어볼 수 없으면 ErrStoreDown 을 감싼 오류를 돌려준다. 이름의 비교는 NameKey 로 한다.
// fabric 이 다르면 같은 노드 번호나 이름도 다른 것이다.
type Registry interface {
	// Names 는 저장된 이름 전부다. 지금 보이지 않는 기기의 것도 있다.
	Names(ctx context.Context, fabric uint64) (map[DeviceID]string, error)
	// NameDevice 는 이미 정해진 이름을 돌려주고, 없으면 base 로 정한다. base 가 쓰이고 있으면 번호를 붙인다("전구 2").
	// 여러 앱이 같은 기기를 동시에 처음 봐도 모두 같은 이름을 받는다.
	NameDevice(ctx context.Context, fabric uint64, id DeviceID, base string) (string, error)
	// Rename 은 사용자가 고른 이름으로 바꾼다. 다른 기기가 쓰고 있으면 *NameHeldError 다.
	// 그 기기가 evict 면 넘겨받는다. evict 의 이름은 지워지고, 돌아올 때 NameDevice 로 새 이름을 받는다.
	Rename(ctx context.Context, fabric uint64, id DeviceID, name string, evict DeviceID) error
	// FindName 은 name 을 지금 쓰는 기기다. 없으면 ErrNotFound 다.
	FindName(ctx context.Context, fabric uint64, name string) (DeviceID, error)
	// ForgetNode 는 노드의 이름과 등록 기록을 지운다. 여러 앱이 같은 노드로 불러도 된다.
	ForgetNode(ctx context.Context, fabric uint64, node uint64) error

	// SavePairing 의 fingerprint 는 PairingCode 의 지문이다.
	SavePairing(ctx context.Context, fabric uint64, node uint64, fingerprint string) error
	// PairedNodes 는 그 지문의 코드로 등록한 노드다.
	PairedNodes(ctx context.Context, fabric uint64, fingerprint string) ([]uint64, error)

	// ReserveCommission 은 등록할 자리를 잡는다. 자리는 하나이고, 이미 잡혀 있으면 ErrCommissionBusy 다.
	// lease 가 지나면 잡은 앱이 죽었더라도 자리가 풀린다. 결과를 모르면 풀지 않고 lease 를 기다린다.
	ReserveCommission(ctx context.Context, id string, lease time.Duration) error
	// ReleaseCommission 은 시작하지 않은 자리를 푼다.
	ReleaseCommission(ctx context.Context, id string) error
	// SaveCommission 은 c.ID 로 잡은 자리의 작업을 기록한다. 도는 중이 아닌 상태를 기록하면 자리가 풀린다.
	// 이미 끝났거나 lease 가 지난 작업은 바꾸지 않는다.
	SaveCommission(ctx context.Context, c Commission) error
	// Commissions 는 최근 작업 10개를 오래된 것부터 준다. 시작하지 않은 자리는 빠진다.
	// 도는 채로 lease 가 지난 작업은 CommissionFailed 와 CommissionLost 로 준다.
	Commissions(ctx context.Context) ([]Commission, error)

	// Changed 는 다음 변화 때 닫히는 채널이다. 채널을 먼저 받고 나서 읽어야 그 사이의 변화를 놓치지 않는다.
	// 변화가 없어도 닫힐 수 있고, lease 가 지난 것만으로는 닫히지 않는다.
	Changed() <-chan struct{}
}

// ErrCommissionBusy 는 다른 기기를 등록하고 있다는 뜻이다.
var ErrCommissionBusy = refusal("다른 기기를 등록하고 있습니다. 끝난 뒤 다시 시도해 주세요")

// CommissionLost 는 결과를 받지 못한 등록의 Message 다. 컨트롤러는 요청한 연결이 끊겨도 등록을 계속한다.
const CommissionLost = "등록 결과를 받지 못했습니다. 기기가 목록에 있으면 등록된 것입니다. 없으면 기기를 등록 대기 상태로 되돌린 뒤 다시 시도해 주세요."

// NameHeldError 는 Holder 가 그 이름을 쓰고 있다는 뜻이다.
type NameHeldError struct{ Holder DeviceID }

func (e *NameHeldError) Error() string   { return ErrNameTaken.Error() }
func (e *NameHeldError) Is(t error) bool { return t == ErrNameTaken }
