package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
)

const (
	webCommandTimeout = 10 * time.Second
	// 꺼진 기기를 지울 때 컨트롤러가 기기의 답을 기다린다.
	removeNodeTimeout = 30 * time.Second

	pingEvery       = 15 * time.Second
	sseWriteTimeout = 30 * time.Second // pingEvery 보다 길어야 한다
	sessionGrace    = time.Minute      // 로그인을 확인하지 못한 채 SSE 를 열어 두는 시간
)

func (s *server) listDevices(w http.ResponseWriter, _ *http.Request) error {
	return writeJSON(w, http.StatusOK, s.home.Snapshot())
}

func (s *server) commandDevice(w http.ResponseWriter, r *http.Request) error {
	var cmd home.Command
	if err := readJSON(w, r, &cmd); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), webCommandTimeout)
	defer cancel()
	if err := s.home.Execute(ctx, home.DeviceID(r.PathValue("id")), cmd); err != nil {
		return err
	}
	return writeOK(w)
}

func (s *server) renameDevice(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	d, err := s.home.Rename(r.Context(), home.DeviceID(r.PathValue("id")), body.Name)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, d)
}

func (s *server) removeNode(w http.ResponseWriter, r *http.Request) error {
	node, err := strconv.ParseUint(r.PathValue("node_id"), 10, 64)
	if err != nil {
		return &apiError{http.StatusBadRequest, "node_id 는 숫자여야 합니다"}
	}
	var names []string // 지운 뒤에는 이름을 알 수 없다
	for _, d := range s.home.Snapshot().Devices {
		if d.NodeID == node {
			names = append(names, d.Name)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), removeNodeTimeout)
	defer cancel()
	if err := s.home.RemoveNode(ctx, node); err != nil {
		return err
	}
	logEvent(r, "기기 삭제", "devices", logText(strings.Join(names, ", ")), "node", node)
	return writeOK(w)
}

func (s *server) startCommission(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Code string `json:"code"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	if body.Code == "" {
		return &apiError{http.StatusBadRequest, "페어링 코드를 넣어 주세요"}
	}
	c, err := s.home.Commission(body.Code)
	if err != nil {
		return &redactedError{err, body.Code}
	}
	logEvent(r, "기기 등록 시작", "commission", c.ID)
	return writeJSON(w, http.StatusAccepted, c)
}

func (s *server) events(w http.ResponseWriter, r *http.Request) error {
	// 채널을 먼저 받아야 확인하는 사이의 로그아웃을 놓치지 않는다.
	changed := s.sessions.Changed()
	if err := s.requireLogin(r); err != nil {
		return err
	}
	unchecked := time.NewTimer(sessionGrace)
	defer unchecked.Stop()
	stillLoggedIn := func() bool {
		changed = s.sessions.Changed()
		err := s.requireLogin(r)
		if err == nil {
			unchecked.Reset(sessionGrace)
			return true
		}
		if err == errNotLoggedIn {
			return false
		}
		s.logFailure(r, statusOf(err), err)
		return true // 계속 실패하면 unchecked 가 끝낸다
	}
	snap, events, cancel := s.home.Subscribe()
	defer cancel()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // nginx 가 모아서 보내지 않게 한다

	rc := http.NewResponseController(w)
	send := func(text string) bool {
		// 서버의 WriteTimeout 대신 보낼 때마다 새로 건다. 읽지 않는 클라이언트는 여기서 걸러진다.
		rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
		if _, err := fmt.Fprint(w, text); err != nil {
			return false
		}
		return rc.Flush() == nil
	}

	if !send(sseMessage("snapshot", snap)) {
		return nil
	}
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		var text string
		select {
		case <-r.Context().Done():
			return nil
		case <-unchecked.C:
			return nil
		case <-changed:
			if !stillLoggedIn() {
				return nil
			}
			continue
		case <-ping.C:
			if !stillLoggedIn() {
				return nil
			}
			text = ": ping\n\n"
		case e, ok := <-events:
			if !ok {
				return nil
			}
			text = sseEvent(e)
		}
		if !send(text) {
			return nil
		}
	}
}

func sseEvent(e home.Event) string {
	switch {
	case e.Device != nil:
		return sseMessage("device", e.Device)
	case e.Controller != nil:
		return sseMessage("controller", e.Controller)
	case e.Commission != nil:
		return sseMessage("commission", e.Commission)
	default:
		return sseMessage("device_removed", map[string]home.DeviceID{"id": e.Removed})
	}
}

func sseMessage(event string, v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // home 의 타입은 늘 JSON 으로 바뀐다
	}
	return "event: " + event + "\ndata: " + string(b) + "\n\n"
}
