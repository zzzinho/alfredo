// Package filestore 는 앱의 기록을 데이터 폴더의 JSON 파일과 메모리에 둔다. 앱 하나만 쓸 수 있다.
package filestore

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
	"github.com/zzzinho/alfredo/internal/jsonfile"
)

const commissionHistory = 10

// Registry 는 이름과 등록 기록을 파일에, 등록 작업을 메모리에 둔다.
//
// Rename 만 파일에 쓰지 못하면 실패한다. 나머지는 사용자가 시킨 저장이 아니라서 메모리에 남기고 로그로 알린다.
// 다음에 저장할 때 함께 쓰인다.
type Registry struct {
	labelsPath   string
	pairingsPath string

	mu          sync.Mutex
	names       map[uint64]map[home.DeviceID]string // fabric 별
	pairings    map[uint64]map[uint64]string        // fabric 별, 노드를 등록한 코드의 지문
	commissions []home.Commission                   // 오래된 것부터
	reserved    reservation
	changed     chan struct{}
}

// reservation 은 등록할 자리다. id 가 비어 있으면 아무도 잡지 않았다.
type reservation struct {
	id      string
	expires time.Time
}

var _ home.Registry = (*Registry)(nil)

func NewRegistry(dir string) (*Registry, error) {
	r := &Registry{
		labelsPath:   filepath.Join(dir, "labels.json"),
		pairingsPath: filepath.Join(dir, "pairings.json"),
		changed:      make(chan struct{}),
	}
	if err := jsonfile.Load(r.labelsPath, &r.names); err != nil {
		return nil, fmt.Errorf("기기 이름 파일 읽기: %w", err)
	}
	if err := jsonfile.Load(r.pairingsPath, &r.pairings); err != nil {
		return nil, fmt.Errorf("등록 기록 파일 읽기: %w", err)
	}
	// 파일이 없거나 내용이 null
	if r.names == nil {
		r.names = map[uint64]map[home.DeviceID]string{}
	}
	if r.pairings == nil {
		r.pairings = map[uint64]map[uint64]string{}
	}
	return r, nil
}

func (r *Registry) Names(_ context.Context, fabric uint64) (map[home.DeviceID]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	names := map[home.DeviceID]string{}
	maps.Copy(names, r.names[fabric])
	return names, nil
}

func (r *Registry) NameDevice(_ context.Context, fabric uint64, id home.DeviceID, base string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if name := r.names[fabric][id]; name != "" {
		return name, nil
	}
	used := map[string]bool{}
	for _, name := range r.names[fabric] {
		used[home.NameKey(name)] = true
	}
	name := home.UnusedName(base, used)
	if r.names[fabric] == nil {
		r.names[fabric] = map[home.DeviceID]string{}
	}
	r.names[fabric][id] = name
	if err := jsonfile.Save(r.labelsPath, r.names); err != nil {
		slog.Error("새 기기의 이름을 저장하지 못함. 다시 켜면 이름이 바뀔 수 있음", "err", err)
	}
	r.notify()
	return name, nil
}

func (r *Registry) Rename(_ context.Context, fabric uint64, id home.DeviceID, name string, evict home.DeviceID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	own := map[home.DeviceID]string{}
	maps.Copy(own, r.names[fabric])
	if holder, ok := holderOf(own, name); ok && holder != id {
		if holder != evict {
			return &home.NameHeldError{Holder: holder}
		}
		delete(own, holder)
	}
	own[id] = name
	names := maps.Clone(r.names)
	names[fabric] = own
	if err := jsonfile.Save(r.labelsPath, names); err != nil {
		return fmt.Errorf("기기 이름 저장: %w", err)
	}
	r.names = names
	r.notify()
	return nil
}

func (r *Registry) FindName(_ context.Context, fabric uint64, name string) (home.DeviceID, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id, ok := holderOf(r.names[fabric], name); ok {
		return id, nil
	}
	return "", home.ErrNotFound
}

func holderOf(names map[home.DeviceID]string, name string) (home.DeviceID, bool) {
	key := home.NameKey(name)
	for id, other := range names {
		if key == home.NameKey(other) {
			return id, true
		}
	}
	return "", false
}

func (r *Registry) ForgetNode(_ context.Context, fabric uint64, node uint64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	names := r.names[fabric]
	before := len(names)
	prefix := fmt.Sprintf("%d-", node)
	maps.DeleteFunc(names, func(id home.DeviceID, _ string) bool { return strings.HasPrefix(string(id), prefix) })
	if len(names) != before {
		if err := jsonfile.Save(r.labelsPath, r.names); err != nil {
			slog.Error("지운 기기의 이름을 파일에서 지우지 못함", "node", node, "err", err)
		}
		r.notify()
	}
	if _, ok := r.pairings[fabric][node]; ok {
		delete(r.pairings[fabric], node)
		if err := jsonfile.Save(r.pairingsPath, r.pairings); err != nil {
			slog.Error("지운 기기의 등록 기록을 파일에서 지우지 못함", "node", node, "err", err)
		}
	}
	return nil
}

func (r *Registry) SavePairing(_ context.Context, fabric uint64, node uint64, fingerprint string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pairings[fabric] == nil {
		r.pairings[fabric] = map[uint64]string{}
	}
	r.pairings[fabric][node] = fingerprint
	if err := jsonfile.Save(r.pairingsPath, r.pairings); err != nil {
		slog.Error("등록 기록을 저장하지 못함. 다시 켜면 이미 등록한 기기인지 미리 알 수 없음", "node", node, "err", err)
	}
	return nil
}

func (r *Registry) PairedNodes(_ context.Context, fabric uint64, fingerprint string) ([]uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var nodes []uint64
	for node, f := range r.pairings[fabric] {
		if f == fingerprint {
			nodes = append(nodes, node)
		}
	}
	return nodes, nil
}

func (r *Registry) ReserveCommission(_ context.Context, id string, lease time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expire()
	if r.reserved.id != "" {
		return home.ErrCommissionBusy
	}
	r.reserved = reservation{id, time.Now().Add(lease)}
	return nil
}

func (r *Registry) ReleaseCommission(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.reserved.id == id && r.indexOf(id) < 0 {
		r.reserved = reservation{}
	}
	return nil
}

func (r *Registry) SaveCommission(_ context.Context, c home.Commission) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expire()
	if c.ID != r.reserved.id {
		return nil
	}
	c.DeviceIDs = slices.Clone(c.DeviceIDs)
	if i := r.indexOf(c.ID); i >= 0 {
		r.commissions[i] = c
	} else {
		r.commissions = append(r.commissions, c)
		r.commissions = r.commissions[max(0, len(r.commissions)-commissionHistory):]
	}
	if c.Status != home.CommissionRunning {
		r.reserved = reservation{}
	}
	r.notify()
	return nil
}

func (r *Registry) Commissions(context.Context) ([]home.Commission, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expire()
	all := slices.Clone(r.commissions)
	for i := range all {
		all[i].DeviceIDs = slices.Clone(all[i].DeviceIDs)
	}
	return all, nil
}

func (r *Registry) Changed() <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.changed
}

// 아래 메서드는 mu 를 잡고 부른다.

func (r *Registry) notify() {
	close(r.changed)
	r.changed = make(chan struct{})
}

// expire 는 lease 가 지난 자리를 풀고, 돌던 작업은 결과를 모르는 것으로 끝낸다.
func (r *Registry) expire() {
	if r.reserved.id == "" || time.Now().Before(r.reserved.expires) {
		return
	}
	if i := r.indexOf(r.reserved.id); i >= 0 {
		r.commissions[i].Status = home.CommissionFailed
		r.commissions[i].Message = home.CommissionLost
	}
	r.reserved = reservation{}
}

func (r *Registry) indexOf(id string) int {
	return slices.IndexFunc(r.commissions, func(c home.Commission) bool { return c.ID == id })
}
