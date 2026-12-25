package storetest

import (
	"context"
	"testing"
	"time"

	"github.com/zzzinho/alfredo/internal/httpapi"
)

// TestSessions 의 open 은 부를 때마다 빈 저장소를 준다.
func TestSessions(t *testing.T, open func(t *testing.T) httpapi.Sessions) {
	for _, tt := range []struct {
		name string
		run  func(t *testing.T, sessions httpapi.Sessions)
	}{
		{"끝낸 세션만 바로 끝난다", onlyEndedSessionStops},
		{"만들지 않은 세션은 없다", unknownSessionIsNotAlive},
		{"채널을 먼저 받고 확인하면 끝난 것을 놓치지 않는다", watcherNeverMissesTheEnd},
		{"취소된 요청은 실패하고 아무것도 바꾸지 않는다", canceledSessionCallsChangeNothing},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.run(t, open(t))
		})
	}
}

func startSession(t *testing.T, sessions httpapi.Sessions) (id string) {
	t.Helper()
	id, err := sessions.Create(t.Context())
	if err != nil || id == "" {
		t.Fatalf("세션 만들기 = %q, %v", id, err)
	}
	return id
}

func endSession(t *testing.T, sessions httpapi.Sessions, id string) {
	t.Helper()
	if err := sessions.End(t.Context(), id); err != nil {
		t.Errorf("세션 끝내기: %v", err)
	}
}

func checkAlive(t *testing.T, sessions httpapi.Sessions, id string, want bool) {
	t.Helper()
	if got, err := sessions.Alive(t.Context(), id); err != nil || got != want {
		t.Errorf("Alive = %v, %v, 원하는 값 = %v", got, err, want)
	}
}

func onlyEndedSessionStops(t *testing.T, sessions httpapi.Sessions) {
	one, two := startSession(t, sessions), startSession(t, sessions)
	checkAlive(t, sessions, one, true)
	checkAlive(t, sessions, two, true)
	endSession(t, sessions, one)
	checkAlive(t, sessions, one, false)
	checkAlive(t, sessions, two, true)
	endSession(t, sessions, one) // 이미 끝난 세션
	checkAlive(t, sessions, two, true)
}

func unknownSessionIsNotAlive(t *testing.T, sessions httpapi.Sessions) {
	id := startSession(t, sessions)
	for _, unknown := range []string{"", "x", id + "x"} {
		checkAlive(t, sessions, unknown, false)
		endSession(t, sessions, unknown)
	}
	checkAlive(t, sessions, id, true)
}

func watcherNeverMissesTheEnd(t *testing.T, sessions httpapi.Sessions) {
	for range 20 {
		id := startSession(t, sessions)
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			endSession(t, sessions, id)
		}()
		timeout := time.After(5 * time.Second)
		for {
			changed := sessions.Changed()
			alive, err := sessions.Alive(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if !alive {
				break
			}
			select {
			case <-changed:
			case <-timeout:
				t.Fatal("세션이 끝났는데 채널이 닫히지 않았다")
			}
		}
		<-ended
	}
}

func canceledSessionCallsChangeNothing(t *testing.T, sessions httpapi.Sessions) {
	id := startSession(t, sessions)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if made, err := sessions.Create(ctx); err == nil || made != "" {
		t.Errorf("Create = %q, %v", made, err)
	}
	if alive, err := sessions.Alive(ctx, id); err == nil || alive {
		t.Errorf("Alive = %v, %v", alive, err)
	}
	if err := sessions.End(ctx, id); err == nil {
		t.Error("End: 오류가 없다")
	}
	checkAlive(t, sessions, id, true)
}
