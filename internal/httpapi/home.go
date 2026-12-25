// Package httpapi 는 docs/API.md 의 HTTP API 와 웹 UI 정적 파일을 제공한다.
package httpapi

import (
	"context"

	"github.com/zzzinho/alfredo/internal/home"
)

// Home 은 이 패키지가 쓰는 기기 서비스다. 구현은 *home.Service 다.
type Home interface {
	Snapshot() home.Snapshot
	// Ready 는 저장된 이름을 아직 읽지 못했으면 home.ErrStoreDown, 컨트롤러가 끊겼으면 home.ErrControllerDown 이다.
	Ready() error
	// Subscribe 는 지금 상태와 그 뒤의 변화를 빠짐없이 준다.
	// 받는 쪽이 너무 느리면 채널을 닫는다. 그러면 다시 구독해서 처음부터 받는다.
	Subscribe() (snap home.Snapshot, events <-chan home.Event, cancel func())
	// Find 는 이름이나 기기 ID 로 찾는다.
	Find(ctx context.Context, nameOrID string) (home.Device, error)
	Execute(ctx context.Context, id home.DeviceID, cmd home.Command) error
	Rename(ctx context.Context, id home.DeviceID, name string) (home.Device, error)
	RemoveNode(ctx context.Context, node uint64) error
	// Commission 은 등록할 수 있는지 확인하고 작업을 시작한다. 최대 16초 걸린다.
	Commission(code string) (home.Commission, error)
}
