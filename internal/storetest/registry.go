// Package storetest 는 저장소의 구현이 함께 지킬 약속을 시험한다.
package storetest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
)

const (
	fabric      = 10487776089427418670 // 실제로 받은 값이며 int64 를 넘는다
	otherFabric = 18446744073709551615

	// patience 는 실패할 때만 다 쓰는 시간이다.
	patience = 10 * time.Second
	// lease 는 지나기를 기다리는 시험의 것이고, longLease 는 지나지 않는다.
	lease     = 1500 * time.Millisecond
	longLease = time.Minute
)

type names = map[home.DeviceID]string

// TestRegistry 의 open 은 부를 때마다 빈 Registry 를 준다.
func TestRegistry(t *testing.T, open func(t *testing.T) home.Registry) {
	for _, tt := range []struct {
		name string
		run  func(t *testing.T, r home.Registry)
	}{
		{"기본 이름", testNameDevice},
		{"여러 앱이 같은 기기를 동시에 처음 봐도 이름은 하나다", testSameDeviceAtOnce},
		{"여러 기기의 이름을 동시에 정해도 겹치지 않는다", testManyDevicesAtOnce},
		{"서로의 이름으로 동시에 바꿔도 끝난다", testSwapAtOnce},
		{"노드 지우기", testForgetNode},
		{"등록 기록", testPairings},
		{"등록할 자리를 동시에 잡으면 하나만 얻는다", testReserveAtOnce},
		{"등록 작업", testCommission},
		{"결과 없이 lease 가 지난 등록", testLostCommission},
		{"시작하지 않고 lease 가 지난 자리", testAbandonedReservation},
		{"최근 작업 10개만 남는다", testCommissionHistory},
		{"변화를 알린다", testChanged},
		{"채널을 먼저 받고 읽으면 마지막 변화를 놓치지 않는다", testChangedMissesNothing},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.run(t, open(t))
		})
	}
	testRename(t, open)
	testFindName(t, open)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func give(t *testing.T, r home.Registry, fabric uint64, given names) {
	t.Helper()
	for _, id := range slices.Sorted(maps.Keys(given)) {
		must(t, r.Rename(t.Context(), fabric, id, given[id], ""))
	}
}

func checkNames(t *testing.T, r home.Registry, fabric uint64, want names) {
	t.Helper()
	got, err := r.Names(t.Context(), fabric)
	must(t, err)
	if !maps.Equal(got, want) {
		t.Errorf("fabric %d 의 이름 %v, want %v", uint64(fabric), got, want)
	}
}

// together 는 do 를 n 개 동시에 부르고 patience 안에 모두 끝나는지 본다.
func together(t *testing.T, n int, do func(ctx context.Context, i int) error) []error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), patience)
	defer cancel()
	errs, ready := make([]error, n), make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-ready
			errs[i] = do(ctx, i)
		})
	}
	close(ready)
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(patience + time.Second):
		t.Fatal("서로 기다리며 끝나지 않는다")
	}
	return errs
}

func testNameDevice(t *testing.T, r home.Registry) {
	for _, step := range []struct {
		what   string
		fabric uint64
		id     home.DeviceID
		base   string
		want   string
	}{
		{"빈 이름은 그대로 쓴다", fabric, "1-1", "전구 A", "전구 A"},
		{"이미 정한 이름은 base 가 달라도 그대로다", fabric, "1-1", "플러그", "전구 A"},
		{"공백과 대소문자만 다른 이름은 겹친 것이다", fabric, "2-1", "전구a", "전구a 2"},
		{"번호도 겹치면 다음 번호를 쓴다", fabric, "3-1", "전구 A", "전구 A 3"},
		{"다른 fabric 의 이름과는 겹치지 않는다", otherFabric, "1-1", "전구 A", "전구 A"},
	} {
		got, err := r.NameDevice(t.Context(), step.fabric, step.id, step.base)
		if err != nil || got != step.want {
			t.Errorf("%s: got %q, %v, want %q", step.what, got, err, step.want)
		}
	}
	checkNames(t, r, fabric, names{"1-1": "전구 A", "2-1": "전구a 2", "3-1": "전구 A 3"})
	checkNames(t, r, otherFabric, names{"1-1": "전구 A"})
}

func testSameDeviceAtOnce(t *testing.T, r home.Registry) {
	got := make([]string, 8)
	for _, err := range together(t, len(got), func(ctx context.Context, i int) (err error) {
		got[i], err = r.NameDevice(ctx, fabric, "1-1", "전구")
		return err
	}) {
		must(t, err)
	}
	if slices.ContainsFunc(got, func(name string) bool { return name != "전구" }) {
		t.Errorf("받은 이름 %q", got)
	}
	checkNames(t, r, fabric, names{"1-1": "전구"})
}

func testManyDevicesAtOnce(t *testing.T, r home.Registry) {
	const n = 8
	for _, err := range together(t, n, func(ctx context.Context, i int) error {
		_, err := r.NameDevice(ctx, fabric, home.DeviceID(fmt.Sprintf("%d-1", i+1)), "전구")
		return err
	}) {
		must(t, err)
	}
	got, err := r.Names(t.Context(), fabric)
	must(t, err)
	want := []string{"전구", "전구 2", "전구 3", "전구 4", "전구 5", "전구 6", "전구 7", "전구 8"}
	if len(got) != n || !slices.Equal(slices.Sorted(maps.Values(got)), want) {
		t.Errorf("이름 %v", got)
	}
}

func testRename(t *testing.T, open func(*testing.T) home.Registry) {
	for _, tt := range []struct {
		name  string
		id    home.DeviceID
		to    string
		evict home.DeviceID
		held  home.DeviceID // 비어 있지 않으면 이 기기가 쓰고 있어 거부한다
		want  names
	}{
		{"빈 이름으로 바꾼다", "1-1", "침실", "", "", names{"1-1": "침실", "2-1": "Caf\u00e9 Lamp"}},
		{"이름이 없던 기기에도 붙인다", "3-1", "침실", "", "", names{"1-1": "거실", "2-1": "Caf\u00e9 Lamp", "3-1": "침실"}},
		{"자기 이름의 표기만 바꾼다", "2-1", "caf\u00e9lamp", "", "", names{"1-1": "거실", "2-1": "caf\u00e9lamp"}},
		{"공백과 대소문자만 다른 남의 이름은 거부한다", "1-1", "CAF\u00c9LAMP", "", "2-1", names{"1-1": "거실", "2-1": "Caf\u00e9 Lamp"}},
		{"유니코드 정규화만 다른 남의 이름은 거부한다", "1-1", "Cafe\u0301 Lamp", "", "2-1", names{"1-1": "거실", "2-1": "Caf\u00e9 Lamp"}},
		{"evict 의 이름은 넘겨받는다", "2-1", "거실", "1-1", "", names{"2-1": "거실"}},
		{"evict 가 더는 주인이 아니면 거부한다", "3-1", "거실", "2-1", "1-1", names{"1-1": "거실", "2-1": "Caf\u00e9 Lamp"}},
		{"쓰는 기기가 없으면 evict 의 다른 이름은 그대로다", "3-1", "침실", "1-1", "", names{"1-1": "거실", "2-1": "Caf\u00e9 Lamp", "3-1": "침실"}},
	} {
		t.Run("이름 바꾸기/"+tt.name, func(t *testing.T) {
			t.Parallel()
			r := open(t)
			give(t, r, fabric, names{"1-1": "거실", "2-1": "Caf\u00e9 Lamp"})
			give(t, r, otherFabric, names{"9-1": "침실"})
			err := r.Rename(t.Context(), fabric, tt.id, tt.to, tt.evict)
			var holder home.DeviceID
			if held, ok := errors.AsType[*home.NameHeldError](err); ok {
				holder = held.Holder
			} else {
				must(t, err)
			}
			if holder != tt.held {
				t.Errorf("쓰고 있는 기기 %q, want %q", holder, tt.held)
			}
			checkNames(t, r, fabric, tt.want)
			checkNames(t, r, otherFabric, names{"9-1": "침실"})
		})
	}
	t.Run("이름 바꾸기/이름을 내놓은 기기는 새 이름을 받는다", func(t *testing.T) {
		t.Parallel()
		r := open(t)
		give(t, r, fabric, names{"1-1": "거실"})
		must(t, r.Rename(t.Context(), fabric, "2-1", "거실", "1-1"))
		if got, err := r.NameDevice(t.Context(), fabric, "1-1", "거실"); err != nil || got != "거실 2" {
			t.Errorf("got %q, %v", got, err)
		}
	})
}

func testSwapAtOnce(t *testing.T, r home.Registry) {
	give(t, r, fabric, names{"1-1": "거실", "2-1": "침실"})
	for range 10 {
		for i, err := range together(t, 2, func(ctx context.Context, i int) error {
			if i == 0 {
				return r.Rename(ctx, fabric, "1-1", "침실", "2-1")
			}
			return r.Rename(ctx, fabric, "2-1", "거실", "1-1")
		}) {
			if err != nil && !errors.Is(err, home.ErrNameTaken) {
				t.Fatalf("%d번째 기기: %v", i+1, err)
			}
		}
		// 누가 먼저였든 둘 다 이름을 쓰게 되돌린다.
		must(t, r.ForgetNode(t.Context(), fabric, 1))
		must(t, r.ForgetNode(t.Context(), fabric, 2))
		give(t, r, fabric, names{"1-1": "거실", "2-1": "침실"})
	}
}

func testFindName(t *testing.T, open func(*testing.T) home.Registry) {
	t.Run("이름으로 찾기", func(t *testing.T) {
		t.Parallel()
		r := open(t)
		give(t, r, fabric, names{"1-1": "Caf\u00e9 Lamp", "2-1": "거실"})
		give(t, r, otherFabric, names{"9-1": "침실"})
		must(t, r.Rename(t.Context(), fabric, "2-1", "부엌", ""))
		for _, tt := range []struct {
			name  string
			input string
			want  home.DeviceID
			err   error
		}{
			{"공백, 대소문자, 유니코드 정규화의 차이는 무시한다", " CAFE\u0301lamp", "1-1", nil},
			{"바꾼 이름으로 찾는다", "부엌", "2-1", nil},
			{"바꾸기 전의 이름은 없다", "거실", "", home.ErrNotFound},
			{"다른 fabric 의 이름은 없다", "침실", "", home.ErrNotFound},
		} {
			t.Run(tt.name, func(t *testing.T) {
				if id, err := r.FindName(t.Context(), fabric, tt.input); id != tt.want || !errors.Is(err, tt.err) {
					t.Errorf("got %q, %v, want %q, %v", id, err, tt.want, tt.err)
				}
			})
		}
	})
}

func testForgetNode(t *testing.T, r home.Registry) {
	give(t, r, fabric, names{"1-1": "가", "1-2": "나", "11-1": "다"})
	give(t, r, otherFabric, names{"1-1": "가"})
	for _, node := range []uint64{1, 11} {
		must(t, r.SavePairing(t.Context(), fabric, node, "지문"))
	}
	must(t, r.SavePairing(t.Context(), otherFabric, 1, "지문"))
	for _, when := range []string{"한 번", "두 번"} {
		if err := r.ForgetNode(t.Context(), fabric, 1); err != nil {
			t.Fatalf("%s 지우기: %v", when, err)
		}
		checkNames(t, r, fabric, names{"11-1": "다"})
		checkNames(t, r, otherFabric, names{"1-1": "가"})
		checkPaired(t, r, fabric, "지문", 11)
		checkPaired(t, r, otherFabric, "지문", 1)
	}
	if got, err := r.NameDevice(t.Context(), fabric, "2-1", "가"); err != nil || got != "가" {
		t.Errorf("지운 기기의 이름을 다시 쓸 수 없다: %q, %v", got, err)
	}
}

func checkPaired(t *testing.T, r home.Registry, fabric uint64, fingerprint string, want ...uint64) {
	t.Helper()
	got, err := r.PairedNodes(t.Context(), fabric, fingerprint)
	must(t, err)
	if slices.Sort(got); !slices.Equal(got, want) {
		t.Errorf("fabric %d 에서 %q 로 등록한 노드 %v, want %v", fabric, fingerprint, got, want)
	}
}

func testPairings(t *testing.T, r home.Registry) {
	const big = 18446744073709551615
	must(t, r.SavePairing(t.Context(), fabric, 1, "가"))
	must(t, r.SavePairing(t.Context(), fabric, big, "가"))
	must(t, r.SavePairing(t.Context(), fabric, 2, "나"))
	must(t, r.SavePairing(t.Context(), fabric, 2, "다")) // 같은 번호를 다시 등록했다
	checkPaired(t, r, fabric, "가", 1, big)
	checkPaired(t, r, fabric, "나")
	checkPaired(t, r, fabric, "다", 2)
	checkPaired(t, r, otherFabric, "가")
}

func running(id string) home.Commission {
	return home.Commission{ID: id, Status: home.CommissionRunning, Message: "등록하고 있습니다", StartedAt: time.Now()}
}

func ended(c home.Commission, status home.CommissionStatus, message string, ids ...home.DeviceID) home.Commission {
	c.Status, c.Message, c.DeviceIDs = status, message, ids
	return c
}

func checkCommissions(t *testing.T, r home.Registry, want ...home.Commission) {
	t.Helper()
	got, err := r.Commissions(t.Context())
	must(t, err)
	if !slices.EqualFunc(got, want, func(a, b home.Commission) bool {
		return a.ID == b.ID && a.Status == b.Status && a.Message == b.Message && slices.Equal(a.DeviceIDs, b.DeviceIDs) &&
			a.StartedAt.Sub(b.StartedAt).Abs() < time.Millisecond
	}) {
		t.Errorf("등록 작업\n got %+v\nwant %+v", got, want)
	}
}

func checkBusy(t *testing.T, r home.Registry, when string) {
	t.Helper()
	if err := r.ReserveCommission(t.Context(), "다른 등록", longLease); !errors.Is(err, home.ErrCommissionBusy) {
		t.Fatalf("%s: err=%v, want ErrCommissionBusy", when, err)
	}
}

func testReserveAtOnce(t *testing.T, r home.Registry) {
	won := 0
	for i, err := range together(t, 8, func(ctx context.Context, i int) error {
		return r.ReserveCommission(ctx, strconv.Itoa(i), longLease)
	}) {
		if err == nil {
			won++
		} else if !errors.Is(err, home.ErrCommissionBusy) {
			t.Errorf("%d번째: %v", i, err)
		}
	}
	if won != 1 {
		t.Errorf("자리를 %d개가 잡았다", won)
	}
}

func testCommission(t *testing.T, r home.Registry) {
	must(t, r.ReserveCommission(t.Context(), "거부", longLease))
	checkBusy(t, r, "확인하는 동안")
	checkCommissions(t, r) // 시작하지 않았다
	must(t, r.ReleaseCommission(t.Context(), "남의 것"))
	checkBusy(t, r, "남의 자리를 풀려 한 뒤")
	must(t, r.ReleaseCommission(t.Context(), "거부"))

	must(t, r.ReserveCommission(t.Context(), "성공", longLease))
	first := running("성공")
	must(t, r.SaveCommission(t.Context(), first))
	checkCommissions(t, r, first)
	checkBusy(t, r, "등록하는 동안")
	first = ended(first, home.CommissionSucceeded, "등록했습니다", "5-1", "5-2")
	must(t, r.SaveCommission(t.Context(), first))

	must(t, r.ReserveCommission(t.Context(), "실패", longLease))
	second := running("실패")
	must(t, r.SaveCommission(t.Context(), second))
	second = ended(second, home.CommissionFailed, "찾지 못했습니다")
	must(t, r.SaveCommission(t.Context(), second))
	checkCommissions(t, r, first, second)

	_ = r.SaveCommission(t.Context(), ended(first, home.CommissionFailed, "늦은 실패")) // 오류인지는 정하지 않았다
	checkCommissions(t, r, first, second)
	must(t, r.ReserveCommission(t.Context(), "다음", longLease))
}

func testLostCommission(t *testing.T, r home.Registry) {
	must(t, r.ReserveCommission(t.Context(), "옛것", lease))
	old := running("옛것")
	must(t, r.SaveCommission(t.Context(), old))
	checkCommissions(t, r, old)
	checkBusy(t, r, "lease 가 지나기 전")
	time.Sleep(lease + 100*time.Millisecond)
	lost := ended(old, home.CommissionFailed, home.CommissionLost)
	checkCommissions(t, r, lost)

	must(t, r.ReserveCommission(t.Context(), "새것", longLease))
	fresh := running("새것")
	must(t, r.SaveCommission(t.Context(), fresh))
	_ = r.SaveCommission(t.Context(), ended(old, home.CommissionSucceeded, "늦은 완료", "5-1")) // 오류인지는 정하지 않았다
	checkCommissions(t, r, lost, fresh)
	checkBusy(t, r, "늦은 완료 뒤")
}

func testAbandonedReservation(t *testing.T, r home.Registry) {
	must(t, r.ReserveCommission(t.Context(), "죽은 앱", lease))
	checkBusy(t, r, "lease 가 지나기 전")
	time.Sleep(lease + 100*time.Millisecond)
	_ = r.SaveCommission(t.Context(), running("죽은 앱")) // 늦은 시작. 오류인지는 정하지 않았다
	checkCommissions(t, r)
	must(t, r.ReserveCommission(t.Context(), "새것", longLease))
	must(t, r.ReleaseCommission(t.Context(), "죽은 앱"))
	checkBusy(t, r, "늦게 푼 뒤")
}

func testCommissionHistory(t *testing.T, r home.Registry) {
	var all []home.Commission
	for i := range 12 {
		c := running(strconv.Itoa(i))
		must(t, r.ReserveCommission(t.Context(), c.ID, longLease))
		must(t, r.SaveCommission(t.Context(), c))
		c = ended(c, home.CommissionFailed, "찾지 못했습니다")
		must(t, r.SaveCommission(t.Context(), c))
		all = append(all, c)
	}
	checkCommissions(t, r, all[2:]...)
}

func testChanged(t *testing.T, r home.Registry) {
	c := running("등록")
	for _, step := range []struct {
		what string
		do   func(ctx context.Context) error
	}{
		{"기본 이름 정하기", func(ctx context.Context) error { _, err := r.NameDevice(ctx, fabric, "1-1", "전구"); return err }},
		{"이름 바꾸기", func(ctx context.Context) error { return r.Rename(ctx, fabric, "1-1", "거실", "") }},
		{"노드 지우기", func(ctx context.Context) error { return r.ForgetNode(ctx, fabric, 1) }},
		{"등록 시작", func(ctx context.Context) error {
			if err := r.ReserveCommission(ctx, c.ID, longLease); err != nil {
				return err
			}
			return r.SaveCommission(ctx, c)
		}},
		{"등록 완료", func(ctx context.Context) error {
			return r.SaveCommission(ctx, ended(c, home.CommissionSucceeded, "등록했습니다", "5-1"))
		}},
	} {
		changed := r.Changed()
		must(t, step.do(t.Context()))
		select {
		case <-changed:
		case <-time.After(patience):
			t.Errorf("%s 를 알리지 않는다", step.what)
		}
	}
}

func testChangedMissesNothing(t *testing.T, r home.Registry) {
	const last = 50
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() {
		for i := 1; i <= last; i++ {
			if err := r.Rename(t.Context(), fabric, "1-1", strconv.Itoa(i), ""); err != nil {
				t.Error(err)
				return
			}
		}
	})
	deadline := time.After(patience)
	for {
		changed := r.Changed()
		got, err := r.Names(t.Context(), fabric)
		must(t, err)
		if got["1-1"] == strconv.Itoa(last) {
			return
		}
		select {
		case <-changed:
		case <-deadline:
			t.Fatalf("%q 에서 멈췄다. 마지막 이름은 %d 다", got["1-1"], last)
		}
	}
}
