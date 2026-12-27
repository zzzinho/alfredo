package home_test

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zzzinho/alfredo/internal/filestore"
	"github.com/zzzinho/alfredo/internal/home"
)

// sent 는 컨트롤러가 받은 명령이나 쓰기 하나다.
type sent struct {
	Node      uint64
	Endpoint  uint16
	Cluster   uint32
	Command   string // 쓰기면 빈 문자열
	Payload   string // JSON
	Attribute uint32
}

type fakeController struct {
	handler home.Handler // running 이 닫힌 뒤에 읽는다
	running chan struct{}

	mu         sync.Mutex
	sent       []sent
	removed    []uint64
	reply      error
	commission func(ctx context.Context, code string) (home.Node, error)
	reconnect  func()
	parse      func(ctx context.Context) (home.PairingCode, error) // nil 이면 testPairing
	node       func(ctx context.Context) (home.Node, error)        // nil 이면 노드가 없다고 답한다
}

func (f *fakeController) Run(ctx context.Context, h home.Handler) error {
	f.handler = h
	close(f.running)
	<-ctx.Done()
	return ctx.Err()
}

func (f *fakeController) Node(ctx context.Context, _ uint64) (home.Node, error) {
	if f.node != nil {
		return f.node(ctx)
	}
	return home.Node{}, home.ErrNotFound
}

func (f *fakeController) record(s sent, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	s.Payload = string(b)
	f.sent = append(f.sent, s)
	return f.reply
}

func (f *fakeController) Invoke(_ context.Context, node uint64, endpoint uint16, cluster uint32, command string, payload any) error {
	return f.record(sent{Node: node, Endpoint: endpoint, Cluster: cluster, Command: command}, payload)
}

func (f *fakeController) Write(_ context.Context, node uint64, endpoint uint16, cluster, attribute uint32, value any) error {
	return f.record(sent{Node: node, Endpoint: endpoint, Cluster: cluster, Attribute: attribute}, value)
}

func (f *fakeController) Reconnect() {
	if f.reconnect != nil {
		f.reconnect()
	}
}

func (f *fakeController) ParseCode(ctx context.Context, _ string) (home.PairingCode, error) {
	if f.parse != nil {
		return f.parse(ctx)
	}
	return testPairing, nil
}

func (f *fakeController) Commission(ctx context.Context, code string) (home.Node, error) {
	return f.commission(ctx, code)
}

func (f *fakeController) Remove(_ context.Context, node uint64) error {
	f.removed = append(f.removed, node)
	return f.reply
}

const (
	light      = 1
	lock       = 2
	thermostat = 3
	sensor     = 4
	plug       = 5
)

// testPairing 은 testCode 에 담긴 값이다.
var testPairing = home.PairingCode{ShortDiscriminator: 15, PIN: 20202021}

var testInfo = home.ControllerInfo{Version: "test", FabricID: 1}

// newService 의 컨트롤러는 아직 접속하지 않았다. dir 이 같으면 다시 켠 것이다.
func newService(t *testing.T, dir string) (*home.Service, *fakeController) {
	t.Helper()
	registry, err := filestore.NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	return launch(t, registry)
}

func launch(t *testing.T, registry home.Registry) (*home.Service, *fakeController) {
	t.Helper()
	ctrl := &fakeController{running: make(chan struct{})}
	s := home.NewService(ctrl, registry)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	<-ctrl.running
	return s, ctrl
}

// connected 는 저장된 이름을 읽은 뒤에 돌아온다. 새 기기의 이름이 정해지기는 기다리지 않는다.
func connected(t *testing.T, nodes ...home.Node) (*home.Service, *fakeController) {
	t.Helper()
	s, ctrl := newService(t, t.TempDir())
	ctrl.handler.Connected(testInfo, nodes)
	for s.Ready() != nil {
		time.Sleep(time.Millisecond)
	}
	return s, ctrl
}

// settled 는 synctest 안에서만 쓴다. 이름이 모두 정해진 뒤에 돌아온다.
func settled(t *testing.T, nodes ...home.Node) (*home.Service, *fakeController) {
	t.Helper()
	s, ctrl := connected(t, nodes...)
	synctest.Wait()
	return s, ctrl
}

// bubble 은 가짜 시계로 도는 하위 테스트다. synctest.Wait 가 저장소에 맡긴 일이 끝나기를 기다린다.
func bubble(t *testing.T, name string, f func(*testing.T)) {
	t.Helper()
	t.Run(name, func(t *testing.T) { synctest.Test(t, f) })
}

func readFixture(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("../../docs/research/fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

// fixtureNodes 는 get_nodes 로 실제로 받은 다섯 노드다.
func fixtureNodes(t *testing.T) []home.Node {
	t.Helper()
	var msg struct{ Result []home.Node }
	readFixture(t, "get_nodes.json", &msg)
	if len(msg.Result) != 5 {
		t.Fatalf("fixture 노드 %d개, 5개여야 한다", len(msg.Result))
	}
	return msg.Result
}

func fixtureNode(t *testing.T, id uint64) home.Node {
	t.Helper()
	nodes := fixtureNodes(t)
	i := slices.IndexFunc(nodes, func(n home.Node) bool { return n.ID == id })
	return nodes[i]
}

type attrs map[string]string

// node 는 attribute 를 JSON 원문으로 적은 켜진 노드다.
func node(id uint64, a attrs) home.Node {
	n := home.Node{ID: id, Available: true, Attributes: map[string]json.RawMessage{}}
	for path, raw := range a {
		n.Attributes[path] = json.RawMessage(raw)
	}
	return n
}

// with 는 attribute 를 덮어쓴 사본이다. 빈 문자열은 그 attribute 를 뺀다.
func with(n home.Node, a attrs) home.Node {
	n.Attributes = maps.Clone(n.Attributes)
	for path, raw := range a {
		if raw == "" {
			delete(n.Attributes, path)
		} else {
			n.Attributes[path] = json.RawMessage(raw)
		}
	}
	return n
}

func plugNamed(id uint64, product string) home.Node {
	return node(id, attrs{"0/40/3": `"` + product + `"`, "1/29/0": `[{"0":266,"1":5}]`, "1/6/0": "false"})
}

func names(s *home.Service) map[home.DeviceID]string {
	m := map[home.DeviceID]string{}
	for _, d := range s.Snapshot().Devices {
		m[d.ID] = d.Name
	}
	return m
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// drain 은 지금까지 온 이벤트를 짧은 문자열로 바꾼다.
func drain(events <-chan home.Event) []string {
	var got []string
	for {
		select {
		case e, ok := <-events:
			if !ok {
				return append(got, "닫힘")
			}
			got = append(got, describe(e))
		default:
			return got
		}
	}
}

func describe(e home.Event) string {
	switch {
	case e.Device != nil:
		online := "켜짐"
		if !e.Device.Online {
			online = "오프라인"
		}
		return string(e.Device.ID) + " " + e.Device.Name + " " + online
	case e.Controller != nil:
		if e.Controller.Connected {
			return "컨트롤러 연결"
		}
		return "컨트롤러 끊김"
	case e.Commission != nil:
		return "등록 " + string(e.Commission.Status)
	}
	return string(e.Removed) + " 삭제"
}
