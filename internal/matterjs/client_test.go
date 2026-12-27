package matterjs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/zzzinho/alfredo/internal/home"
)

const (
	// compressed_fabric_id 는 실제로 받은 값이며 int64 를 넘는다.
	serverInfo = `{"fabric_id":1,"compressed_fabric_id":10487776089427418670,"schema_version":15,"sdk_version":"matter-server/1.6.2"}`
	oneNode    = `[{"node_id":7,"available":true,"attributes":{"1/6/0":false}}]`

	firstContact = "연결 matter-server/1.6.2@10487776089427418670 7(true,false)"

	// 실패할 때만 다 쓰는 넉넉한 시간이다.
	patience = 5 * time.Second
)

// peer 는 가짜 서버가 보는 연결 하나다.
type peer struct {
	t    *testing.T
	conn *websocket.Conn
}

type request struct {
	ID      string          `json:"message_id"`
	Command string          `json:"command"`
	Args    json.RawMessage `json:"args"`
}

func (p *peer) send(frame string) {
	_ = p.conn.Write(context.Background(), websocket.MessageText, []byte(frame))
}

// recv 는 연결이 끝나면 false 를 준다.
func (p *peer) recv() (request, bool) {
	_, data, err := p.conn.Read(context.Background())
	if err != nil {
		return request{}, false
	}
	var r request
	if err := json.Unmarshal(data, &r); err != nil {
		p.t.Errorf("요청이 JSON 이 아니다: %s", data)
	}
	return r, true
}

// reply 는 "result" 나 "error_code" 로 시작하는 나머지 필드를 받아 r 에 답한다.
func (p *peer) reply(r request, fields string) {
	p.send(fmt.Sprintf(`{"message_id":%q,%s}`, r.ID, fields))
}

func (p *peer) startListening(nodes string) {
	p.send(serverInfo)
	r, ok := p.recv()
	if !ok {
		return
	}
	if r.Command != "start_listening" {
		p.t.Errorf("첫 명령 = %q, want start_listening", r.Command)
	}
	p.reply(r, `"result":`+nodes)
}

// drain 은 클라이언트가 떠날 때까지 연결을 붙잡고 ping 에 답한다.
func (p *peer) drain() {
	for {
		if _, ok := p.recv(); !ok {
			return
		}
	}
}

// answer 는 모든 명령에 같은 응답을 준다.
func answer(fields string) func(*peer) {
	return func(p *peer) {
		p.startListening(oneNode)
		for {
			r, ok := p.recv()
			if !ok {
				return
			}
			p.reply(r, fields)
		}
	}
}

func fakeServer(t *testing.T, serve func(*peer)) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		serve(&peer{t, conn})
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

// journal 은 Handler 가 받은 호출을 한 줄씩 적는다.
type journal chan string

func (j journal) Connected(info home.ControllerInfo, nodes []home.Node) {
	line := fmt.Sprintf("연결 %s@%d", info.Version, info.FabricID)
	for _, n := range nodes {
		line += " " + describe(n)
	}
	j <- line
}
func (j journal) Disconnected(error)      { j <- "끊김" }
func (j journal) NodeChanged(n home.Node) { j <- "노드 " + describe(n) }
func (j journal) NodeRemoved(id uint64)   { j <- fmt.Sprintf("삭제 %d", id) }
func (j journal) AttributeChanged(id uint64, path string, value json.RawMessage) {
	j <- fmt.Sprintf("값 %d %s=%s", id, path, value)
}

func describe(n home.Node) string {
	return fmt.Sprintf("%d(%t,%s)", n.ID, n.Available, n.Attributes["1/6/0"])
}

func (j journal) expect(t *testing.T, want ...string) {
	t.Helper()
	for _, w := range want {
		select {
		case got := <-j:
			if got != w {
				t.Fatalf("Handler 호출 = %q, want %q", got, w)
			}
		case <-time.After(patience):
			t.Fatalf("%q 를 받지 못했다", w)
		}
	}
}

// start 는 Run 을 띄우고 테스트가 끝날 때 멈춘다.
func start(t *testing.T, c *Client, h home.Handler) {
	c.minBackoff = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); _ = c.Run(ctx, h) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(patience):
			t.Error("ctx 가 끝났는데 Run 이 돌아오지 않는다")
		}
	})
}

func newClient(url string) *Client {
	c, err := New(url, slog.New(slog.DiscardHandler))
	if err != nil {
		panic(err)
	}
	return c
}

func connect(t *testing.T, serve func(*peer)) (*Client, journal) {
	t.Helper()
	c, j := newClient(fakeServer(t, serve)), make(journal, 100)
	start(t, c, j)
	j.expect(t, firstContact)
	return c, j
}

func TestRunForwardsServerChanges(t *testing.T) {
	tests := []struct {
		name   string
		frames []string
		want   []string
	}{
		{
			name:   "추가된 노드를 전체 상태로 알린다",
			frames: []string{`{"event":"node_added","data":{"node_id":8,"available":true,"attributes":{"1/6/0":true}}}`},
			want:   []string{"노드 8(true,true)"},
		},
		{
			name:   "꺼진 노드를 갱신으로 알린다",
			frames: []string{`{"event":"node_updated","data":{"node_id":7,"available":false,"attributes":{"1/6/0":true}}}`},
			want:   []string{"노드 7(false,true)"},
		},
		{
			name:   "int64 를 넘는 노드 번호도 그대로 전한다",
			frames: []string{`{"event":"node_removed","data":18446744073709551615}`},
			want:   []string{"삭제 18446744073709551615"},
		},
		{
			name: "값 변화를 서버가 보낸 순서대로 전한다",
			frames: []string{
				`{"event":"attribute_updated","data":[7,"1/6/0",true]}`,
				`{"event":"attribute_updated","data":[7,"1/8/0",null]}`,
				`{"event":"attribute_updated","data":[7,"1/6/0",false]}`,
			},
			want: []string{"값 7 1/6/0=true", "값 7 1/8/0=null", "값 7 1/6/0=false"},
		},
		{
			name: "모르는 이벤트는 건너뛴다",
			frames: []string{
				`{"event":"node_event","data":{"node_id":7,"event_number":18446744073709551615}}`,
				`{"event":"node_removed","data":7}`,
			},
			want: []string{"삭제 7"},
		},
		{
			name:   "읽을 수 없는 변화가 오면 다시 붙어 목록을 새로 받는다",
			frames: []string{`{"event":"attribute_updated","data":[7]}`},
			want:   []string{"끊김", firstContact},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var connections atomic.Int32
			_, j := connect(t, func(p *peer) {
				p.startListening(oneNode)
				if connections.Add(1) == 1 {
					for _, f := range tt.frames {
						p.send(f)
					}
				}
				p.drain()
			})
			j.expect(t, tt.want...)
		})
	}
}

func TestRunKeepsChangesSentBeforeNodeList(t *testing.T) {
	_, j := connect(t, func(p *peer) {
		p.send(serverInfo)
		r, _ := p.recv()
		p.send(`{"event":"attribute_updated","data":[7,"1/6/0",true]}`)
		p.reply(r, `"result":`+oneNode)
		p.drain()
	})
	j.expect(t, "값 7 1/6/0=true")
}

func TestRunAcceptsLargeNodeList(t *testing.T) {
	// 큰 기기 100대 분량이다.
	padding := strings.Repeat("x", 900<<10)
	connect(t, func(p *peer) {
		p.startListening(`[{"node_id":7,"available":true,"attributes":{"1/6/0":false,"0/40/5":"` + padding + `"}}]`)
		p.drain()
	})
}

func TestRunRetriesUntilServerAppears(t *testing.T) {
	var attempts atomic.Int32
	began := time.Now()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) < 10 {
			http.Error(w, "아직", http.StatusServiceUnavailable)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		p := &peer{t, conn}
		p.startListening(oneNode)
		p.drain()
	}))
	t.Cleanup(srv.Close)

	c, j := newClient("ws"+strings.TrimPrefix(srv.URL, "http")), make(journal, 100)
	c.maxBackoff = 40 * time.Millisecond
	start(t, c, j)
	j.expect(t, firstContact)

	// 간격은 10, 20, 40, 40, … 으로 늘다가 멈춘다. 늘지 않으면 90ms, 상한이 없으면 5초가 넘는다.
	if took := time.Since(began); took < 300*time.Millisecond {
		t.Errorf("10번 시도에 %v 걸렸다. 간격이 늘지 않는다", took)
	}
}

func TestReconnectSkipsRetryDelay(t *testing.T) {
	var up atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			http.Error(w, "아직", http.StatusServiceUnavailable)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		p := &peer{t, conn}
		p.startListening(oneNode)
		p.drain()
	}))
	t.Cleanup(srv.Close)

	c, j := newClient("ws"+strings.TrimPrefix(srv.URL, "http")), make(journal, 100)
	c.Reconnect() // Run 전이나 접속한 뒤에 불러도 막히지 않는다
	start(t, c, j)
	time.Sleep(700 * time.Millisecond) // 10ms 부터 두 배씩 늘어 다음 시도까지 0.5초 넘게 남는다
	up.Store(true)
	began := time.Now()
	for c.session.Load() == nil && time.Since(began) < patience {
		c.Reconnect()
		time.Sleep(5 * time.Millisecond)
	}
	if took := time.Since(began); took > 300*time.Millisecond {
		t.Errorf("다시 접속하는 데 %v 걸렸다. 재시도 대기를 건너뛰지 않았다", took)
	}
	j.expect(t, firstContact)
	c.Reconnect()
}

// 이름을 fabric 별로 저장하므로, 어느 fabric 인지 모르면 남의 이름을 쓸 수 있다.
func TestRunRefusesServerWithoutFabric(t *testing.T) {
	var connections atomic.Int32
	connect(t, func(p *peer) {
		if connections.Add(1) == 1 {
			p.send(`{"schema_version":15,"sdk_version":"matter-server/1.6.2"}`)
			if r, ok := p.recv(); ok {
				p.reply(r, `"result":`+oneNode)
			}
		} else {
			p.startListening(oneNode)
		}
		p.drain()
	})
}

func TestNewRejectsRelativeSocketPath(t *testing.T) {
	if _, err := New("unix://run/ws.sock", slog.New(slog.DiscardHandler)); err == nil {
		t.Error("run 을 호스트로 읽을지 폴더로 읽을지 알 수 없는 주소를 받아들였다")
	}
}

func TestRunConnectsOverUnixSocketThatAppearsLater(t *testing.T) {
	dir, err := os.MkdirTemp("", "") // t.TempDir 은 테스트 이름이 들어가 소켓 경로 한도(103바이트)를 넘을 수 있다
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "ws.sock")
	c, j := newClient("unix://"+path), make(journal, 100)
	start(t, c, j)
	time.Sleep(50 * time.Millisecond) // 소켓이 없는 동안 몇 번 실패한다

	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws" {
			http.NotFound(w, r)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		p := &peer{t, conn}
		p.startListening(oneNode)
		p.drain()
	}))
	srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	j.expect(t, firstContact)
}

func TestDroppedConnection(t *testing.T) {
	tests := []struct {
		name string
		drop func(*peer)
	}{
		{"서버가 정상 종료했을 때", func(p *peer) { p.conn.Close(websocket.StatusNormalClosure, "") }},
		{"연결이 갑자기 끊겼을 때", func(p *peer) { p.conn.CloseNow() }},
		{"서버가 멈춰 ping 에 답하지 않을 때", func(p *peer) { <-p.t.Context().Done() }},
	}
	for _, tt := range tests {
		t.Run(tt.name+" 대기 중인 명령을 바로 끝내고 다시 붙는다", func(t *testing.T) {
			url := fakeServer(t, func(p *peer) {
				p.startListening(oneNode)
				if r, ok := p.recv(); ok && r.Command == "device_command" {
					tt.drop(p)
				}
			})
			c, j := newClient(url), make(journal, 100)
			c.pingInterval, c.pingTimeout = 50*time.Millisecond, 50*time.Millisecond
			start(t, c, j)
			j.expect(t, firstContact)

			ctx, cancel := context.WithTimeout(t.Context(), patience)
			defer cancel()
			if err := c.Invoke(ctx, 7, 1, 6, "On", nil); !errors.Is(err, home.ErrControllerDown) {
				t.Errorf("Invoke 오류 = %v, want ErrControllerDown", err)
			}
			j.expect(t, "끊김", firstContact)
		})
	}
}

func TestCommandWithoutConnectionFails(t *testing.T) {
	err := newClient("ws://127.0.0.1:1/ws").Invoke(t.Context(), 7, 1, 6, "On", nil)
	if !errors.Is(err, home.ErrControllerDown) {
		t.Errorf("오류 = %v, want ErrControllerDown", err)
	}
}

// blocked 는 첫 이벤트에서 release 가 닫힐 때까지 멈추는 Handler 다.
type blocked struct {
	journal
	release chan struct{}
}

func (b blocked) NodeRemoved(id uint64) { <-b.release; b.journal.NodeRemoved(id) }

func TestSlowHandlerDoesNotDelayCommands(t *testing.T) {
	url := fakeServer(t, func(p *peer) {
		p.startListening(oneNode)
		p.send(`{"event":"node_removed","data":1}`)
		for r, ok := p.recv(); ok; r, ok = p.recv() {
			p.send(`{"event":"node_removed","data":2}`)
			p.reply(r, `"result":null`)
		}
	})
	c, h := newClient(url), blocked{make(journal, 100), make(chan struct{})}
	start(t, c, h)
	h.expect(t, firstContact)

	ctx, cancel := context.WithTimeout(t.Context(), patience)
	defer cancel()
	err := c.Invoke(ctx, 7, 1, 6, "On", nil)
	close(h.release)
	if err != nil {
		t.Errorf("Handler 가 멈춘 동안 보낸 명령이 실패했다: %v", err)
	}
	h.expect(t, "삭제 1", "삭제 2")
}

func TestCommandsSendDocumentedRequests(t *testing.T) {
	tests := []struct {
		name    string
		call    func(context.Context, *Client) error
		command string
		args    string
	}{
		{
			name:    "값이 없는 명령은 빈 payload 를 보낸다",
			call:    func(ctx context.Context, c *Client) error { return c.Invoke(ctx, 7, 1, 6, "On", nil) },
			command: "device_command",
			args:    `{"cluster_id":6,"command_name":"On","endpoint_id":1,"node_id":7,"payload":{}}`,
		},
		{
			name: "큰 노드 번호와 payload 를 그대로 보낸다",
			call: func(ctx context.Context, c *Client) error {
				return c.Invoke(ctx, 18446744073709551615, 2, 8, "MoveToLevelWithOnOff", map[string]int{"level": 60})
			},
			command: "device_command",
			args:    `{"cluster_id":8,"command_name":"MoveToLevelWithOnOff","endpoint_id":2,"node_id":18446744073709551615,"payload":{"level":60}}`,
		},
		{
			name:    "쓰기는 endpoint/cluster/attribute 경로로 보낸다",
			call:    func(ctx context.Context, c *Client) error { return c.Write(ctx, 7, 1, 513, 18, 2200) },
			command: "write_attribute",
			args:    `{"attribute_path":"1/513/18","node_id":7,"value":2200}`,
		},
		{
			name: "등록은 네트워크에서만 120초 동안 찾는다",
			call: func(ctx context.Context, c *Client) error {
				_, err := c.Commission(ctx, "34970112332")
				return err
			},
			command: "commission_with_code",
			args:    `{"code":"34970112332","discovery_timeout_s":120,"network_only":true}`,
		},
		{
			name: "코드를 푼다",
			call: func(ctx context.Context, c *Client) error {
				_, err := c.ParseCode(ctx, "34970112332")
				return err
			},
			command: "parse_onboarding_payload",
			args:    `{"code":"34970112332"}`,
		},
		{
			name:    "노드를 지운다",
			call:    func(ctx context.Context, c *Client) error { return c.Remove(ctx, 7) },
			command: "remove_node",
			args:    `{"node_id":7}`,
		},
		{
			name: "노드를 묻는다",
			call: func(ctx context.Context, c *Client) error {
				_, err := c.Node(ctx, 18446744073709551615)
				return err
			},
			command: "get_node",
			args:    `{"node_id":18446744073709551615}`,
		},
	}
	results := map[string]string{
		"device_command":       `null`,
		"write_attribute":      `[{"Path":{"EndpointId":1,"ClusterId":513,"AttributeId":18},"Status":0}]`,
		"commission_with_code": `{"node_id":9,"available":true,"attributes":{}}`,
		"remove_node":          `null`,
		"get_node":             `{"node_id":18446744073709551615,"available":false,"attributes":{}}`,

		"parse_onboarding_payload": `{"type":"manual","short_discriminator":15,"setup_pin_code":20202021}`,
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := make(chan request, 1)
			c, _ := connect(t, func(p *peer) {
				p.startListening(oneNode)
				if r, ok := p.recv(); ok {
					got <- r
					p.reply(r, `"result":`+results[r.Command])
				}
				p.drain()
			})
			if err := tt.call(t.Context(), c); err != nil {
				t.Fatalf("오류 = %v", err)
			}
			if r := <-got; r.Command != tt.command || string(r.Args) != tt.args {
				t.Errorf("요청 = %s %s\nwant   %s %s", r.Command, r.Args, tt.command, tt.args)
			}
		})
	}
}

func TestResponsesMatchRequestsOutOfOrder(t *testing.T) {
	c, _ := connect(t, func(p *peer) {
		p.startListening(oneNode)
		first, _ := p.recv()
		second, _ := p.recv()
		for _, r := range []request{second, first} {
			var args struct {
				Code string `json:"code"`
			}
			_ = json.Unmarshal(r.Args, &args)
			p.reply(r, fmt.Sprintf(`"result":{"node_id":%s}`, args.Code))
		}
		p.drain()
	})
	errs := make(chan error, 2)
	for code, want := range map[string]uint64{"11": 11, "22": 22} {
		go func() {
			node, err := c.Commission(t.Context(), code)
			if err == nil && node.ID != want {
				err = fmt.Errorf("코드 %s 의 응답 = 노드 %d", code, node.ID)
			}
			errs <- err
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}

func TestCommandFailures(t *testing.T) {
	invoke := func(c *Client) error { return c.Invoke(context.Background(), 7, 1, 6, "On", nil) }
	write := func(c *Client) error { return c.Write(context.Background(), 7, 1, 513, 18, 99999) }
	sentinels := []error{home.ErrNotFound, home.ErrRejected, home.ErrTimeout, home.ErrControllerDown}
	tests := []struct {
		name  string
		call  func(*Client) error
		reply string
		want  error // nil 이면 위 어느 것도 아닌 오류
	}{
		{"없는 노드는 ErrNotFound", invoke, `"error_code":5,"details":"Node 999 does not exist"`, home.ErrNotFound},
		{"기기가 거부하면 오류 코드가 0 이어도 ErrRejected", invoke, `"error_code":0,"details":"Failure (code 1)","status":1`, home.ErrRejected},
		{"쓰기 거부는 성공 응답의 Status 로 알아챈다", write, `"result":[{"Path":{"EndpointId":1,"ClusterId":513,"AttributeId":18},"Status":135}]`, home.ErrRejected},
		{"상태가 없는 쓰기 결과는 성공으로 보지 않는다", write, `"result":[{}]`, nil},
		{"기기가 답하지 않았다는 서버 오류를 성공으로 보지 않는다", invoke, `"error_code":0,"details":"Peer did not acknowledge our message"`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := connect(t, answer(tt.reply))
			err := tt.call(c)
			if err == nil {
				t.Fatal("오류가 없다")
			}
			for _, s := range sentinels {
				if errors.Is(err, s) != (s == tt.want) {
					t.Errorf("오류 = %v, want %v", err, tt.want)
				}
			}
		})
	}
}

// 없다고 답한 때에만 없는 것이다. 모르는 것을 없다고 하면 살아 있는 기기의 이름을 빼앗는다.
func TestNode(t *testing.T) {
	unknown := errors.New("")
	tests := []struct {
		name  string
		serve func(*peer)
		want  error // unknown 이면 ErrNotFound 가 아닌 오류
	}{
		{"꺼진 노드도 있는 것이다", answer(`"result":{"node_id":7,"available":false,"attributes":{"0/29/3":[1]}}`), nil},
		{"서버가 없다고 답했다", answer(`"error_code":5,"details":"Node 7 does not exist"`), home.ErrNotFound},
		{"다른 이유의 실패로는 알 수 없다", answer(`"error_code":0,"details":"Operation aborted"`), unknown},
		{"답하기 전에 끊기면 알 수 없다", func(p *peer) { p.startListening(oneNode); p.recv() }, unknown},
		{"읽을 수 없는 답으로는 알 수 없다", answer(`"result":[]`), unknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := connect(t, tt.serve)
			n, err := c.Node(t.Context(), 7)
			if (err == nil) != (tt.want == nil) || errors.Is(err, home.ErrNotFound) != (tt.want == home.ErrNotFound) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
			if err == nil && (n.ID != 7 || n.Available || string(n.Attributes["0/29/3"]) != "[1]") {
				t.Errorf("노드 = %+v", n)
			}
		})
	}
}

func TestCallerContextEndsOnlyItsOwnCommand(t *testing.T) {
	tests := []struct {
		name string
		ctx  func(context.Context) (context.Context, context.CancelFunc)
		want error
	}{
		{"제한 시간이 지나면 ErrTimeout", func(ctx context.Context) (context.Context, context.CancelFunc) {
			return context.WithTimeout(ctx, 30*time.Millisecond)
		}, home.ErrTimeout},
		{"취소하면 context.Canceled", func(ctx context.Context) (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(ctx)
			time.AfterFunc(30*time.Millisecond, cancel)
			return ctx, cancel
		}, context.Canceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := connect(t, func(p *peer) {
				p.startListening(oneNode)
				ignored, _ := p.recv()
				r, _ := p.recv()
				p.reply(ignored, `"result":null`)
				p.reply(r, `"result":null`)
				p.drain()
			})
			ctx, cancel := tt.ctx(t.Context())
			defer cancel()
			if err := c.Invoke(ctx, 7, 1, 6, "On", nil); !errors.Is(err, tt.want) {
				t.Errorf("오류 = %v, want %v", err, tt.want)
			}
			if err := c.Invoke(t.Context(), 7, 1, 6, "Off", nil); err != nil {
				t.Errorf("같은 연결의 다음 명령이 실패했다: %v", err)
			}
		})
	}
}

func TestCommissionFailures(t *testing.T) {
	tests := []struct {
		name  string
		code  string
		reply string
		want  home.CommissionReason
	}{
		{"코드의 체크섬이 틀림", "34970112333", `"error_code":8,"details":"Invalid pairing code: Invalid checksum","reason":"invalid-payload"`, home.ReasonInvalidCode},
		{"이유 없이 인자 오류로만 온 잘못된 코드", "34970112333", `"error_code":8,"details":"bad code 34970112333"`, home.ReasonInvalidCode},
		{"기기를 찾지 못함", "34970112332", `"error_code":1,"details":"none","reason":"not-discovered"`, home.ReasonNotDiscovered},
		{"비밀번호가 다름", "34970112332", `"error_code":1,"details":"none","reason":"passcode-mismatch"`, home.ReasonWrongPasscode},
		{"기기에 연결하지 못함", "34970112332", `"error_code":1,"details":"none","reason":"timeout"`, home.ReasonTimeout},
		{"인증서를 믿을 수 없음", "34970112332", `"error_code":1,"details":"none","reason":"attestation-rejected"`, home.ReasonAttestation},
		{"처음 보는 이유", "MT:-24J0KQS02GF0648G00", `"error_code":1,"details":"MT:-24J0KQS02GF0648G00 failed","reason":"brand-new"`, home.ReasonOther},
		{"구분 기호를 뗀 코드가 설명에 섞임", "3497-011-2332", `"error_code":7,"details":"could not process 34970112332"`, home.ReasonOther},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := connect(t, answer(tt.reply))
			_, err := c.Commission(t.Context(), tt.code)
			var failure *home.CommissionError
			if !errors.As(err, &failure) {
				t.Fatalf("오류 = %v, want *home.CommissionError", err)
			}
			if failure.Reason != tt.want {
				t.Errorf("Reason = %q, want %q", failure.Reason, tt.want)
			}
			for _, secret := range []string{tt.code, "34970112332", "34970112333", "-24J0KQS02GF0648G00"} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("오류에 페어링 코드가 남았다: %v", err)
				}
			}
		})
	}
}

// 같은 기기의 두 코드는 값이 같아야 이미 등록한 기기를 알아볼 수 있다.
func TestParseCode(t *testing.T) {
	tests := []struct {
		name  string
		reply string
	}{
		{"숫자 코드", `"result":{"type":"manual","short_discriminator":15,"setup_pin_code":20202021}`},
		{"QR 코드", `"result":{"type":"qr","payloads":[{"version":0,"vendor_id":65521,"product_id":32769,"discriminator":3841,"setup_pin_code":20202021}]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := connect(t, answer(tt.reply))
			want := home.PairingCode{ShortDiscriminator: 15, PIN: 20202021}
			if got, err := c.ParseCode(t.Context(), "34970112332"); err != nil || got != want {
				t.Errorf("got %+v, %v, want %+v", got, err, want)
			}
		})
	}
}

func TestParseCodeFailures(t *testing.T) {
	const pin = "20202021"
	tests := []struct {
		name  string
		reply string
		want  home.CommissionReason // 빈 문자열이면 *CommissionError 가 아니다
	}{
		{"검사 숫자가 틀린 코드", `"error_code":8,"details":"Invalid pairing code: 34970112332","reason":"invalid-payload"`, home.ReasonInvalidCode},
		{"명령을 모르는 서버를 잘못된 코드로 보지 않는다", `"error_code":9,"details":"Unknown command"`, home.ReasonOther},
		{"PIN 이 없는 응답", `"result":{"type":"manual","short_discriminator":15}`, ""},
		{"읽을 수 없는 응답", `"result":{"setup_pin_code":` + pin + `.5}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := connect(t, answer(tt.reply))
			_, err := c.ParseCode(t.Context(), "34970112332")
			if err == nil {
				t.Fatal("오류가 없다")
			}
			var reason home.CommissionReason
			if failure, ok := errors.AsType[*home.CommissionError](err); ok {
				reason = failure.Reason
			}
			if reason != tt.want {
				t.Errorf("오류 = %v, want %q", err, tt.want)
			}
			if strings.Contains(err.Error(), "34970112332") || strings.Contains(err.Error(), pin) {
				t.Errorf("오류에 페어링 코드가 남았다: %v", err)
			}
		})
	}
}
