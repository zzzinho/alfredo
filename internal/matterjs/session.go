package matterjs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/zzzinho/alfredo/internal/home"
)

const (
	// 기기 하나가 4~9KB 이고 start_listening 은 전체를 한 메시지로 준다. 라이브러리 기본값은 32KiB 다.
	readLimit = 16 << 20

	listenID = "listen"
)

// session 은 WebSocket 연결 하나의 수명이다.
type session struct {
	ctx  context.Context // 연결의 수명. 호출자의 ctx 와 다르다
	conn *websocket.Conn

	lastID atomic.Uint64
	done   chan struct{} // 읽기가 끝나면 닫힌다
	err    error         // done 이 닫힌 뒤에만 읽는다

	mu      sync.Mutex
	pending map[string]chan message
	events  []func(home.Handler)
	wake    chan struct{}
}

// serve 는 연결 하나를 열어 끊길 때까지 이벤트를 h 로 전달한다.
func (c *Client) serve(parent context.Context, h home.Handler) (connected bool, err error) {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	setup := time.AfterFunc(c.setupTimeout, func() { cancel(errors.New("서버가 노드 목록을 제시간에 주지 않았다")) })
	defer setup.Stop()

	conn, _, err := websocket.Dial(ctx, c.url, &websocket.DialOptions{HTTPClient: c.http})
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
		return false, fmt.Errorf("접속: %w", err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(readLimit)

	s := &session{
		ctx:     ctx,
		conn:    conn,
		done:    make(chan struct{}),
		pending: map[string]chan message{},
		wake:    make(chan struct{}, 1),
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() {
		err := s.read(func() {
			setup.Stop()
			c.session.Store(s)
			connected = true
		})
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
		c.session.Store(nil)
		s.err = err
		close(s.done)
		cancel(err)
	})
	wg.Go(func() {
		if err := s.keepAlive(c.pingInterval, c.pingTimeout); err != nil {
			cancel(err)
		}
	})

	for open := true; open; {
		select {
		case <-s.wake:
		case <-s.done:
			open = false
		}
		for _, deliver := range s.takeEvents() {
			deliver(h)
		}
	}
	if connected {
		h.Disconnected(s.err)
	}
	return connected, s.err
}

// read 는 연결이 끊길 때까지 메시지를 나눠 준다. Handler 를 직접 부르지 않으므로
// Handler 가 느려도 명령 응답은 계속 처리된다.
func (s *session) read(listening func()) error {
	info, err := s.next()
	if err != nil {
		return err
	}
	if info.SDKVersion == "" {
		return errors.New("첫 메시지가 서버 정보가 아니다")
	}
	if info.FabricID == 0 {
		return errors.New("서버 정보에 compressed_fabric_id 가 없다")
	}
	if err := s.send(listenID, "start_listening", struct{}{}); err != nil {
		return err
	}

	// 서버가 목록을 만든 뒤 응답보다 먼저 이벤트를 보낼 수 있다. 버리면 그 변화를 놓치므로
	// Connected 뒤로 미룬다. 이미 목록에 반영된 이벤트를 다시 전해도 마지막 값은 같다.
	var early []func(home.Handler)
	ready := false
	for {
		m, err := s.next()
		if err != nil {
			return err
		}
		switch {
		case m.Event != "":
			deliver, err := decodeEvent(m)
			if err != nil {
				// 건너뛰면 상태가 틀린 채 남는다. 다시 붙어 목록을 새로 받는다.
				return fmt.Errorf("이벤트 %s 해석: %w", m.Event, err)
			}
			if deliver == nil {
				continue
			}
			if ready {
				s.push(deliver)
			} else {
				early = append(early, deliver)
			}

		case m.MessageID == listenID:
			if m.ErrorCode != nil {
				return newServerError("start_listening", m)
			}
			var nodes []home.Node
			if err := json.Unmarshal(m.Result, &nodes); err != nil {
				return fmt.Errorf("노드 목록 해석: %w", err)
			}
			// Connected 를 받은 쪽이 바로 명령을 보낼 수 있어야 한다.
			listening()
			s.push(func(h home.Handler) {
				h.Connected(home.ControllerInfo{Version: info.SDKVersion, FabricID: info.FabricID}, nodes)
			})
			s.push(early...)
			ready = true

		default:
			s.resolve(m)
		}
	}
}

func (s *session) next() (message, error) {
	_, data, err := s.conn.Read(s.ctx)
	if err != nil {
		return message{}, fmt.Errorf("연결 끊김: %w", err)
	}
	var m message
	if err := json.Unmarshal(data, &m); err != nil {
		return message{}, fmt.Errorf("메시지 해석: %w", err)
	}
	return m, nil
}

func (s *session) call(ctx context.Context, command string, args any) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, callerError(command, err)
	}
	id := strconv.FormatUint(s.lastID.Add(1), 10)
	reply := make(chan message, 1)
	s.mu.Lock()
	s.pending[id] = reply
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
	}()

	if err := s.send(id, command, args); err != nil {
		return nil, err
	}
	select {
	case m := <-reply:
		return m.outcome(command)
	case <-ctx.Done():
		return nil, callerError(command, ctx.Err())
	case <-s.done:
		// 응답 직후 끊겼으면 둘 다 준비되어 있다. 실행된 명령을 실패로 알리지 않는다.
		select {
		case m := <-reply:
			return m.outcome(command)
		default:
			return nil, fmt.Errorf("%w: %s: %w", home.ErrControllerDown, command, s.err)
		}
	}
}

// send 는 호출자의 ctx 를 받지 않는다. 쓰는 도중 ctx 가 끝나면 라이브러리가 연결을 닫아
// 다른 명령까지 실패하기 때문이다.
func (s *session) send(id, command string, args any) error {
	data, err := json.Marshal(map[string]any{"message_id": id, "command": command, "args": args})
	if err != nil {
		return fmt.Errorf("%s 요청 만들기: %w", command, err)
	}
	if err := s.conn.Write(s.ctx, websocket.MessageText, data); err != nil {
		return fmt.Errorf("%w: %s: %w", home.ErrControllerDown, command, err)
	}
	return nil
}

// resolve 는 응답을 기다리는 호출에 넘긴다. 호출자가 이미 포기한 응답은 버린다.
func (s *session) resolve(m message) {
	s.mu.Lock()
	reply := s.pending[m.MessageID]
	delete(s.pending, m.MessageID)
	s.mu.Unlock()
	if reply != nil {
		reply <- m
	}
}

func (s *session) push(events ...func(home.Handler)) {
	s.mu.Lock()
	s.events = append(s.events, events...)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *session) takeEvents() []func(home.Handler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	events := s.events
	s.events = nil
	return events
}

// keepAlive 는 TCP 가 끊김을 알려 주지 않는 연결(잠든 호스트, 멈춘 서버)을 찾아낸다.
func (s *session) keepAlive(interval, timeout time.Duration) error {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return nil
		case <-tick.C:
		}
		ctx, cancel := context.WithTimeout(s.ctx, timeout)
		err := s.conn.Ping(ctx)
		cancel()
		if err != nil {
			return fmt.Errorf("서버가 ping 에 답하지 않는다: %w", err)
		}
	}
}

func callerError(command string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %s: %w", home.ErrTimeout, command, err)
	}
	return fmt.Errorf("%s: %w", command, err)
}
