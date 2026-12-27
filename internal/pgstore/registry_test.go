package pgstore_test

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
	"github.com/zzzinho/alfredo/internal/pgstore"
)

const fabric = math.MaxUint64

type names = map[home.DeviceID]string

func TestAppsAgreeOnNewDeviceNames(t *testing.T) {
	a, b, _ := twoApps(t)
	const devices = 12
	for round := range 5 {
		var mu sync.Mutex
		got := map[*pgstore.Store]names{a: {}, b: {}}
		var wg sync.WaitGroup
		for s := range got {
			for part := range slices.Chunk(rand.Perm(devices), 4) {
				wg.Go(func() {
					for _, i := range part {
						id := home.DeviceID(fmt.Sprintf("%d-%d", round, i))
						name, err := s.Registry().NameDevice(t.Context(), fabric, id, fmt.Sprint("전구", round, "번"))
						if err != nil {
							t.Error(err)
						}
						mu.Lock()
						got[s][id] = name
						mu.Unlock()
					}
				})
			}
		}
		wg.Wait()
		if !maps.Equal(got[a], got[b]) {
			t.Fatalf("앱마다 이름이 다르다\n%v\n%v", got[a], got[b])
		}
		stored := must[names](t)(a.Registry().Names(t.Context(), fabric))
		used := map[string]bool{}
		for id, name := range got[a] {
			if stored[id] != name || used[name] {
				t.Errorf("%s 의 이름 %q 이 저장된 것과 다르거나 겹친다", id, name)
			}
			used[name] = true
		}
	}
}

func TestRenameToEachOthersName(t *testing.T) {
	a, b, _ := twoApps(t)
	for round := range uint64(30) {
		for id, name := range (names{"1-1": "가", "2-1": "나"}) {
			check(t, a.Registry().Rename(t.Context(), round, id, name, ""))
		}
		var wg sync.WaitGroup
		wg.Go(func() {
			if err := a.Registry().Rename(t.Context(), round, "1-1", "나", "2-1"); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if err := b.Registry().Rename(t.Context(), round, "2-1", "가", "1-1"); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		if got := must[names](t)(a.Registry().Names(t.Context(), round)); !maps.Equal(got, names{"1-1": "나", "2-1": "가"}) {
			t.Fatalf("맞바꾼 결과가 %v 다", got)
		}
	}
}

func TestRenameEvictsOnlyTheHolder(t *testing.T) {
	tests := []struct {
		name   string
		evict  home.DeviceID
		holder home.DeviceID // 거절할 때 알려 주는 주인
		want   names
	}{
		{"넘겨받지 않으면 거절한다", "", "1-1", names{"1-1": "가", "2-1": "나", "3-1": "다"}},
		{"주인이면 이름을 넘겨받는다", "1-1", "", names{"2-1": "나", "3-1": "가"}},
		{"그 사이 주인이 바뀌었으면 아무 이름도 지우지 않는다", "2-1", "1-1", names{"1-1": "가", "2-1": "나", "3-1": "다"}},
	}
	a, b, _ := twoApps(t)
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fabric := uint64(i)
			for id, name := range (names{"1-1": "가", "2-1": "나", "3-1": "다"}) {
				check(t, a.Registry().Rename(t.Context(), fabric, id, name, ""))
			}
			err := b.Registry().Rename(t.Context(), fabric, "3-1", "가", tt.evict)
			held, _ := errors.AsType[*home.NameHeldError](err)
			if (err != nil) != (tt.holder != "") || held != nil && held.Holder != tt.holder {
				t.Errorf("err = %#v, want 주인 %q", err, tt.holder)
			}
			if got := must[names](t)(a.Registry().Names(t.Context(), fabric)); !maps.Equal(got, tt.want) {
				t.Errorf("이름 = %v, want %v", got, tt.want)
			}
		})
	}
}

// NameDevice 는 Rename 의 잠금을 잡지 않으므로 둘이 같은 이름을 두고 겹칠 수 있다.
func TestRenameRacesWithNewDevice(t *testing.T) {
	a, b, _ := twoApps(t)
	for round := range uint64(50) {
		var wg sync.WaitGroup
		var renamed error
		var named string
		wg.Go(func() { renamed = a.Registry().Rename(t.Context(), round, "1-1", "전구", "") })
		wg.Go(func() {
			var err error
			if named, err = b.Registry().NameDevice(t.Context(), round, "2-1", "전구"); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		held, _ := errors.AsType[*home.NameHeldError](renamed)
		switch {
		case renamed == nil && named == "전구 2":
		case held != nil && held.Holder == "2-1" && named == "전구":
		default:
			t.Fatalf("Rename = %v, NameDevice = %q", renamed, named)
		}
	}
}

func TestNameChangesReachOtherApp(t *testing.T) {
	a, b, _ := twoApps(t)
	r := a.Registry()
	tests := []struct {
		name string
		do   func() error
		find home.DeviceID // 그 뒤 "거실" 의 주인
	}{
		{"기본 이름", func() error { _, err := r.NameDevice(t.Context(), fabric, "1-1", "거실"); return err }, "1-1"},
		{"이름 바꾸기", func() error { return r.Rename(t.Context(), fabric, "2-1", " 거 실 ", "1-1") }, "2-1"},
		{"기기 지우기", func() error { return r.ForgetNode(t.Context(), fabric, 2) }, ""},
		{"등록 시작", func() error {
			check(t, r.ReserveCommission(t.Context(), "c", time.Minute))
			return r.SaveCommission(t.Context(), home.Commission{ID: "c", Status: home.CommissionRunning})
		}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			changed := b.Registry().Changed()
			check(t, tt.do())
			id, err := b.Registry().FindName(t.Context(), fabric, "거실")
			if id != tt.find || (tt.find == "") != errors.Is(err, home.ErrNotFound) {
				t.Errorf("FindName = %q, %v", id, err)
			}
			eventually(t, "다른 앱이 앎", rang(changed))
		})
	}
}

func TestForgetNodeKeepsOthers(t *testing.T) {
	a, b, _ := twoApps(t)
	r := a.Registry()
	const node = math.MaxUint64
	for _, f := range []uint64{1, fabric} {
		for _, n := range []uint64{node, 1, 18} {
			must[string](t)(r.NameDevice(t.Context(), f, home.DeviceID(fmt.Sprintf("%d-1", n)), "전구"))
			check(t, r.SavePairing(t.Context(), f, n, "f"))
		}
	}
	check(t, b.Registry().ForgetNode(t.Context(), fabric, node))
	check(t, r.ForgetNode(t.Context(), fabric, 1)) // 18 의 앞자리와 같다
	if got := must[names](t)(r.Names(t.Context(), fabric)); !maps.Equal(got, names{"18-1": "전구 3"}) {
		t.Errorf("남은 이름 = %v", got)
	}
	for f, want := range map[uint64][]uint64{fabric: {18}, 1: {1, 18, node}} {
		if got := must[[]uint64](t)(r.PairedNodes(t.Context(), f, "f")); !slices.Equal(got, want) {
			t.Errorf("fabric %d 의 등록 기록 = %v, want %v", f, got, want)
		}
	}
}

func TestOnlyOneAppCommissions(t *testing.T) {
	a, b, _ := twoApps(t)
	for round := range 10 {
		var won atomic.Value
		var wins atomic.Int64
		var wg sync.WaitGroup
		for g := range 8 {
			s := []*pgstore.Store{a, b}[g%2]
			id := fmt.Sprint(round, "-", g)
			wg.Go(func() {
				err := s.Registry().ReserveCommission(t.Context(), id, time.Minute)
				if err == nil {
					wins.Add(1)
					won.Store(id)
				} else if !errors.Is(err, home.ErrCommissionBusy) {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if wins.Load() != 1 {
			t.Fatalf("%d개가 자리를 잡았다", wins.Load())
		}
		id := won.Load().(string)
		if err := b.Registry().ReserveCommission(t.Context(), id, time.Minute); err != nil {
			t.Errorf("응답을 받지 못해 같은 ID 로 다시 부르면 성공해야 한다: %v", err)
		}
		check(t, b.Registry().ReleaseCommission(t.Context(), id))
	}
}

func TestLeaseEndsUnfinishedCommission(t *testing.T) {
	a, b, admin := twoApps(t)
	ctx := t.Context()
	save := func(s *pgstore.Store, id string, status home.CommissionStatus) {
		t.Helper()
		check(t, s.Registry().SaveCommission(ctx, home.Commission{ID: id, Status: status, Message: string(status),
			DeviceIDs: []home.DeviceID{"1-1", "1-2"}, StartedAt: time.Now()}))
	}
	list := func() (got []string) {
		t.Helper()
		for _, c := range must[[]home.Commission](t)(b.Registry().Commissions(ctx)) {
			got = append(got, fmt.Sprint(c.ID, " ", c.Status, " ", c.Message == home.CommissionLost, " ", len(c.DeviceIDs)))
		}
		return got
	}
	check(t, a.Registry().ReserveCommission(ctx, "old", 400*time.Millisecond))
	if got := list(); len(got) != 0 {
		t.Errorf("시작하지 않은 자리가 보인다: %v", got)
	}
	save(a, "old", home.CommissionRunning)
	if got := list(); !slices.Equal(got, []string{"old running false 2"}) {
		t.Errorf("도는 중 = %v", got)
	}
	time.Sleep(450 * time.Millisecond)
	lost := []string{"old failed true 2"}
	if got := list(); !slices.Equal(got, lost) {
		t.Errorf("lease 뒤 = %v", got)
	}
	save(a, "old", home.CommissionSucceeded)
	if got := list(); !slices.Equal(got, lost) {
		t.Errorf("lease 가 지난 작업을 바꿨다: %v", got)
	}
	for i := range 14 {
		id := fmt.Sprint("n", i)
		check(t, b.Registry().ReserveCommission(ctx, id, time.Minute))
		save(b, "old", home.CommissionSucceeded)
		if i == 0 && !slices.Equal(list(), lost) {
			t.Errorf("다음 등록이 시작된 뒤 옛 작업을 바꿨다: %v", list())
		}
		save(b, id, home.CommissionRunning)
		save(b, id, home.CommissionSucceeded)
		save(a, id, home.CommissionFailed)
	}
	if got := list(); len(got) != 10 || got[0] != "n4 succeeded false 2" || got[9] != "n13 succeeded false 2" {
		t.Errorf("최근 10개 = %v", got)
	}
	if n := query[int](t, admin, `SELECT count(*) FROM commissions`); n > 11 {
		t.Errorf("오래된 작업이 남아 %d개다", n)
	}
}
