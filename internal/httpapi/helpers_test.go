package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/zzzinho/alfredo/internal/filestore"
	"github.com/zzzinho/alfredo/internal/home"
	"github.com/zzzinho/alfredo/internal/httpapi"
)

const testPassword = "correct horse battery"

func ptr[T any](v T) *T { return &v }

var (
	testLight = home.Device{
		ID: "1-1", NodeID: 1, Name: "거실 조명", Kind: home.KindLight, Online: true,
		State:   home.State{On: ptr(true), Brightness: ptr(80)},
		Actions: []home.ActionSpec{{Name: home.ActionOn}, {Name: home.ActionOff}},
	}
	testLock = home.Device{
		ID: "2-1", NodeID: 2, Name: "현관", Kind: home.KindLock, Online: true,
		State:   home.State{Lock: "locked"},
		Actions: []home.ActionSpec{},
	}
)

// fakeHome 은 devices 를 가진 집이다. err 를 넣으면 조작이 모두 그 오류로 실패한다.
type fakeHome struct {
	devices  []home.Device
	down     bool // 컨트롤러가 끊겨 있다
	unread   bool // 저장된 이름을 읽지 못했다
	err      error
	execute  func(ctx context.Context) error // 있으면 Execute 의 결과를 정한다
	executed []string                        // "<기기 ID> <Command JSON>"
	events   chan home.Event
	canceled chan struct{}
}

func newFakeHome() *fakeHome {
	return &fakeHome{
		devices:  []home.Device{testLight, testLock},
		events:   make(chan home.Event),
		canceled: make(chan struct{}),
	}
}

func (f *fakeHome) Snapshot() home.Snapshot {
	return home.Snapshot{
		Controller:  home.ControllerStatus{Connected: !f.down},
		Devices:     f.devices,
		Commissions: []home.Commission{},
	}
}

func (f *fakeHome) Ready() error {
	switch {
	case f.unread:
		return home.ErrStoreDown
	case f.down:
		return home.ErrControllerDown
	}
	return nil
}

func (f *fakeHome) Subscribe() (home.Snapshot, <-chan home.Event, func()) {
	return f.Snapshot(), f.events, func() { close(f.canceled) }
}

func (f *fakeHome) Find(_ context.Context, nameOrID string) (home.Device, error) {
	for _, d := range f.devices {
		if d.Name == nameOrID || string(d.ID) == nameOrID {
			return d, nil
		}
	}
	return home.Device{}, home.ErrNotFound
}

func (f *fakeHome) Execute(ctx context.Context, id home.DeviceID, cmd home.Command) error {
	if f.execute != nil {
		return f.execute(ctx)
	}
	if f.err != nil {
		return f.err
	}
	b, _ := json.Marshal(cmd)
	f.executed = append(f.executed, string(id)+" "+string(b))
	return nil
}

func (f *fakeHome) Rename(ctx context.Context, id home.DeviceID, name string) (home.Device, error) {
	d, err := f.Find(ctx, string(id))
	d.Name = name
	return d, err
}

func (f *fakeHome) RemoveNode(context.Context, uint64) error { return f.err }

func (f *fakeHome) Commission(string) (home.Commission, error) {
	return home.Commission{ID: "c1", Status: home.CommissionRunning}, f.err
}

func newHandler(t *testing.T, h httpapi.Home) http.Handler {
	t.Helper()
	return newHandlerAt(t, h, filepath.Join(t.TempDir(), "tokens.json"))
}

func newHandlerAt(t *testing.T, h httpapi.Home, tokensPath string) http.Handler {
	t.Helper()
	tokens, err := filestore.OpenTokens(tokensPath)
	if err != nil {
		t.Fatal(err)
	}
	return newHandlerWith(t, h, tokens, filestore.NewSessions())
}

func newHandlerWith(t *testing.T, h httpapi.Home, tokens httpapi.Tokens, sessions httpapi.Sessions) http.Handler {
	t.Helper()
	handler, err := httpapi.New(httpapi.Config{
		Home: h,
		Static: fstest.MapFS{
			"index.html":           {Data: []byte("<!doctype html><title>Alfredo</title>")},
			"css/app.css":          {Data: []byte("body{}")},
			"alfredo.shortcut":     {Data: []byte("AEA1")},
			"alfredo-on.shortcut":  {Data: []byte("AEA1")},
			"alfredo-off.shortcut": {Data: []byte("AEA1")},
			"font.woff2":           {Data: []byte("wOF2")},
		},
		Password: testPassword,
		Tokens:   tokens,
		Sessions: sessions,
	})
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

// do 는 "키: 값" 헤더를 붙여 요청 하나를 처리한다.
func do(h http.Handler, method, target, body string, headers ...string) *httptest.ResponseRecorder {
	return doContext(context.Background(), h, method, target, body, headers...)
}

func doContext(ctx context.Context, h http.Handler, method, target, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(ctx, method, target, strings.NewReader(body))
	for _, line := range headers {
		k, v, _ := strings.Cut(line, ": ")
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// login 은 세션 쿠키 헤더를 돌려준다.
func login(t *testing.T, h http.Handler) string {
	t.Helper()
	w := do(h, "POST", "/api/login", `{"password":"`+testPassword+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("로그인 = %d %s", w.Code, w.Body)
	}
	c := w.Result().Cookies()[0]
	return "Cookie: " + c.Name + "=" + c.Value
}

// issueToken 은 연결 토큰을 만들어 ID 와 Authorization 헤더를 돌려준다.
func issueToken(t *testing.T, h http.Handler, cookie string) (id, auth string) {
	t.Helper()
	w := do(h, "POST", "/api/tokens", `{"name":"iPhone"}`, cookie)
	if w.Code != http.StatusCreated {
		t.Fatalf("토큰 발급 = %d %s", w.Code, w.Body)
	}
	var body struct{ ID, Token string }
	decode(t, w.Body, &body)
	return body.ID, "Authorization: Bearer " + body.Token
}

func decode(t *testing.T, r io.Reader, v any) {
	t.Helper()
	if err := json.NewDecoder(r).Decode(v); err != nil {
		t.Fatal(err)
	}
}

func checkResponse(t *testing.T, w *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if w.Code != status || w.Body.String() != body {
		t.Errorf("응답 = %d %s\n원하는 값 = %d %s", w.Code, w.Body, status, body)
	}
}
