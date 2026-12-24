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

	"github.com/zzzinho/alfredo/internal/jsonfile"
)

// subscriberBuffer 는 접속이 끊길 때처럼 모든 기기가 한꺼번에 바뀌어도 넘치지 않을 크기다.
const subscriberBuffer = 256

// Service 는 노드에서 기기 목록을 만들고, 달라진 기기를 구독자에게 알린다.
type Service struct {
	ctrl         Controller
	labelsPath   string
	pairingsPath string

	mu          sync.Mutex
	status      ControllerStatus
	nodes       map[uint64]Node
	fabric      uint64                         // 마지막으로 접속한 fabric
	names       map[uint64]map[DeviceID]string // fabric 별 이름. 지금 보이지 않는 기기의 것도 있다
	devices     []Device                       // status, nodes, names 에서 refresh 가 만든다
	pairings    map[uint64]map[uint64]string   // fabric 별, 노드를 등록한 코드의 지문
	commissions []Commission                   // 오래된 것부터
	starting    bool                           // 등록 작업을 만들기 전의 확인을 하고 있다
	subscribers map[chan Event]struct{}
}

func NewService(ctrl Controller, labelsPath, pairingsPath string) (*Service, error) {
	names := map[uint64]map[DeviceID]string{}
	if err := jsonfile.Load(labelsPath, &names); err != nil {
		return nil, fmt.Errorf("기기 이름 파일 읽기: %w", err)
	}
	if names == nil { // 파일 내용이 null
		names = map[uint64]map[DeviceID]string{}
	}
	pairings := map[uint64]map[uint64]string{}
	if err := jsonfile.Load(pairingsPath, &pairings); err != nil {
		return nil, fmt.Errorf("등록 기록 파일 읽기: %w", err)
	}
	if pairings == nil {
		pairings = map[uint64]map[uint64]string{}
	}
	return &Service{
		ctrl:         ctrl,
		labelsPath:   labelsPath,
		pairingsPath: pairingsPath,
		nodes:        map[uint64]Node{},
		names:        names,
		pairings:     pairings,
		subscribers:  map[chan Event]struct{}{},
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

func (s *Service) Find(_ context.Context, nameOrID string) (Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := NameKey(nameOrID)
	for _, d := range s.devices {
		if key == string(d.ID) || key == NameKey(d.Name) {
			return d.clone(), nil
		}
	}
	return Device{}, ErrNotFound
}

func (s *Service) Rename(_ context.Context, id DeviceID, name string) (Device, error) {
	name = cleanName(name)
	if name == "" {
		return Device{}, fmt.Errorf("%w. 이름을 입력해 주세요", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == id })
	if i < 0 {
		return Device{}, ErrNotFound
	}
	key := NameKey(name)
	if deviceIDShape.MatchString(key) {
		return Device{}, ErrNameTaken
	}
	for _, d := range s.devices {
		if d.ID != id && key == NameKey(d.Name) {
			return Device{}, ErrNameTaken
		}
	}
	own := maps.Clone(s.names[s.fabric])
	// 지금 보이지 않는 기기가 쓰던 이름이면 넘겨받는다. 그 기기는 돌아올 때 새 이름을 받는다.
	maps.DeleteFunc(own, func(_ DeviceID, other string) bool { return key == NameKey(other) })
	own[id] = name
	names := maps.Clone(s.names)
	names[s.fabric] = own
	if err := jsonfile.Save(s.labelsPath, names); err != nil {
		return Device{}, fmt.Errorf("기기 이름 저장: %w", err)
	}
	s.names = names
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
	names := s.names[s.fabric]
	devices, added := buildDevices(s.nodes, names, s.status.Connected)
	s.devices = devices
	if len(added) > 0 {
		maps.Copy(names, added)
		if err := jsonfile.Save(s.labelsPath, s.names); err != nil {
			slog.Error("새 기기의 이름을 저장하지 못함. 다시 켜면 이름이 바뀔 수 있음", "err", err)
		}
	}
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

// buildDevices 의 added 는 처음 본 기기에 정해 준 이름이다. 저장된 이름은 바꾸지 않는다.
func buildDevices(nodes map[uint64]Node, names map[DeviceID]string, connected bool) (devices []Device, added map[DeviceID]string) {
	added = map[DeviceID]string{}
	used := map[string]bool{}
	for _, name := range names {
		used[NameKey(name)] = true
	}
	for _, n := range slices.SortedFunc(maps.Values(nodes), func(a, b Node) int { return cmp.Compare(a.ID, b.ID) }) {
		endpoints := deviceEndpoints(n)
		for _, e := range endpoints {
			d := e.device(connected)
			d.Name = names[d.ID]
			if d.Name == "" {
				d.Name = unusedName(defaultName(n, d.Kind, len(endpoints) > 1), used)
				used[NameKey(d.Name)] = true
				if e.described() {
					added[d.ID] = d.Name
				}
			}
			devices = append(devices, d)
		}
	}
	return devices, added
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
	names := s.names[s.fabric]
	before := len(names)
	prefix := fmt.Sprintf("%d-", id)
	maps.DeleteFunc(names, func(d DeviceID, _ string) bool { return strings.HasPrefix(string(d), prefix) })
	if len(names) != before {
		if err := jsonfile.Save(s.labelsPath, s.names); err != nil {
			slog.Error("지운 기기의 이름을 파일에서 지우지 못함", "node", id, "err", err)
		}
	}
	if _, ok := s.pairings[s.fabric][id]; ok {
		delete(s.pairings[s.fabric], id)
		if err := jsonfile.Save(s.pairingsPath, s.pairings); err != nil {
			slog.Error("지운 기기의 등록 기록을 파일에서 지우지 못함", "node", id, "err", err)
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

func (h handler) Connected(info ControllerInfo, nodes []Node) {
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	h.s.setStatus(ControllerStatus{Connected: true, Version: info.Version})
	h.s.fabric = info.FabricID
	if h.s.names[info.FabricID] == nil {
		h.s.names[info.FabricID] = map[DeviceID]string{}
	}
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
