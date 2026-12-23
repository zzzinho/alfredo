package home

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"

	"golang.org/x/text/unicode/norm"

	"github.com/zzzinho/alfredo/internal/jsonfile"
)

// subscriberBuffer 는 접속이 끊길 때처럼 모든 기기가 한꺼번에 바뀌어도 넘치지 않을 크기다.
const subscriberBuffer = 256

// Service 는 노드에서 기기 목록을 만들고, 달라진 기기를 구독자에게 알린다.
type Service struct {
	ctrl       Controller
	labelsPath string

	mu          sync.Mutex
	status      ControllerStatus
	nodes       map[uint64]Node
	labels      map[DeviceID]string // 사용자가 정한 이름
	devices     []Device            // status, nodes, labels 에서 refresh 가 만든다
	commissions []Commission        // 오래된 것부터
	subscribers map[chan Event]struct{}
}

func NewService(ctrl Controller, labelsPath string) (*Service, error) {
	labels := map[DeviceID]string{}
	if err := jsonfile.Load(labelsPath, &labels); err != nil {
		return nil, fmt.Errorf("기기 이름 파일 읽기: %w", err)
	}
	if labels == nil { // 파일 내용이 null
		labels = map[DeviceID]string{}
	}
	return &Service{
		ctrl:        ctrl,
		labelsPath:  labelsPath,
		nodes:       map[uint64]Node{},
		labels:      labels,
		subscribers: map[chan Event]struct{}{},
	}, nil
}

// Run 은 ctx 가 끝날 때까지 컨트롤러의 변화를 받는다.
func (s *Service) Run(ctx context.Context) error {
	return s.ctrl.Run(ctx, handler{s})
}

func (s *Service) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshot()
}

func (s *Service) Subscribe() (Snapshot, <-chan Event, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan Event, subscriberBuffer)
	s.subscribers[ch] = struct{}{}
	cancel := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.unsubscribe(ch)
	}
	return s.snapshot(), ch, cancel
}

func (s *Service) Find(nameOrID string) (Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := nameKey(nameOrID)
	for _, d := range s.devices {
		if key == string(d.ID) || key == nameKey(d.Name) {
			return d.clone(), nil
		}
	}
	return Device{}, ErrNotFound
}

func (s *Service) Rename(id DeviceID, name string) (Device, error) {
	name = norm.NFC.String(strings.TrimSpace(name))
	if name == "" {
		return Device{}, fmt.Errorf("%w. 이름을 입력해 주세요", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == id })
	if i < 0 {
		return Device{}, ErrNotFound
	}
	key := nameKey(name)
	for _, d := range s.devices {
		if key == string(d.ID) || d.ID != id && key == nameKey(d.Name) {
			return Device{}, ErrNameTaken
		}
	}
	labels := maps.Clone(s.labels)
	labels[id] = name
	if err := jsonfile.Save(s.labelsPath, labels); err != nil {
		return Device{}, fmt.Errorf("기기 이름 저장: %w", err)
	}
	s.labels = labels
	s.refresh()
	return s.devices[i].clone(), nil // 이름은 순서를 바꾸지 않는다
}

func (s *Service) RemoveNode(ctx context.Context, node uint64) error {
	s.mu.Lock()
	connected := s.status.Connected
	_, known := s.nodes[node]
	s.mu.Unlock()
	if !connected {
		return ErrControllerDown
	}
	if !known {
		return ErrNotFound
	}
	if err := s.ctrl.Remove(ctx, node); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropNode(node)
	return nil
}

// 아래 메서드는 mu 를 잡고 부른다.

func (s *Service) snapshot() Snapshot {
	snap := Snapshot{
		Controller:  s.status,
		Devices:     make([]Device, len(s.devices)),
		Commissions: make([]Commission, len(s.commissions)),
	}
	for i, d := range s.devices {
		snap.Devices[i] = d.clone()
	}
	for i, c := range s.commissions {
		snap.Commissions[i] = c.clone()
	}
	return snap
}

// refresh 는 기기 목록을 다시 만들고 달라진 기기만 알린다.
func (s *Service) refresh() {
	old := make(map[DeviceID]Device, len(s.devices))
	for _, d := range s.devices {
		old[d.ID] = d
	}
	s.devices = buildDevices(s.nodes, s.labels, s.status.Connected)
	var changed []Device
	for _, d := range s.devices {
		if before, ok := old[d.ID]; !ok || !reflect.DeepEqual(before, d) {
			changed = append(changed, d)
		}
		delete(old, d.ID)
	}
	for _, id := range slices.Sorted(maps.Keys(old)) {
		s.publish(Event{Removed: id})
	}
	for _, d := range changed {
		s.publish(Event{Device: &d})
	}
}

func buildDevices(nodes map[uint64]Node, labels map[DeviceID]string, connected bool) []Device {
	var devices []Device
	for _, n := range slices.SortedFunc(maps.Values(nodes), func(a, b Node) int { return cmp.Compare(a.ID, b.ID) }) {
		endpoints := deviceEndpoints(n)
		for _, e := range endpoints {
			d := e.device(connected)
			d.Name = defaultName(n, d.Kind, len(endpoints) > 1)
			devices = append(devices, d)
		}
	}
	assignNames(devices, labels)
	return devices
}

func (s *Service) setStatus(status ControllerStatus) {
	if s.status == status {
		return
	}
	s.status = status
	s.publish(Event{Controller: &status})
}

func (s *Service) putNode(n Node) {
	n.Attributes = maps.Clone(n.Attributes)
	if n.Attributes == nil {
		n.Attributes = map[string]json.RawMessage{}
	}
	s.nodes[n.ID] = n
}

// dropNode 는 같은 노드로 두 번 불려도 된다.
func (s *Service) dropNode(id uint64) {
	delete(s.nodes, id)
	before := len(s.labels)
	prefix := fmt.Sprintf("%d-", id)
	maps.DeleteFunc(s.labels, func(d DeviceID, _ string) bool { return strings.HasPrefix(string(d), prefix) })
	if len(s.labels) != before {
		if err := jsonfile.Save(s.labelsPath, s.labels); err != nil {
			slog.Error("지운 기기의 이름을 파일에서 지우지 못함", "node", id, "err", err)
		}
	}
	s.refresh()
}

// publish 는 기다리지 않는다. 버퍼가 찬 구독자는 다시 구독해야 한다.
func (s *Service) publish(e Event) {
	for ch := range s.subscribers {
		select {
		case ch <- e.clone():
		default:
			s.unsubscribe(ch)
		}
	}
}

func (s *Service) unsubscribe(ch chan Event) {
	if _, ok := s.subscribers[ch]; ok {
		delete(s.subscribers, ch)
		close(ch)
	}
}

// clone 은 구독자끼리 같은 포인터를 나눠 갖지 않게 한다.
func (e Event) clone() Event {
	if e.Device != nil {
		e.Device = new(e.Device.clone())
	}
	if e.Commission != nil {
		e.Commission = new(e.Commission.clone())
	}
	e.Controller = clonePtr(e.Controller)
	return e
}

// handler 는 컨트롤러에게만 보이는 Service 의 면이다.
type handler struct{ s *Service }

func (h handler) Connected(version string, nodes []Node) {
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	h.s.setStatus(ControllerStatus{Connected: true, Version: version})
	// 목록에서 빠진 노드의 저장된 이름은 남긴다. 잠깐 빠진 것일 수 있다.
	clear(h.s.nodes)
	for _, n := range nodes {
		h.s.putNode(n)
	}
	h.s.refresh()
}

func (h handler) Disconnected(err error) {
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	if h.s.status.Connected {
		slog.Warn("Matter 컨트롤러 연결 끊김", "err", err)
	}
	h.s.setStatus(ControllerStatus{})
	h.s.refresh()
}

func (h handler) NodeChanged(n Node) {
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	h.s.putNode(n)
	h.s.refresh()
}

func (h handler) NodeRemoved(id uint64) {
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	h.s.dropNode(id)
}

func (h handler) AttributeChanged(node uint64, path string, value json.RawMessage) {
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	n, ok := h.s.nodes[node]
	if !ok {
		return
	}
	n.Attributes[path] = slices.Clone(value)
	h.s.refresh()
}
