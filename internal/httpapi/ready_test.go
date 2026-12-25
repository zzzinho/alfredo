package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zzzinho/alfredo/internal/filestore"
	"github.com/zzzinho/alfredo/internal/httpapi"
)

func TestReadyz(t *testing.T) {
	type step struct {
		after             time.Duration
		store, controller bool
		want              int
	}
	tests := []struct {
		name  string
		steps []step
	}{
		{"저장소와 컨트롤러에 모두 닿으면 준비된다", []step{{0, true, true, 200}}},
		{"컨트롤러를 30초까지만 기다린다", []step{{0, true, false, 503}, {29 * time.Second, true, false, 503}, {time.Second, true, false, 200}}},
		{"저장소는 끝까지 기다린다", []step{{0, false, true, 503}, {time.Hour, false, true, 503}, {0, true, true, 200}}},
		{"준비된 뒤에는 둘 다 끊겨도 그대로다", []step{{0, true, true, 200}, {0, false, false, 200}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var store bool
				h := newFakeHome()
				handler, err := httpapi.New(httpapi.Config{
					Home: h, Password: testPassword, Sessions: filestore.NewSessions(),
					StoreReady: func() bool { return store },
				})
				if err != nil {
					t.Fatal(err)
				}
				for i, s := range tt.steps {
					time.Sleep(s.after)
					store, h.down = s.store, !s.controller
					w := httptest.NewRecorder()
					handler.ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
					if w.Code != s.want {
						t.Errorf("%d번째 = %d %s, 원하는 값 = %d", i+1, w.Code, w.Body, s.want)
					}
					live := httptest.NewRecorder()
					if handler.ServeHTTP(live, httptest.NewRequest("GET", "/healthz", nil)); live.Code != http.StatusOK {
						t.Errorf("%d번째 /healthz = %d, 저장소나 컨트롤러 때문에 재시작되면 안 된다", i+1, live.Code)
					}
				}
			})
		})
	}
}
