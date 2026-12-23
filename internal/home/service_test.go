package home_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/zzzinho/alfredo/internal/home"
)

func mustUnmarshal(t *testing.T, s string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(s), v); err != nil {
		t.Fatal(err)
	}
}

func TestSubscriberEvents(t *testing.T) {
	a, b := plugNamed(1, "P"), plugNamed(2, "P")
	offline := b
	offline.Available = false
	tests := []struct {
		name string
		do   func(*home.Service, home.Handler)
		want []string
	}{
		{"달라진 기기만 알린다", func(_ *home.Service, h home.Handler) { h.AttributeChanged(1, "1/6/0", []byte("true")) }, []string{"1-1 P 켜짐"}},
		{"같은 값은 알리지 않는다", func(_ *home.Service, h home.Handler) { h.AttributeChanged(1, "1/6/0", []byte("false")) }, nil},
		{"화면에 없는 attribute 는 알리지 않는다", func(_ *home.Service, h home.Handler) { h.AttributeChanged(1, "0/51/1", []byte("7")) }, nil},
		{"모르는 노드의 변화는 무시한다", func(_ *home.Service, h home.Handler) { h.AttributeChanged(9, "1/6/0", []byte("true")) }, nil},
		{"꺼진 기기를 알린다", func(_ *home.Service, h home.Handler) { h.NodeChanged(offline) }, []string{"2-1 P 2 오프라인"}},
		{"새 노드를 알린다", func(_ *home.Service, h home.Handler) { h.NodeChanged(plugNamed(3, "Q")) }, []string{"3-1 Q 켜짐"}},
		{"삭제로 이름이 바뀐 기기도 알린다", func(_ *home.Service, h home.Handler) { h.NodeRemoved(1) }, []string{"1-1 삭제", "2-1 P 켜짐"}},
		{"이름 바꾸기로 이름이 바뀐 다른 기기도 알린다", func(s *home.Service, _ home.Handler) { s.Rename("1-1", "거실") }, []string{"1-1 거실 켜짐", "2-1 P 켜짐"}},
		{"끊기면 모두 오프라인이 된다", func(_ *home.Service, h home.Handler) { h.Disconnected(errors.New("EOF")) },
			[]string{"컨트롤러 끊김", "1-1 P 오프라인", "2-1 P 2 오프라인"}},
		{"다시 붙으면 새 목록으로 맞춘다", func(_ *home.Service, h home.Handler) {
			h.Disconnected(errors.New("EOF"))
			h.Disconnected(errors.New("connection refused"))
			h.Connected("test", []home.Node{b, plugNamed(3, "Q")})
		}, []string{"컨트롤러 끊김", "1-1 P 오프라인", "2-1 P 2 오프라인", "컨트롤러 연결", "1-1 삭제", "2-1 P 켜짐", "3-1 Q 켜짐"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, ctrl := connected(t, a, b)
			_, events, cancel := s.Subscribe()
			defer cancel()
			tt.do(s, ctrl.handler)
			if got := drain(events); !slices.Equal(got, tt.want) {
				t.Errorf("\n got %q\nwant %q", got, tt.want)
			}
		})
	}
}

// 실제로 받은 이벤트를 흘려 넣고 마지막 상태를 본다.
func TestRecordedEvents(t *testing.T) {
	var recorded []struct {
		Event string
		Data  json.RawMessage
	}
	readFixture(t, "events.json", &recorded)
	s, ctrl := connected(t, fixtureNodes(t)...)
	for _, e := range recorded {
		switch e.Event {
		case "attribute_updated":
			var data []json.RawMessage
			var id uint64
			var path string
			mustUnmarshal(t, string(e.Data), &data)
			mustUnmarshal(t, string(data[0]), &id)
			mustUnmarshal(t, string(data[1]), &path)
			ctrl.handler.AttributeChanged(id, path, data[2])
		case "node_added", "node_updated":
			var n home.Node
			mustUnmarshal(t, string(e.Data), &n)
			ctrl.handler.NodeChanged(n)
		case "node_removed":
			var id uint64
			mustUnmarshal(t, string(e.Data), &id)
			ctrl.handler.NodeRemoved(id)
		}
	}
	want := map[home.DeviceID]string{
		"1-1": `{"on":false,"brightness":1,"color_temp":4000,"color":{"hue":113,"saturation":87}}`,
		"2-1": `{"lock":"unlocked"}`,
		"3-1": `{"heating_target":21.5,"temperature":0}`,
		"4-1": `{"contact":"open"}`,
		"4-2": `{"temperature":22.35}`,
		"4-3": `{"humidity":45}`,
	}
	got := map[home.DeviceID]string{}
	for _, d := range s.Snapshot().Devices {
		got[d.ID] = toJSON(t, d.State)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %v\nwant %v", got, want)
	}
}

// 스냅샷에 이벤트를 차례로 덮으면 언제 구독했든 실제 상태와 같아야 한다.
func TestSubscribeMissesNothing(t *testing.T) {
	s, ctrl := connected(t, node(1, attrs{"1/1026/0": "0"}))
	const last = 200 // 구독자 버퍼보다 작다
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			snap, events, cancel := s.Subscribe()
			defer cancel()
			seen := *snap.Devices[0].State.Temperature
			for seen != last {
				e, ok := <-events
				if !ok {
					t.Error("채널이 닫혔다")
					return
				}
				next := *e.Device.State.Temperature
				if next != seen+1 {
					t.Errorf("%v 다음에 %v 가 왔다", seen, next)
					return
				}
				seen = next
			}
		})
	}
	for i := 1; i <= last; i++ {
		ctrl.handler.AttributeChanged(1, "1/1026/0", []byte(strconv.Itoa(i*100)))
	}
	wg.Wait()
}

func TestSlowSubscriberIsDropped(t *testing.T) {
	s, ctrl := connected(t, node(1, attrs{"1/1026/0": "0"}))
	_, slow, cancelSlow := s.Subscribe()
	_, fast, cancelFast := s.Subscribe()
	const changes = 5000
	for i := 1; i <= changes; i++ {
		ctrl.handler.AttributeChanged(1, "1/1026/0", []byte(strconv.Itoa(i))) // 막히면 테스트가 끝나지 않는다
		if e, ok := <-fast; !ok || *e.Device.State.Temperature != float64(i)/100 {
			t.Fatalf("빠른 구독자가 %d번째 변화를 놓쳤다", i)
		}
	}
	received := 0
	for range slow { // 닫히지 않으면 끝나지 않는다
		received++
	}
	if received == 0 || received >= changes {
		t.Errorf("느린 구독자가 %d개를 받았다", received)
	}
	cancelSlow() // 이미 빠진 구독도 취소할 수 있다
	cancelFast()
	cancelFast()
	ctrl.handler.NodeRemoved(1)
	if got := drain(fast); !slices.Equal(got, []string{"닫힘"}) {
		t.Errorf("취소한 뒤에 %q 가 왔다", got)
	}
}

func TestRemoveNode(t *testing.T) {
	tests := []struct {
		name    string
		node    uint64
		reply   error
		down    bool
		want    error
		removed []uint64
		events  []string
	}{
		{"성공하면 이벤트를 기다리지 않고 뺀다", sensor, nil, false, nil, []uint64{sensor}, []string{"4-1 삭제", "4-2 삭제", "4-3 삭제"}},
		{"실패하면 남긴다", sensor, home.ErrTimeout, false, home.ErrTimeout, []uint64{sensor}, nil},
		{"없는 노드", 99, nil, false, home.ErrNotFound, nil, nil},
		{"컨트롤러가 끊겼다", sensor, nil, true, home.ErrControllerDown, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, ctrl := connected(t, fixtureNodes(t)...)
			ctrl.reply = tt.reply
			if tt.down {
				ctrl.handler.Disconnected(errors.New("EOF"))
			}
			_, events, cancel := s.Subscribe()
			defer cancel()
			if err := s.RemoveNode(t.Context(), tt.node); !errors.Is(err, tt.want) {
				t.Errorf("err=%v, want %v", err, tt.want)
			}
			if !slices.Equal(ctrl.removed, tt.removed) {
				t.Errorf("컨트롤러가 지운 노드 %v, want %v", ctrl.removed, tt.removed)
			}
			if got := drain(events); !slices.Equal(got, tt.events) {
				t.Errorf("\n got %q\nwant %q", got, tt.events)
			}
			if tt.want == nil {
				ctrl.handler.NodeRemoved(tt.node)
				if got := drain(events); got != nil {
					t.Errorf("뒤늦은 node_removed 에 %q 를 알렸다", got)
				}
			}
		})
	}
}

// scribble 은 v 에서 닿는 모든 포인터와 슬라이스의 내용을 지운다.
func scribble(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			scribble(v.Elem())
			v.Elem().SetZero()
		}
	case reflect.Slice:
		for i := range v.Len() {
			scribble(v.Index(i))
			v.Index(i).SetZero()
		}
	case reflect.Struct:
		for _, f := range v.Fields() {
			if f.CanSet() {
				scribble(f)
			}
		}
	}
}

func TestCallersCannotChangeState(t *testing.T) {
	s, ctrl := connected(t, fixtureNodes(t)...)
	_, first, cancelFirst := s.Subscribe()
	defer cancelFirst()
	_, second, cancelSecond := s.Subscribe()
	defer cancelSecond()
	ctrl.handler.AttributeChanged(light, "1/6/0", []byte("true"))
	want := toJSON(t, s.Snapshot())

	snap := s.Snapshot()
	scribble(reflect.ValueOf(&snap).Elem())
	for _, id := range []string{"1-1", "3-1", "4-2", "4-3"} {
		d, err := s.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		scribble(reflect.ValueOf(&d).Elem())
	}
	e := <-first
	scribble(reflect.ValueOf(&e).Elem())

	if got := toJSON(t, s.Snapshot()); got != want {
		t.Errorf("내부 상태가 바뀌었다\n got %s\nwant %s", got, want)
	}
	if e := <-second; e.Device.ID != "1-1" || !*e.Device.State.On {
		t.Error("다른 구독자의 이벤트가 바뀌었다")
	}
}

func TestSnapshotBeforeConnection(t *testing.T) {
	s, _ := newService(t, filepath.Join(t.TempDir(), "labels.json"))
	if got, want := toJSON(t, s.Snapshot()), `{"controller":{"connected":false},"devices":[],"commissions":[]}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
