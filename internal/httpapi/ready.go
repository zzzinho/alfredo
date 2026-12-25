package httpapi

import (
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
)

// controllerWait 가 지나면 컨트롤러 없이도 준비된 것으로 본다. 컨트롤러가 멈춘 동안에도 배포할 수 있어야 한다.
const controllerWait = 30 * time.Second

// readiness 는 새 앱이 요청을 받아도 되는 때를 안다. 한 번 준비되면 그대로다.
// 되돌아가면 저장소 장애 때 모든 앱이 한꺼번에 빠져 사용자가 이유도 받지 못한다.
type readiness struct {
	storeReady func() bool
	started    time.Time
	once       atomic.Bool
}

func (s *server) readyz(w http.ResponseWriter, _ *http.Request) error {
	if !s.ready.once.Load() {
		err := s.home.Ready()
		switch {
		case s.ready.storeReady != nil && !s.ready.storeReady():
			return writeJSON(w, http.StatusServiceUnavailable, result{Message: "저장소에 아직 연결되지 않았습니다"})
		case errors.Is(err, home.ErrStoreDown):
			return writeJSON(w, http.StatusServiceUnavailable, result{Message: "저장된 기기 이름을 아직 읽지 못했습니다"})
		case err != nil && time.Since(s.ready.started) < controllerWait:
			return writeJSON(w, http.StatusServiceUnavailable, result{Message: "Matter 컨트롤러에 아직 연결되지 않았습니다"})
		}
		s.ready.once.Store(true)
	}
	return writeOK(w)
}
