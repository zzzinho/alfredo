package home_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zzzinho/alfredo/internal/filestore"
	"github.com/zzzinho/alfredo/internal/home"
)

// outage 는 멈추게 할 수 있는 저장소다.
type outage struct {
	home.Registry
	fail atomic.Pointer[func(context.Context) error] // nil 이면 정상이다
}

func newOutage(t *testing.T) *outage {
	t.Helper()
	r, err := filestore.NewRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &outage{Registry: r}
}

func refuses(context.Context) error   { return home.ErrStoreDown }
func hangs(ctx context.Context) error { <-ctx.Done(); return home.ErrStoreDown }

func (o *outage) stop(how func(context.Context) error) { o.fail.Store(&how) }
func (o *outage) resume()                              { o.fail.Store(nil) }

func (o *outage) check(ctx context.Context) error {
	if fail := o.fail.Load(); fail != nil {
		return (*fail)(ctx)
	}
	return nil
}

func (o *outage) Names(ctx context.Context, fabric uint64) (map[home.DeviceID]string, error) {
	if err := o.check(ctx); err != nil {
		return nil, err
	}
	return o.Registry.Names(ctx, fabric)
}

func (o *outage) NameDevice(ctx context.Context, fabric uint64, id home.DeviceID, base string) (string, error) {
	if err := o.check(ctx); err != nil {
		return "", err
	}
	return o.Registry.NameDevice(ctx, fabric, id, base)
}

func (o *outage) ForgetNode(ctx context.Context, fabric uint64, node uint64) error {
	if err := o.check(ctx); err != nil {
		return err
	}
	return o.Registry.ForgetNode(ctx, fabric, node)
}

func (o *outage) FindName(ctx context.Context, fabric uint64, name string) (home.DeviceID, error) {
	if err := o.check(ctx); err != nil {
		return "", err
	}
	return o.Registry.FindName(ctx, fabric, name)
}

func (o *outage) Commissions(ctx context.Context) ([]home.Commission, error) {
	if err := o.check(ctx); err != nil {
		return nil, err
	}
	return o.Registry.Commissions(ctx)
}

func (o *outage) ReserveCommission(ctx context.Context, id string, lease time.Duration) error {
	if err := o.check(ctx); err != nil {
		return err
	}
	return o.Registry.ReserveCommission(ctx, id, lease)
}

func (o *outage) SaveCommission(ctx context.Context, c home.Commission) error {
	if err := o.check(ctx); err != nil {
		return err
	}
	return o.Registry.SaveCommission(ctx, c)
}

func storedNames(t *testing.T, r home.Registry) nameMap {
	t.Helper()
	stored, err := r.Names(t.Context(), testInfo.FabricID)
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

var outages = []struct {
	name string
	how  func(context.Context) error
}{
	{"오류를 준다", refuses},
	{"답하지 않는다", hangs},
}

func TestDevicesKeepChangingWhileStoreIsDown(t *testing.T) {
	for _, tt := range outages {
		bubble(t, tt.name, func(t *testing.T) {
			store := newOutage(t)
			s, ctrl := launch(t, store)
			ctrl.handler.Connected(testInfo, nil)
			synctest.Wait()
			begin := time.Now()
			store.stop(tt.how)
			ctrl.handler.NodeChanged(plugNamed(1, "P"))
			synctest.Wait()

			ctrl.handler.AttributeChanged(1, "1/6/0", []byte("true"))
			d, err := s.Find(t.Context(), "1-1")
			if err != nil || d.State.On == nil || !*d.State.On || d.Name != "P" || !time.Now().Equal(begin) {
				t.Errorf("저장소를 기다렸거나 갱신하지 못했다: %s %v", toJSON(t, d), err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if _, err := s.Find(ctx, "P"); !errors.Is(err, home.ErrStoreDown) {
				t.Errorf("이름으로 찾은 결과 %v, want ErrStoreDown", err)
			}

			time.Sleep(time.Minute)
			store.resume()
			time.Sleep(15 * time.Second)
			if d, err := s.Find(t.Context(), "P"); err != nil || d.ID != "1-1" {
				t.Errorf("저장소가 돌아왔는데 이름으로 찾지 못한다: %q %v", d.ID, err)
			}
		})
	}
}

// 저장된 이름을 읽기 전에 임시 이름을 보여 주면, 다른 기기의 이름으로 알고 조작할 수 있다.
func TestDevicesAppearWithStoredNames(t *testing.T) {
	for _, tt := range outages {
		bubble(t, "켤 때부터 저장소가 "+tt.name, func(t *testing.T) {
			store := newOutage(t)
			for id, name := range (nameMap{"1-1": "P 2", "2-1": "P"}) {
				if err := store.Rename(t.Context(), testInfo.FabricID, id, name, ""); err != nil {
					t.Fatal(err)
				}
			}
			store.stop(tt.how)
			s, ctrl := launch(t, store)
			_, events, cancel := s.Subscribe()
			defer cancel()
			ctrl.handler.Connected(testInfo, []home.Node{plugNamed(1, "P"), plugNamed(2, "P")})
			synctest.Wait()
			begin := time.Now()
			ctx, stop := context.WithTimeout(t.Context(), time.Second)
			defer stop()
			for what, call := range map[string]func() error{
				"준비":     s.Ready,
				"ID":     func() error { _, err := s.Find(ctx, "1-1"); return err },
				"이름":     func() error { _, err := s.Find(ctx, "P"); return err },
				"조작":     func() error { return s.Execute(ctx, "1-1", home.Command{Action: home.ActionOn}) },
				"이름 바꾸기": func() error { _, err := s.Rename(ctx, "1-1", "거실"); return err },
			} {
				if err := call(); !errors.Is(err, home.ErrStoreDown) {
					t.Errorf("%s: err=%v, want ErrStoreDown", what, err)
				}
			}
			if !time.Now().Equal(begin) {
				t.Errorf("답하는 데 %v 걸렸다", time.Since(begin))
			}
			time.Sleep(time.Minute)
			store.resume()
			time.Sleep(15 * time.Second)
			if err := s.Ready(); err != nil {
				t.Errorf("저장소가 돌아온 뒤 err=%v", err)
			}
			want := []string{"컨트롤러 연결", "1-1 P 2 켜짐", "2-1 P 켜짐"}
			if got := drain(events); !slices.Equal(got, want) {
				t.Errorf("\n got %q\nwant %q", got, want)
			}
		})
	}
}

func TestStoredNamesFollowEventOrder(t *testing.T) {
	tests := []struct {
		name   string
		do     func(h home.Handler)
		stored nameMap
		shown  nameMap
	}{
		{"나타났다 지워진 기기의 이름은 남지 않는다", func(h home.Handler) {
			h.NodeChanged(plugNamed(1, "P"))
			synctest.Wait()
			h.NodeRemoved(1)
		}, nameMap{}, nameMap{}},
		{"지운 번호로 돌아온 기기는 새 이름을 받는다", func(h home.Handler) {
			h.NodeChanged(plugNamed(1, "P"))
			synctest.Wait()
			h.NodeRemoved(1)
			h.NodeChanged(plugNamed(1, "Q"))
		}, nameMap{"1-1": "Q"}, nameMap{"1-1": "Q"}},
		{"컨트롤러가 끊긴 동안에는 이름을 정하지 않는다", func(h home.Handler) {
			h.NodeChanged(plugNamed(1, "P"))
			h.Disconnected(errors.New("EOF"))
		}, nameMap{}, nameMap{"1-1": "P"}},
		{"다시 받은 목록에 없는 기기의 이름은 정하지 않는다", func(h home.Handler) {
			h.NodeChanged(plugNamed(1, "P"))
			h.Connected(testInfo, nil)
		}, nameMap{}, nameMap{}},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			store := newOutage(t)
			s, ctrl := launch(t, store)
			ctrl.handler.Connected(testInfo, nil)
			synctest.Wait()
			store.stop(refuses)
			tt.do(ctrl.handler)
			time.Sleep(time.Minute)
			store.resume()
			time.Sleep(15 * time.Second)
			if got := storedNames(t, store); !maps.Equal(got, tt.stored) {
				t.Errorf("저장된 이름 %v, want %v", got, tt.stored)
			}
			if got := names(s); !maps.Equal(got, tt.shown) {
				t.Errorf("보이는 이름 %v, want %v", got, tt.shown)
			}
		})
	}
}

// interrupted 는 이름을 쓰기 직전에 before 를 부르는 저장소다.
type interrupted struct {
	home.Registry
	before func()
}

func (r *interrupted) Rename(ctx context.Context, fabric uint64, id home.DeviceID, name string, evict home.DeviceID) error {
	r.before()
	return r.Registry.Rename(ctx, fabric, id, name, evict)
}

func TestDeviceRemovedDuringRenameLeavesNoName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &interrupted{Registry: newOutage(t)}
		s, ctrl := launch(t, store)
		ctrl.handler.Connected(testInfo, []home.Node{plugNamed(1, "P")})
		synctest.Wait()
		store.before = func() { ctrl.handler.NodeRemoved(1); synctest.Wait() }
		if _, err := s.Rename(t.Context(), "1-1", "거실"); !errors.Is(err, home.ErrNotFound) {
			t.Errorf("err=%v, want ErrNotFound", err)
		}
		synctest.Wait()
		if got := storedNames(t, store); len(got) != 0 {
			t.Errorf("지운 기기의 이름이 남았다: %v", got)
		}
	})
}

func TestRenameTakesNameOnlyFromGoneDevice(t *testing.T) {
	answers := func(n home.Node, err error) func(context.Context) (home.Node, error) {
		return func(context.Context) (home.Node, error) { return n, err }
	}
	living, other := plugNamed(1, "거실"), plugNamed(2, "P")
	bridge := func(parts string, a attrs) home.Node {
		return with(node(1, attrs{"0/40/3": `"거실"`, "0/29/3": parts}), a)
	}
	unplugged := bridge(`[2]`, attrs{"2/29/0": `[]`, "2/6/0": "false"})
	tests := []struct {
		name  string
		nodes []home.Node // 1-1 이 "거실" 을 받은 뒤의 목록
		node  func(context.Context) (home.Node, error)
		want  error
	}{
		{"컨트롤러가 없다고 하면 넘겨받는다", []home.Node{other}, answers(home.Node{}, home.ErrNotFound), nil},
		{"브리지에서 뺀 기기면 넘겨받는다", []home.Node{unplugged, other}, answers(unplugged, nil), nil},
		{"컨트롤러에는 있으면 거부한다", []home.Node{other}, answers(with(living, attrs{"0/29/3": `[1]`}), nil), home.ErrNameTaken},
		{"노드를 다 읽지 않았으면 거부한다", []home.Node{other}, answers(node(1, nil), nil), home.ErrNameTaken},
		{"노드에는 있고 그 기기만 아직 읽지 않았으면 거부한다", []home.Node{other}, answers(bridge(`[1,2]`, attrs{"2/6/0": "false"}), nil), home.ErrNameTaken},
		{"endpoint 목록에서 빠졌어도 아직 기기로 보이면 거부한다", []home.Node{other}, answers(with(living, attrs{"0/29/3": `[2]`}), nil), home.ErrNameTaken},
		{"컨트롤러가 끊겼으면 거부한다", []home.Node{other}, answers(home.Node{}, home.ErrControllerDown), home.ErrNameTaken},
		{"컨트롤러가 5초 안에 답하지 않으면 거부한다", []home.Node{other}, func(ctx context.Context) (home.Node, error) { <-ctx.Done(); return home.Node{}, ctx.Err() }, home.ErrNameTaken},
		{"목록에 보이면 컨트롤러에 묻지 않고 거부한다", []home.Node{living, other}, answers(home.Node{}, home.ErrNotFound), home.ErrNameTaken},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			s, ctrl := settled(t, living, other)
			ctrl.handler.Connected(testInfo, tt.nodes)
			ctrl.node = tt.node
			synctest.Wait()
			begin := time.Now()
			if _, err := s.Rename(t.Context(), "2-1", "거실"); !errors.Is(err, tt.want) {
				t.Errorf("err=%v, want %v", err, tt.want)
			}
			if took := time.Since(begin); took > 5*time.Second {
				t.Errorf("%v 걸렸다", took)
			}
			holder := home.DeviceID("1-1")
			if tt.want == nil {
				holder = "2-1"
			}
			ctrl.handler.Connected(testInfo, []home.Node{living, other})
			synctest.Wait()
			if d, err := s.Find(t.Context(), "거실"); d.ID != holder {
				t.Errorf("거실은 %q %v, want %s", d.ID, err, holder)
			}
		})
	}
}

// 읽기에 실패한 뒤 다른 일이 성공해도, 읽지 못한 변화를 잊지 않는다.
func TestFailedReadIsRepeated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newOutage(t)
		s, ctrl := launch(t, store)
		ctrl.handler.Connected(testInfo, []home.Node{plugNamed(1, "P")})
		synctest.Wait()
		store.stop(refuses)
		if err := store.Rename(t.Context(), testInfo.FabricID, "1-1", "거실", ""); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		store.fail.Store(new(func(ctx context.Context) error { // 다음 부름부터 정상이다
			store.resume()
			return nil
		}))
		ctrl.handler.NodeRemoved(9)
		time.Sleep(15 * time.Second)
		if got := names(s)["1-1"]; got != "거실" {
			t.Errorf("이름 %q", got)
		}
	})
}

// slowReply 는 slow 가 참인 동안 읽고 쓴 결과를 1초 뒤에 돌려주는 저장소다.
type slowReply struct {
	home.Registry
	slow atomic.Bool
}

func (r *slowReply) wait() {
	if r.slow.Load() {
		time.Sleep(time.Second)
	}
}

func (r *slowReply) Names(ctx context.Context, fabric uint64) (map[home.DeviceID]string, error) {
	defer r.wait()
	return r.Registry.Names(ctx, fabric)
}

func (r *slowReply) NameDevice(ctx context.Context, fabric uint64, id home.DeviceID, base string) (string, error) {
	defer r.wait()
	return r.Registry.NameDevice(ctx, fabric, id, base)
}

func TestLateReplyDoesNotUndoRename(t *testing.T) {
	tests := []struct {
		name string
		do   func(r home.Registry, h home.Handler) // 1-1 의 옛 이름을 담은 답이 오는 중으로 만든다
	}{
		{"바꾸기 전에 읽은 목록", func(r home.Registry, h home.Handler) {
			h.NodeChanged(plugNamed(1, "P"))
			time.Sleep(5 * time.Second)
			r.Rename(context.Background(), testInfo.FabricID, "9-1", "다른 앱이 바꾼 이름", "")
		}},
		{"바꾸기 전에 정한 기본 이름", func(_ home.Registry, h home.Handler) { h.NodeChanged(plugNamed(1, "P")) }},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			store := &slowReply{Registry: newOutage(t)}
			s, ctrl := launch(t, store)
			ctrl.handler.Connected(testInfo, nil)
			synctest.Wait()
			_, events, cancel := s.Subscribe()
			defer cancel()
			store.slow.Store(true)
			tt.do(store, ctrl.handler)
			synctest.Wait()
			if _, err := s.Rename(t.Context(), "1-1", "거실"); err != nil {
				t.Fatal(err)
			}
			time.Sleep(15 * time.Second)
			if got, want := drain(events), []string{"1-1 P 켜짐", "1-1 거실 켜짐"}; !slices.Equal(got, want) {
				t.Errorf("\n got %q\nwant %q", got, want)
			}
		})
	}
}

// lateRename 은 이름을 바로 바꾸고 답만 늦게, reply 로 돌려주는 저장소다.
type lateRename struct {
	home.Registry
	reply error
}

func (r *lateRename) Rename(ctx context.Context, fabric uint64, id home.DeviceID, name string, evict home.DeviceID) error {
	if err := r.Registry.Rename(ctx, fabric, id, name, evict); err != nil {
		return err
	}
	time.Sleep(time.Second)
	return r.reply
}

func TestLateRenameReplyDoesNotHideNewerNames(t *testing.T) {
	tests := []struct {
		name  string
		reply error
	}{
		{"늦게 온 성공", nil},
		{"늦게 온 실패", home.ErrStoreDown},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			store := newOutage(t)
			a, ctrlA := launch(t, &lateRename{deaf{store}, tt.reply})
			b, ctrlB := launch(t, store)
			for _, c := range []*fakeController{ctrlA, ctrlB} {
				c.handler.Connected(testInfo, []home.Node{plugNamed(1, "P"), plugNamed(2, "Q")})
				synctest.Wait()
			}
			late := make(chan error)
			go func() { _, err := a.Rename(t.Context(), "1-1", "거실"); late <- err }()
			synctest.Wait()
			want := nameMap{"1-1": "침실", "2-1": "거실"}
			for _, id := range []home.DeviceID{"1-1", "2-1"} {
				if _, err := b.Rename(t.Context(), id, want[id]); err != nil {
					t.Fatal(err)
				}
			}
			if err := <-late; !errors.Is(err, tt.reply) {
				t.Errorf("err=%v, want %v", err, tt.reply)
			}
			synctest.Wait()
			for who, s := range map[string]*home.Service{"답이 늦은 쪽": a, "나중에 바꾼 쪽": b} {
				if got := names(s); !maps.Equal(got, want) {
					t.Errorf("%s: got %v, want %v", who, got, want)
				}
			}
		})
	}
}

// deaf 는 알림이 오지 않는 저장소다.
type deaf struct{ home.Registry }

func (deaf) Changed() <-chan struct{} { return nil }

func TestMovedNameFindsNewDeviceWithoutNotice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newOutage(t)
		a, ctrlA := launch(t, store)
		b, ctrlB := launch(t, deaf{store})
		for _, c := range []*fakeController{ctrlA, ctrlB} {
			c.handler.Connected(testInfo, []home.Node{plugNamed(1, "P"), plugNamed(2, "Q")})
			synctest.Wait()
		}
		for _, change := range []struct {
			id   home.DeviceID
			name string
		}{{"1-1", "옛 이름"}, {"2-1", "P"}} {
			if _, err := a.Rename(t.Context(), change.id, change.name); err != nil {
				t.Fatal(err)
			}
		}
		if got, want := names(b), (nameMap{"1-1": "P", "2-1": "Q"}); !maps.Equal(got, want) {
			t.Fatalf("알림 없이 이름을 알았다: %v", got)
		}
		if d, err := b.Find(t.Context(), "P"); err != nil || d.ID != "2-1" || d.Name != "P" {
			t.Errorf("찾은 기기 %s %q %v", d.ID, d.Name, err)
		}
	})
}

func TestTwoServicesShareNames(t *testing.T) {
	nodes := []home.Node{plugNamed(1, "P"), plugNamed(2, "P"), plugNamed(3, "Q")}
	tests := []struct {
		name string
		do   func(t *testing.T, a *home.Service)
		want nameMap
	}{
		{"처음 본 기기의 이름이 같다", func(*testing.T, *home.Service) {}, nameMap{"1-1": "P", "2-1": "P 2", "3-1": "Q"}},
		{"한쪽에서 바꾼 이름이 다른 쪽에도 보인다", func(t *testing.T, a *home.Service) {
			a.Rename(t.Context(), "3-1", "거실")
		}, nameMap{"1-1": "P", "2-1": "P 2", "3-1": "거실"}},
		{"다른 기기로 옮긴 이름이 다른 쪽에서도 옮겨진다", func(t *testing.T, a *home.Service) {
			a.Rename(t.Context(), "1-1", "옛 이름")
			a.Rename(t.Context(), "3-1", "P")
		}, nameMap{"1-1": "옛 이름", "2-1": "P 2", "3-1": "P"}},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			store := newOutage(t)
			a, ctrlA := launch(t, store)
			b, ctrlB := launch(t, store)
			ctrlA.handler.Connected(testInfo, nodes)
			ctrlB.handler.Connected(testInfo, nodes)
			synctest.Wait()
			tt.do(t, a)
			synctest.Wait()
			for who, s := range map[string]*home.Service{"바꾼 쪽": a, "다른 쪽": b} {
				if got := names(s); !maps.Equal(got, tt.want) {
					t.Errorf("%s: got %v, want %v", who, got, tt.want)
				}
			}
		})
	}
}

func TestTwoServicesShareCommission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newOutage(t)
		a, ctrlA := launch(t, store)
		b, ctrlB := launch(t, store)
		ctrlA.handler.Connected(testInfo, nil)
		ctrlB.handler.Connected(testInfo, nil)
		ctrlA.commission = func(context.Context, string) (home.Node, error) {
			time.Sleep(time.Minute)
			return plugNamed(5, "P"), nil
		}
		ctrlB.commission = func(context.Context, string) (home.Node, error) {
			t.Error("등록 두 개가 함께 돈다")
			return home.Node{}, nil
		}
		synctest.Wait()
		_, events, cancel := b.Subscribe()
		defer cancel()
		if _, err := a.Commission(testCode); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Commission(testCode); !errors.Is(err, home.ErrCommissionBusy) {
			t.Errorf("다른 쪽이 등록하는 동안 err=%v, want ErrCommissionBusy", err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got, want := drain(events), []string{"등록 running", "등록 succeeded"}; !slices.Equal(got, want) {
			t.Errorf("다른 쪽이 받은 이벤트 %q, want %q", got, want)
		}
		ctrlB.handler.NodeChanged(plugNamed(5, "P"))
		_, err := b.Commission(testCode)
		checkRefused(t, err, "이미 Alfredo에 등록한 기기입니다: P.")
	})
}

func TestCommissionResultWaitsForStore(t *testing.T) {
	tests := []struct {
		name    string
		outage  time.Duration
		status  home.CommissionStatus
		message string // 빈 문자열이면 보지 않는다
	}{
		{"4분 안에 돌아오면 결과를 남긴다", time.Minute, home.CommissionSucceeded, ""},
		{"4분이 지나면 결과를 받지 못한 것이다", 5 * time.Minute, home.CommissionFailed, home.CommissionLost},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			store := newOutage(t)
			s, ctrl := launch(t, store)
			ctrl.handler.Connected(testInfo, nil)
			ctrl.commission = func(context.Context, string) (home.Node, error) {
				store.stop(refuses)
				return plugNamed(5, "P"), nil
			}
			if _, err := s.Commission(testCode); err != nil {
				t.Fatal(err)
			}
			time.Sleep(tt.outage)
			store.resume()
			time.Sleep(15 * time.Second)
			c := s.Snapshot().Commissions[0]
			if c.Status != tt.status || tt.message != "" && c.Message != tt.message {
				t.Errorf("작업 %+v", c)
			}
		})
	}
}

// lostReply 는 하고 나서 답을 한 번 돌려주지 못하는 저장소다.
type lostReply struct {
	home.Registry
	reserve, save bool
}

func (r *lostReply) ReserveCommission(ctx context.Context, id string, lease time.Duration) error {
	err := r.Registry.ReserveCommission(ctx, id, lease)
	return lose(&r.reserve, err)
}

func (r *lostReply) SaveCommission(ctx context.Context, c home.Commission) error {
	err := r.Registry.SaveCommission(ctx, c)
	return lose(&r.save, err)
}

func lose(once *bool, err error) error {
	if *once {
		*once = false
		return home.ErrStoreDown
	}
	return err
}

func TestCommissionStartsOnlyWhenRecorded(t *testing.T) {
	tests := []struct {
		name  string
		store lostReply
		shown []home.CommissionStatus // 시작하지 못한 등록이 화면에 남는 모습
	}{
		{"자리를 잡았는지 모른다", lostReply{reserve: true}, nil},
		{"시작을 기록했는지 모른다", lostReply{save: true}, []home.CommissionStatus{home.CommissionFailed}},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			store := tt.store
			store.Registry = newOutage(t)
			s, ctrl := launch(t, &store)
			ctrl.handler.Connected(testInfo, nil)
			started := 0
			ctrl.commission = func(context.Context, string) (home.Node, error) { started++; return plugNamed(5, "P"), nil }
			if _, err := s.Commission(testCode); !errors.Is(err, home.ErrStoreDown) {
				t.Errorf("err=%v, want ErrStoreDown", err)
			}
			synctest.Wait()
			if started != 0 {
				t.Error("기록했는지 모르는데 등록했다")
			}
			var shown []home.CommissionStatus
			for _, c := range s.Snapshot().Commissions {
				shown = append(shown, c.Status)
			}
			if !slices.Equal(shown, tt.shown) {
				t.Errorf("화면의 등록 %v, want %v", shown, tt.shown)
			}
			if _, err := s.Commission(testCode); err != nil {
				t.Errorf("바로 다시 시작할 수 없다: %v", err)
			}
		})
	}
}
