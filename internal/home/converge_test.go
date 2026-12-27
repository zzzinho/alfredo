package home_test

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
)

type dice struct {
	mu sync.Mutex
	r  *rand.Rand
}

func (d *dice) roll(n int) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.r.IntN(n)
}

func (d *dice) sleep(ms int) { time.Sleep(time.Duration(d.roll(ms)) * time.Millisecond) }

// flaky 는 calm 이 될 때까지 늦게 답하거나, 답하지 않거나, 이미 한 일을 실패로 답하는 저장소다.
type flaky struct {
	home.Registry
	dice *dice
	calm atomic.Bool
}

func (f *flaky) call(ctx context.Context, do func() error) error {
	if f.calm.Load() {
		return do()
	}
	f.dice.sleep(40)
	switch f.dice.roll(12) {
	case 0:
		return home.ErrStoreDown
	case 1:
		<-ctx.Done()
		return home.ErrStoreDown
	}
	err := do()
	f.dice.sleep(40)
	if f.dice.roll(12) == 0 {
		return home.ErrStoreDown
	}
	return err
}

func (f *flaky) Names(ctx context.Context, fabric uint64) (names map[home.DeviceID]string, err error) {
	err = f.call(ctx, func() (err error) { names, err = f.Registry.Names(ctx, fabric); return err })
	return names, err
}

func (f *flaky) NameDevice(ctx context.Context, fabric uint64, id home.DeviceID, base string) (name string, err error) {
	err = f.call(ctx, func() (err error) { name, err = f.Registry.NameDevice(ctx, fabric, id, base); return err })
	return name, err
}

func (f *flaky) Rename(ctx context.Context, fabric uint64, id home.DeviceID, name string, evict home.DeviceID) error {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	return f.call(ctx, func() error {
		defer f.dice.sleep(600) // 그사이 다른 앱이 또 바꾼다
		return f.Registry.Rename(ctx, fabric, id, name, evict)
	})
}

func (f *flaky) ForgetNode(ctx context.Context, fabric uint64, node uint64) error {
	return f.call(ctx, func() error { return f.Registry.ForgetNode(ctx, fabric, node) })
}

// 두 앱에서 기기가 드나들고 이름이 바뀌는 동안 저장소가 말썽을 부려도, 잠잠해지면 두 화면이 저장소와 같아진다.
func TestScreensConvergeAfterTrouble(t *testing.T) {
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.DiscardHandler))
	for seed := range uint64(30) {
		bubble(t, fmt.Sprintf("seed %d", seed), func(t *testing.T) { converge(t, seed) })
	}
}

func converge(t *testing.T, seed uint64) {
	type app struct {
		*home.Service
		store  *flaky
		events chan func(home.Handler) // 컨트롤러의 변화는 앱마다 다른 때에 차례대로 온다
	}
	d := &dice{r: rand.New(rand.NewPCG(seed, 0))}
	base := newOutage(t)
	var apps []app
	for i := range uint64(2) {
		own := &dice{r: rand.New(rand.NewPCG(seed, i+1))}
		store := &flaky{Registry: base, dice: own}
		s, ctrl := launch(t, store)
		a := app{s, store, make(chan func(home.Handler), 100)}
		go func() {
			for event := range a.events {
				own.sleep(60)
				event(ctrl.handler)
			}
		}()
		defer close(a.events)
		apps = append(apps, a)
	}
	present := map[uint64]home.Node{}
	reconnect := func(a app) {
		nodes := slices.Collect(maps.Values(present))
		a.events <- func(h home.Handler) { h.Disconnected(nil); h.Connected(testInfo, nodes) }
	}
	tell := func(event func(home.Handler)) {
		for _, a := range apps {
			a.events <- event
		}
	}
	for _, a := range apps {
		reconnect(a)
	}
	var renames sync.WaitGroup
	last := uint64(0)
	for step := range 50 {
		k := d.roll(10)
		if step >= 40 {
			k = 9 // 뒤따르는 변화가 없어야 틀린 화면이 저절로 고쳐지지 않는다
		}
		switch {
		case last < 4 || k == 0:
			last++
			n := plugNamed(last, "P")
			present[last] = n
			tell(func(h home.Handler) { h.NodeChanged(n) })
		case k < 4:
			id := 1 + uint64(d.roll(int(last)))
			delete(present, id)
			tell(func(h home.Handler) { h.NodeRemoved(id) })
		case k == 4:
			reconnect(apps[d.roll(2)])
		default:
			a, id := apps[d.roll(2)], home.DeviceID(fmt.Sprintf("%d-1", last-uint64(d.roll(3))))
			name := fmt.Sprintf("N%d", d.roll(8))
			renames.Go(func() { a.Rename(context.Background(), id, name) })
		}
		d.sleep(80)
	}
	renames.Wait()
	time.Sleep(time.Minute)
	for _, a := range apps {
		a.store.calm.Store(true)
	}
	time.Sleep(time.Minute)
	synctest.Wait()

	stored := storedNames(t, base)
	if len(stored) != len(present) {
		t.Errorf("기기 %d개, 저장된 이름 %v", len(present), stored)
	}
	for i, a := range apps {
		if got := names(a.Service); !maps.Equal(got, stored) {
			t.Errorf("앱 %d 의 화면 %v, 저장소 %v", i, got, stored)
		}
	}
}
