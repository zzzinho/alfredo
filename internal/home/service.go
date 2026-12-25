package home

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"sync"
	"time"
	"unicode/utf8"
)

// subscriberBuffer 는 접속이 끊길 때처럼 모든 기기가 한꺼번에 바뀌어도 넘치지 않을 크기다.
const subscriberBuffer = 256

const nodeCheckTimeout = 5 * time.Second

// Service 는 노드에서 기기 목록을 만들고, 달라진 기기를 구독자에게 알린다.
type Service struct {
	ctrl     Controller
	registry Registry
	wake     chan struct{} // follow 가 할 일이 생겼다

	mu          sync.Mutex // 잡은 채로 ctrl 이나 registry 를 부르지 않는다
	status      ControllerStatus
	nodes       map[uint64]Node
	removed     map[uint64]bool // 지금 fabric 에서 지워진 노드
	fabric      uint64          // 마지막으로 접속한 fabric. 접속한 적이 없으면 0
	devices     []Device        // status, nodes, names 에서 refresh 가 만든다
	subscribers map[chan Event]struct{}

	// 아래 둘은 화면에 보여 줄 registry 의 사본이다.
	names       map[DeviceID]string // 지금 fabric 의 이름. 아직 읽지 못했으면 nil
	commissions []Commission        // 오래된 것부터
	edits       int                 // 이 앱이 사본을 고친 횟수
	outdated    bool                // 사본이 옛것일 수 있어 follow 가 다시 읽어야 한다

	chores []chore
	naming map[DeviceID]*byte // chores 에서 이름을 기다리는 기기
}

func NewService(ctrl Controller, registry Registry) *Service {
	return &Service{
		ctrl:        ctrl,
		registry:    registry,
		wake:        make(chan struct{}, 1),
		nodes:       map[uint64]Node{},
		removed:     map[uint64]bool{},
		naming:      map[DeviceID]*byte{},
		subscribers: map[chan Event]struct{}{},
	}
}

// Run 은 ctx 가 끝날 때까지 컨트롤러와 저장소의 변화를 받는다.
func (s *Service) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	wg.Go(func() { s.follow(ctx) })
	return s.ctrl.Run(ctx, handler{s})
}

// Ready 는 기기를 보여 주고 조작할 수 없는 이유다. 저장된 이름을 읽지 못했으면 ErrStoreDown, 컨트롤러가 끊겼으면 ErrControllerDown 이다.
func (s *Service) Ready() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.unread():
		return ErrStoreDown
	case !s.status.Connected:
		return ErrControllerDown
	}
	return nil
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

// Find 는 이름을 저장소에 묻는다. 사본으로 찾으면 다른 앱이 이름을 옮긴 직후 옛 기기가 움직인다.
func (s *Service) Find(ctx context.Context, nameOrID string) (Device, error) {
	key := NameKey(nameOrID)
	if deviceIDShape.MatchString(key) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.device(DeviceID(key))
	}
	s.mu.Lock()
	fabric, unread := s.fabric, s.unread()
	s.mu.Unlock()
	if key == "" || fabric == 0 {
		return Device{}, ErrNotFound
	}
	if unread {
		return Device{}, ErrStoreDown
	}
	id, err := s.registry.FindName(ctx, fabric, nameOrID)
	if err != nil {
		return Device{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fabric != fabric {
		return Device{}, ErrNotFound
	}
	d, err := s.device(id)
	if err == nil && NameKey(d.Name) != key {
		d.Name = cleanName(nameOrID) // 다른 앱이 옮긴 이름이 사본에는 아직 없다
	}
	return d, err
}

func (s *Service) Rename(ctx context.Context, id DeviceID, name string) (Device, error) {
	name = cleanName(name)
	if name == "" {
		return Device{}, fmt.Errorf("%w. 이름을 입력해 주세요", ErrInvalid)
	}
	if utf8.RuneCountInString(name) > maxName {
		return Device{}, fmt.Errorf("%w. 이름은 %d자까지 쓸 수 있습니다", ErrInvalid, maxName)
	}
	s.mu.Lock()
	fabric := s.fabric
	_, err := s.device(id)
	s.mu.Unlock()
	if err != nil {
		return Device{}, err
	}
	if deviceIDShape.MatchString(NameKey(name)) {
		return Device{}, ErrNameTaken
	}

	err = s.registry.Rename(ctx, fabric, id, name, "")
	if held, ok := errors.AsType[*NameHeldError](err); ok && s.isGone(ctx, fabric, held.Holder) {
		// 지금 없는 기기가 쓰던 이름은 넘겨받는다. 그 기기는 돌아올 때 새 이름을 받는다.
		err = s.registry.Rename(ctx, fabric, id, name, held.Holder)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// 답이 늦었으면 그사이 다른 앱이 바꾼 이름을 아래에서 옛 이름으로 덮고, 실패했다는 답만으로는 바뀌지 않았는지 모른다.
	s.outdated = true
	s.wakeUp()
	if s.fabric == fabric && s.removed[id.node()] {
		s.forgetNode(fabric, id.node()) // 지우기가 먼저 끝났으면 방금 쓴 이름이 남는다
	}
	if err != nil {
		return Device{}, err
	}
	if s.fabric != fabric {
		return Device{}, ErrNotFound
	}
	s.edits++
	delete(s.naming, id)
	if s.names != nil {
		key := NameKey(name)
		maps.DeleteFunc(s.names, func(_ DeviceID, other string) bool { return key == NameKey(other) })
		s.names[id] = name
		s.refresh()
	}
	return s.device(id)
}

// isGone 은 컨트롤러가 그 기기의 노드가 없다고 하거나, 준 노드에 그 기기가 없을 때만 true 다.
// 내 목록에 없는 것만으로는 모른다. 끊긴 것을 아직 모르는 동안 다른 앱에는 보일 수 있다.
func (s *Service) isGone(ctx context.Context, fabric uint64, id DeviceID) bool {
	s.mu.Lock()
	_, err := s.device(id)
	s.mu.Unlock()
	if err == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, nodeCheckTimeout)
	defer cancel()
	n, err := s.ctrl.Node(ctx, id.node())
	gone := errors.Is(err, ErrNotFound) || err == nil && lacksDevice(n, id)
	if err != nil && !gone {
		slog.Warn("이름을 쓰는 기기가 남아 있는지 확인하지 못해 넘겨받지 않음", "device", id, "err", err)
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return gone && s.fabric == fabric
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

// unread 는 지금 fabric 의 이름을 한 번도 읽지 못했는지다. 그동안 기기를 내지 않는다. 임시 이름을 다른 기기의 진짜 이름으로 알게 된다.
func (s *Service) unread() bool { return s.fabric != 0 && s.names == nil }

func (s *Service) device(id DeviceID) (Device, error) {
	if s.unread() {
		return Device{}, ErrStoreDown
	}
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == id })
	if i < 0 {
		return Device{}, ErrNotFound
	}
	return s.devices[i].clone(), nil
}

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
	var missing []unnamed
	s.devices = nil
	if !s.unread() {
		s.devices, missing = buildDevices(s.nodes, s.names, s.status.Connected)
	}
	// 끊긴 동안에는 이름을 정하지 않는다. 그사이 지워진 노드의 이름이 남을 수 있다.
	if s.status.Connected {
		for _, u := range missing {
			s.askName(u.id, u.node, u.base)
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

// unnamed 는 저장할 이름이 없는 기기다. 다 읽지 않은 노드의 기기는 들어가지 않는다.
type unnamed struct {
	id   DeviceID
	node uint64
	base string
}

// buildDevices 는 이름이 없는 기기에 임시 이름을 붙인다. 이름이 정해질 때까지 화면에만 쓴다.
func buildDevices(nodes map[uint64]Node, names map[DeviceID]string, connected bool) (devices []Device, missing []unnamed) {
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
				base := defaultName(n, d.Kind, len(endpoints) > 1)
				d.Name = UnusedName(base, used)
				used[NameKey(d.Name)] = true
				if e.described() {
					missing = append(missing, unnamed{d.ID, n.ID, base})
				}
			}
			devices = append(devices, d)
		}
	}
	return devices, missing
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
	delete(s.removed, n.ID)
}

// dropNode 는 같은 노드로 두 번 불려도 된다.
func (s *Service) dropNode(id uint64) {
	delete(s.nodes, id)
	s.removed[id] = true
	maps.DeleteFunc(s.names, func(d DeviceID, _ string) bool { return d.node() == id })
	maps.DeleteFunc(s.naming, func(d DeviceID, _ *byte) bool { return d.node() == id })
	s.forgetNode(s.fabric, id)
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
	clear(h.s.naming) // 목록에서 빠진 기기의 이름은 정하지 않는다. 남은 기기는 refresh 가 다시 맡긴다
	if h.s.fabric != info.FabricID {
		h.s.fabric = info.FabricID
		h.s.names = nil
		clear(h.s.removed)
		h.s.wakeUp()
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
	clear(h.s.naming)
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
