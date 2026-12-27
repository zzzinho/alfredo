package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
	"github.com/zzzinho/alfredo/internal/httpapi"
)

// stream 은 열린 SSE 연결이다. 읽은 것은 synctest.Wait 뒤에만 본다.
type stream struct {
	received strings.Builder
	ended    atomic.Bool
	leave    context.CancelFunc
}

func openStream(t *testing.T, h http.Handler, cookie string) *stream {
	t.Helper()
	srv := httptest.NewTestServer(t, h)
	srv.Config.ReadTimeout = 5 * time.Second
	srv.Config.WriteTimeout = 5 * time.Second
	ctx, cancel := context.WithCancel(t.Context())
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://alfredo.test/api/events", nil)
	req.Header.Set("Cookie", strings.TrimPrefix(cookie, "Cookie: "))
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("Content-Type = %q", got)
	}
	s := &stream{leave: cancel}
	go func() {
		defer resp.Body.Close()
		io.Copy(&s.received, resp.Body)
		s.ended.Store(true)
	}()
	synctest.Wait()
	return s
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestEventStream(t *testing.T) {
	controller := home.ControllerStatus{Connected: false}
	commission := home.Commission{ID: "c1", Status: home.CommissionFailed, Message: "시간 초과"}
	tests := []struct {
		name string
		act  func(f *fakeHome)
		want string
	}{
		{"기기가 바뀌면 전체를 보낸다", func(f *fakeHome) { f.events <- home.Event{Device: &testLock} }, "event: device\ndata: " + mustJSON(testLock) + "\n\n"},
		{"기기가 사라지면 ID 를 보낸다", func(f *fakeHome) { f.events <- home.Event{Removed: "2-1"} }, "event: device_removed\ndata: {\"id\":\"2-1\"}\n\n"},
		{"컨트롤러 상태를 보낸다", func(f *fakeHome) { f.events <- home.Event{Controller: &controller} }, "event: controller\ndata: {\"connected\":false}\n\n"},
		{"등록 진행을 보낸다", func(f *fakeHome) { f.events <- home.Event{Commission: &commission} }, "event: commission\ndata: " + mustJSON(commission) + "\n\n"},
		{"조용하면 15초마다 ping 을 보내고 서버 제한 시간에 끊기지 않는다", func(*fakeHome) { time.Sleep(45 * time.Second) }, strings.Repeat(": ping\n\n", 3)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fake := newFakeHome()
				h := newHandler(t, fake)
				s := openStream(t, h, login(t, h))
				tt.act(fake)
				synctest.Wait()

				want := "event: snapshot\ndata: " + mustJSON(fake.Snapshot()) + "\n\n" + tt.want
				if got := s.received.String(); got != want || s.ended.Load() {
					t.Errorf("끝남 = %v, 받은 것:\n%s\n원하는 값:\n%s", s.ended.Load(), got, want)
				}
			})
		})
	}
}

func TestEventStreamEnds(t *testing.T) {
	tests := []struct {
		name string
		act  func(f *fakeHome, h http.Handler, cookie string, s *stream)
	}{
		{"구독 채널이 닫히면", func(f *fakeHome, _ http.Handler, _ string, _ *stream) { close(f.events) }},
		{"클라이언트가 떠나면", func(_ *fakeHome, _ http.Handler, _ string, s *stream) { s.leave() }},
		{"로그아웃하면", func(_ *fakeHome, h http.Handler, c string, _ *stream) { do(h, "POST", "/api/logout", "", c) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fake := newFakeHome()
				h := newHandler(t, fake)
				cookie := login(t, h)
				s := openStream(t, h, cookie)
				tt.act(fake, h, cookie, s)
				synctest.Wait()

				select {
				case <-fake.canceled:
				default:
					t.Error("구독이 취소되지 않았다")
				}
				if !s.ended.Load() {
					t.Error("응답이 끝나지 않았다")
				}
			})
		})
	}
}

func TestEventStreamRechecksLogin(t *testing.T) {
	logout := func(s *flakyStores, id string) { s.Sessions.End(context.Background(), id) }
	tests := []struct {
		name     string
		loggedIn time.Duration // 로그인하고 이만큼 뒤에 연다
		mute     bool          // 세션이 끝났다는 알림이 빠진다
		act      func(s *flakyStores, id string)
		lasts    time.Duration // 이때까지 열려 있고
		endsBy   time.Duration // 이때는 끝나 있다. 0 이면 계속 열려 있다
	}{
		{"다른 로그인이 끝나도 유지된다", 0, false, func(s *flakyStores, _ string) {
			other, _ := s.Sessions.Create(context.Background())
			logout(s, other)
		}, 5 * time.Minute, 0},
		{"확인하는 사이에 로그아웃해도 바로 끝난다", 0, false, func(s *flakyStores, id string) {
			s.onNextAlive(func() { logout(s, id) })
			other, _ := s.Sessions.Create(context.Background())
			logout(s, other)
		}, 0, time.Nanosecond},
		{"로그아웃 알림이 빠져도 다음 ping 에 끝난다", 0, true, logout, 14 * time.Second, 15 * time.Second},
		{"로그인이 만료되면 다음 ping 에 끝난다", httpapi.SessionTTL - 20*time.Second, false, func(*flakyStores, string) {}, 29 * time.Second, 30 * time.Second},
		{"1분 동안 확인하지 못하면 끝난다", 0, false, func(s *flakyStores, _ string) { s.fail("Alive") }, 59 * time.Second, time.Minute},
		{"1분이 되기 전에 다시 확인하면 유지된다", 0, false, func(s *flakyStores, _ string) {
			s.fail("Alive")
			time.AfterFunc(40*time.Second, func() { s.fail("") })
		}, 5 * time.Minute, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				captureLogs(t)
				stores := newFlakyStores(t)
				stores.mute = tt.mute
				h := stores.handler(t, newFakeHome())
				cookie := login(t, h)
				time.Sleep(tt.loggedIn)
				s := openStream(t, h, cookie)
				tt.act(stores, strings.TrimPrefix(cookie, "Cookie: alfredo_session="))
				if tt.lasts > 0 {
					time.Sleep(tt.lasts)
					synctest.Wait()
					if s.ended.Load() {
						t.Fatalf("%v 안에 끝났다", tt.lasts)
					}
				}
				if tt.endsBy > 0 {
					time.Sleep(tt.endsBy - tt.lasts)
					synctest.Wait()
					if !s.ended.Load() {
						t.Errorf("%v 가 지나도 열려 있다", tt.endsBy)
					}
				}
			})
		})
	}
}
