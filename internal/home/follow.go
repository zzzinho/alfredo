package home

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"
)

const (
	// storeTimeout 은 저장소를 한 번 부르고 기다리는 시간이다.
	storeTimeout = 1500 * time.Millisecond

	minRetry = 500 * time.Millisecond
	maxRetry = 10 * time.Second
)

// chore 는 컨트롤러의 변화 때문에 저장소에 할 일이다. 순서가 바뀌면 지운 기기의 이름이 되살아난다.
type chore struct {
	fabric  uint64
	node    uint64
	forgets bool // ForgetNode 인지
	do      func(ctx context.Context) error
}

// follow 는 ctx 가 끝날 때까지 chores 를 차례로 하고, 저장소가 바뀌면 다시 읽는다.
// 저장소를 기다리는 것은 이 goroutine 이라서, 저장소가 멈춰도 기기 상태는 갱신된다.
func (s *Service) follow(ctx context.Context) {
	var changed <-chan struct{}
	stale, delay := true, minRetry
	for {
		if s.needsRead() {
			stale = true
		}
		if stale {
			changed = s.registry.Changed() // 읽기보다 먼저 받아야 그 사이의 변화를 놓치지 않는다
		}
		err := s.doChores(ctx)
		if stale {
			readErr := s.readRegistry(ctx)
			stale = readErr != nil
			if err == nil {
				err = readErr
			}
		}
		if ctx.Err() != nil {
			return
		}
		var again <-chan time.Time
		if err != nil {
			slog.Warn("이름과 등록 기록을 저장소와 맞추지 못함. 다시 시도함", "err", err, "retry_in", delay)
			again = time.After(delay)
			delay = min(delay*2, maxRetry)
		} else {
			delay = minRetry
			if left, ok := s.leaseLeft(); ok {
				again = time.After(left)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
			stale = true
		case <-again:
			stale = true
		case <-s.wake:
		}
	}
}

// doChores 는 실패한 일에서 멈춘다. 그 일은 다음에 다시 한다.
func (s *Service) doChores(ctx context.Context) error {
	for {
		s.mu.Lock()
		if len(s.chores) == 0 {
			s.mu.Unlock()
			return nil
		}
		c := s.chores[0]
		s.mu.Unlock()

		if err := callStore(ctx, c.do); err != nil {
			return err
		}
		s.mu.Lock()
		s.chores = slices.Delete(s.chores, 0, 1)
		s.mu.Unlock()
	}
}

func callStore(ctx context.Context, do func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	return do(ctx)
}

// readRegistry 는 읽는 동안 이 앱이 바꾼 것이 있으면 다시 읽는다. 바꾸기 전에 읽은 값으로 되돌리지 않기 위해서다.
func (s *Service) readRegistry(ctx context.Context) error {
	for {
		s.mu.Lock()
		fabric, edits := s.fabric, s.edits
		s.mu.Unlock()

		var names map[DeviceID]string
		var commissions []Commission
		err := callStore(ctx, func(ctx context.Context) (err error) {
			if fabric != 0 {
				if names, err = s.registry.Names(ctx, fabric); err != nil {
					return err
				}
			}
			commissions, err = s.registry.Commissions(ctx)
			return err
		})
		if err != nil {
			return err
		}
		if s.adopt(fabric, edits, names, commissions) {
			return nil
		}
	}
}

// adopt 는 읽은 값이 이미 옛것이면 쓰지 않고 false 를 준다.
func (s *Service) adopt(fabric uint64, edits int, names map[DeviceID]string, commissions []Commission) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fabric != s.fabric || edits != s.edits {
		return false
	}
	if fabric != 0 {
		s.names = map[DeviceID]string{} // 비어 있어도 읽은 것이다
		maps.Copy(s.names, names)
		s.refresh()
	}
	old := s.commissions
	s.commissions = commissions
	for _, c := range commissions {
		i := slices.IndexFunc(old, func(o Commission) bool { return o.ID == c.ID })
		if i < 0 || !c.sameAs(old[i]) {
			s.publish(Event{Commission: &c})
		}
	}
	return true
}

// needsRead 는 알림이 없어도 다시 읽어야 하는지다. 읽기에 실패하면 follow 가 기억한다.
func (s *Service) needsRead() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	outdated := s.outdated
	s.outdated = false
	return outdated || s.fabric != 0 && s.names == nil
}

// leaseLeft 는 도는 등록이 있을 때 그 lease 가 지날 때까지 남은 시간이다.
// StartedAt 은 다른 앱의 시계일 수 있어서 1초와 lease 사이로 자른다.
func (s *Service) leaseLeft() (time.Duration, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.commissions, func(c Commission) bool { return c.Status == CommissionRunning })
	if i < 0 {
		return 0, false
	}
	left := time.Until(s.commissions[i].StartedAt.Add(commissionLease))
	return min(max(left, time.Second), commissionLease), true
}

// 아래 메서드는 mu 를 잡고 부른다.

func (s *Service) addChore(c chore) {
	s.chores = append(s.chores, c)
	s.wakeUp()
}

func (s *Service) wakeUp() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// askName 은 기기의 이름을 정하는 일을 한 번만 맡긴다.
func (s *Service) askName(id DeviceID, node uint64, base string) {
	if s.naming[id] != nil {
		return
	}
	fabric, ticket := s.fabric, new(byte)
	s.naming[id] = ticket
	s.addChore(chore{fabric: fabric, node: node, do: func(ctx context.Context) error {
		if !s.stillNaming(id, ticket) {
			return nil
		}
		name, err := s.registry.NameDevice(ctx, fabric, id, base)
		if err != nil {
			return err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.naming[id] == ticket { // 그사이 기기가 지워지거나 사용자가 이름을 바꾸지 않았다
			delete(s.naming, id)
			s.names[id] = name
			s.refresh()
		}
		return nil
	}})
}

func (s *Service) stillNaming(id DeviceID, ticket *byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.naming[id] == ticket
}

func (s *Service) forgetNode(fabric, node uint64) {
	s.addChore(chore{fabric: fabric, node: node, forgets: true, do: func(ctx context.Context) error {
		return s.registry.ForgetNode(ctx, fabric, node)
	}})
}

// forgetting 은 노드를 지웠지만 저장소에는 아직 남아 있을 수 있는지다.
func (s *Service) forgetting(node uint64) bool {
	return slices.ContainsFunc(s.chores, func(c chore) bool { return c.forgets && c.fabric == s.fabric && c.node == node })
}
