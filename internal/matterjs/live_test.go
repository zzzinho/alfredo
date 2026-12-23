package matterjs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
)

// liveHome 은 Handler 가 받은 변화로 현재 상태를 만든다. 실제 서비스가 하는 일과 같다.
type liveHome struct {
	updates chan func(*liveState)
	state   liveState
}

type liveState struct {
	version string // 끊겨 있으면 ""
	nodes   map[uint64]home.Node
}

func (h *liveHome) Connected(info home.ControllerInfo, nodes []home.Node) {
	h.updates <- func(s *liveState) {
		s.version, s.nodes = info.Version, map[uint64]home.Node{}
		for _, n := range nodes {
			s.nodes[n.ID] = n
		}
	}
}
func (h *liveHome) Disconnected(error) { h.updates <- func(s *liveState) { s.version = "" } }
func (h *liveHome) NodeChanged(n home.Node) {
	h.updates <- func(s *liveState) { s.nodes[n.ID] = n }
}
func (h *liveHome) NodeRemoved(id uint64) {
	h.updates <- func(s *liveState) { delete(s.nodes, id) }
}
func (h *liveHome) AttributeChanged(id uint64, path string, value json.RawMessage) {
	h.updates <- func(s *liveState) { s.nodes[id].Attributes[path] = value }
}

// await 는 조건이 맞을 때까지 변화를 반영하고 걸린 시간을 적는다.
func (h *liveHome) await(t *testing.T, what string, limit time.Duration, ok func(liveState) bool) {
	t.Helper()
	began := time.Now()
	deadline := time.After(limit)
	for !ok(h.state) {
		select {
		case update := <-h.updates:
			update(&h.state)
		case <-deadline:
			t.Fatalf("%s: %v 안에 일어나지 않았다", what, limit)
		}
	}
	t.Logf("%s: %v", what, time.Since(began).Round(time.Millisecond))
}

func (h *liveHome) awaitValue(t *testing.T, node uint64, path, want string) {
	t.Helper()
	h.await(t, path+" = "+want, 10*time.Second, func(s liveState) bool {
		return string(s.nodes[node].Attributes[path]) == want
	})
}

// TestLive 는 갓 띄운 compose.yml 환경에 대고 돈다. 서버를 내렸다 올린다.
//
//	docker compose up -d
//	ALFREDO_LIVE_MATTER_URL=ws://127.0.0.1:5580/ws ALFREDO_LIVE_SENSOR_URL=http://127.0.0.1:5581 go test -run TestLive -v ./internal/matterjs/
//	docker compose down -v
//
// 다른 compose 환경에 대고 돌릴 때는 COMPOSE_FILE 도 그 파일의 절대 경로로 준다.
func TestLive(t *testing.T) {
	url := os.Getenv("ALFREDO_LIVE_MATTER_URL")
	if url == "" {
		t.Skip("ALFREDO_LIVE_MATTER_URL 이 없다")
	}
	sensorURL := os.Getenv("ALFREDO_LIVE_SENSOR_URL")
	if sensorURL == "" {
		t.Fatal("ALFREDO_LIVE_SENSOR_URL 이 없다. 다른 환경의 센서를 바꾸지 않도록 같은 환경의 것을 적는다")
	}
	c, err := New(url, slog.New(slog.NewTextHandler(t.Output(), nil)))
	if err != nil {
		t.Fatal(err)
	}
	h := &liveHome{updates: make(chan func(*liveState), 10000)}
	start(t, c, h)
	h.await(t, "접속", 30*time.Second, func(s liveState) bool { return s.version != "" })
	t.Logf("서버 %s", h.state.version)

	timeout := func(d time.Duration) context.Context {
		ctx, cancel := context.WithTimeout(t.Context(), d)
		t.Cleanup(cancel)
		return ctx
	}
	succeed := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	ids := map[string]uint64{}
	for _, d := range []struct{ name, code string }{
		{"light", "34970112332"},
		{"lock", "24970112330"},
		{"thermostat", "14970112338"},
		{"sensor", "04970112335"},
		{"plug", "01693312333"},
	} {
		t.Run("등록 "+d.name, func(t *testing.T) {
			began := time.Now()
			node, err := c.Commission(timeout(150*time.Second), d.code)
			succeed(t, err)
			t.Logf("노드 %d, attribute %d개, %v", node.ID, len(node.Attributes), time.Since(began).Round(time.Millisecond))
			ids[d.name] = node.ID
			h.await(t, "Handler 에 도착", 10*time.Second, func(s liveState) bool { return s.nodes[node.ID].Available })
		})
	}
	if len(ids) != 5 {
		t.Fatalf("등록된 기기 = %v, want 5대", ids)
	}

	t.Run("조명을 켜고 밝기를 바꾼다", func(t *testing.T) {
		succeed(t, c.Invoke(timeout(10*time.Second), ids["light"], 1, 6, "On", nil))
		h.awaitValue(t, ids["light"], "1/6/0", "true")
		succeed(t, c.Invoke(timeout(10*time.Second), ids["light"], 1, 8, "MoveToLevelWithOnOff",
			map[string]any{"level": 60, "transitionTime": 0, "optionsMask": 0, "optionsOverride": 0}))
		h.awaitValue(t, ids["light"], "1/8/0", "60")
	})
	t.Run("플러그를 토글한다", func(t *testing.T) {
		succeed(t, c.Invoke(timeout(10*time.Second), ids["plug"], 1, 6, "Toggle", nil))
		h.awaitValue(t, ids["plug"], "1/6/0", "true")
	})
	t.Run("온도조절기의 목표 온도를 쓴다", func(t *testing.T) {
		succeed(t, c.Write(timeout(10*time.Second), ids["thermostat"], 1, 513, 18, 2250))
		h.awaitValue(t, ids["thermostat"], "1/513/18", "2250")
	})
	t.Run("센서 값이 바뀌면 알려 준다", func(t *testing.T) {
		resp, err := http.Post(sensorURL+"/temp/temperatureMeasurement/measuredValue", "", strings.NewReader("2380"))
		succeed(t, err)
		resp.Body.Close()
		h.awaitValue(t, ids["sensor"], "2/1026/0", "2380")
	})

	succeed(t, c.Write(timeout(10*time.Second), ids["lock"], 1, 257, 51, true)) // 원격 조작에 PIN 필요
	for _, tt := range []struct {
		name string
		call func() error
		want error
	}{
		{"없는 노드는 ErrNotFound", func() error { return c.Invoke(timeout(10*time.Second), 999, 1, 6, "On", nil) }, home.ErrNotFound},
		{"범위 밖 값은 ErrRejected", func() error { return c.Write(timeout(10*time.Second), ids["thermostat"], 1, 513, 18, 30000) }, home.ErrRejected},
		{"PIN 없는 잠금 해제는 ErrRejected", func() error { return c.Invoke(timeout(10*time.Second), ids["lock"], 1, 257, "UnlockDoor", nil) }, home.ErrRejected},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); !errors.Is(err, tt.want) {
				t.Errorf("오류 = %v, want %v", err, tt.want)
			} else {
				t.Log(err)
			}
		})
	}
	for name, code := range map[string]string{"체크섬이 틀린 코드": "34970112333", "숫자가 아닌 코드": "hello", "깨진 QR 코드": "MT:XXXX", "빈 코드": ""} {
		t.Run(name, func(t *testing.T) {
			_, err := c.Commission(timeout(10*time.Second), code)
			var failure *home.CommissionError
			if !errors.As(err, &failure) || failure.Reason != home.ReasonInvalidCode {
				t.Errorf("오류 = %v, want %s", err, home.ReasonInvalidCode)
			} else {
				t.Log(err)
			}
		})
	}

	compose := func(t *testing.T, args ...string) {
		t.Helper()
		cmd := exec.Command("docker", append([]string{"compose"}, args...)...)
		cmd.Dir = "../.."
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("docker compose %v: %v\n%s", args, err, out)
		}
	}
	allBack := func(s liveState) bool {
		for _, id := range ids {
			if s.version == "" || !s.nodes[id].Available {
				return false
			}
		}
		return true
	}
	for _, tt := range []struct {
		name string
		down []string
		up   []string
	}{
		{"restart", []string{"restart", "matter"}, nil},
		{"stop 과 start", []string{"stop", "matter"}, []string{"start", "matter"}},
	} {
		t.Run("서버를 "+tt.name+" 하면 대기 중인 명령이 끝나고 다시 붙는다", func(t *testing.T) {
			// 남은 기기가 없는 코드라 서버가 살아 있으면 120초 기다린다.
			result := make(chan error, 1)
			var failed time.Time
			go func() {
				_, err := c.Commission(timeout(150*time.Second), "01693312333")
				failed = time.Now()
				result <- err
			}()
			select {
			case err := <-result:
				t.Fatalf("서버를 내리기 전에 끝났다: %v", err)
			case <-time.After(2 * time.Second):
			}

			began := time.Now()
			compose(t, tt.down...)
			t.Logf("docker compose %s: %v", tt.down[0], time.Since(began).Round(time.Millisecond))
			select {
			case err := <-result:
				if !errors.Is(err, home.ErrControllerDown) {
					t.Errorf("대기 중이던 명령의 오류 = %v, want ErrControllerDown", err)
				}
				t.Logf("내리기 시작하고 %v 뒤 실패: %v", failed.Sub(began).Round(time.Millisecond), err)
			case <-time.After(5 * time.Second):
				t.Fatal("서버가 내려갔는데 명령이 끝나지 않는다")
			}
			h.await(t, "Handler 가 끊김을 앎", 5*time.Second, func(s liveState) bool { return s.version == "" })
			if tt.up != nil {
				if err := c.Invoke(timeout(10*time.Second), ids["plug"], 1, 6, "On", nil); !errors.Is(err, home.ErrControllerDown) {
					t.Errorf("꺼진 동안 보낸 명령의 오류 = %v, want ErrControllerDown", err)
				}
				compose(t, tt.up...)
			}
			h.await(t, "다섯 기기가 모두 돌아옴", 60*time.Second, allBack)
			succeed(t, c.Invoke(timeout(10*time.Second), ids["light"], 1, 6, "Toggle", nil))
		})
	}

	t.Run("노드를 지우면 목록에서 사라진다", func(t *testing.T) {
		succeed(t, c.Remove(timeout(30*time.Second), ids["plug"]))
		h.await(t, "사라짐", 10*time.Second, func(s liveState) bool { _, ok := s.nodes[ids["plug"]]; return !ok })
	})
}
