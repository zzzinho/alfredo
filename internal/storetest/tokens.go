// Package storetest 는 저장소가 지켜야 할 약속을 시험한다. 파일 저장과 Postgres 저장이 같은 시험을 쓴다.
package storetest

import (
	"context"
	"crypto/rand"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zzzinho/alfredo/internal/httpapi"
)

// clockSlack 은 저장소의 시계가 이 프로세스의 시계와 다르게 흐를 수 있는 폭이다.
const clockSlack = 200 * time.Millisecond

// TestTokens 의 open 은 부를 때마다 빈 저장소를 준다.
func TestTokens(t *testing.T, open func(t *testing.T) httpapi.Tokens) {
	for _, tt := range []struct {
		name string
		run  func(t *testing.T, tokens httpapi.Tokens)
	}{
		{"만든 토큰만 통과한다", onlyCreatedTokensPass},
		{"목록은 만든 순서이고 마지막 사용 시각을 보여 준다", listShowsOrderAndLastUse},
		{"지운 토큰은 바로 막힌다", deletedTokenStopsAtOnce},
		{"한꺼번에 60번까지 받고 그 뒤 1초에 한 번 받는다", burstThenOnePerSecond},
		{"동시에 와도 합쳐서 60번까지만 받는다", concurrentRequestsShareTheLimit},
		{"오래 쉬어도 60번을 넘게 모이지 않는다", restDoesNotExceedBurst},
		{"취소된 요청은 실패하고 아무것도 바꾸지 않는다", canceledTokenCallsChangeNothing},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.run(t, open(t))
		})
	}
}

func create(t *testing.T, tokens httpapi.Tokens, id string) (raw string) {
	t.Helper()
	raw = rand.Text()
	// 저장소에 따라 마이크로초까지만 남는다.
	token := httpapi.Token{ID: id, Name: "토큰 " + id, CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}
	if err := tokens.Create(t.Context(), token, raw); err != nil {
		t.Fatalf("토큰 만들기: %v", err)
	}
	return raw
}

func use(t *testing.T, tokens httpapi.Tokens, raw string) (token httpapi.Token, wait time.Duration, ok bool) {
	t.Helper()
	token, wait, ok, err := tokens.Use(t.Context(), raw)
	if err != nil {
		t.Fatalf("토큰 쓰기: %v", err)
	}
	return token, wait, ok
}

func checkExists(t *testing.T, tokens httpapi.Tokens, id string, want bool) {
	t.Helper()
	if got, err := tokens.Exists(t.Context(), id); err != nil || got != want {
		t.Errorf("Exists(%s) = %v, %v, 원하는 값 = %v", id, got, err, want)
	}
}

func list(t *testing.T, tokens httpapi.Tokens) []httpapi.Token {
	t.Helper()
	all, err := tokens.List(t.Context())
	if err != nil {
		t.Fatalf("토큰 목록: %v", err)
	}
	return all
}

func onlyCreatedTokensPass(t *testing.T, tokens httpapi.Tokens) {
	raw := create(t, tokens, "a")
	for _, tt := range []struct {
		name, raw string
		want      string // 통과한 토큰의 ID. 비우면 막혀야 한다
	}{
		{"만든 토큰", raw, "a"},
		{"한 글자 더 붙인 토큰", raw + "x", ""},
		{"토큰 ID", "a", ""},
		{"빈 토큰", "", ""},
	} {
		token, wait, ok := use(t, tokens, tt.raw)
		if ok != (tt.want != "") || token.ID != tt.want || wait != 0 {
			t.Errorf("%s: %+v, %v, %v", tt.name, token, wait, ok)
		}
	}
	checkExists(t, tokens, "a", true)
	checkExists(t, tokens, "b", false)
}

func listShowsOrderAndLastUse(t *testing.T, tokens httpapi.Tokens) {
	if all := list(t, tokens); len(all) != 0 {
		t.Errorf("빈 저장소의 목록 = %+v", all)
	}
	var raws []string
	want := []string{"c", "a", "b"}
	for _, id := range want {
		raws = append(raws, create(t, tokens, id))
	}
	before := time.Now()
	use(t, tokens, raws[1])

	all := list(t, tokens)
	var ids []string
	for _, token := range all {
		ids = append(ids, token.ID)
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("순서 = %q, 원하는 값 = %q", ids, want)
	}
	if got := all[1]; got.Name != "토큰 a" || got.CreatedAt.After(before) || before.Sub(got.CreatedAt) > time.Minute {
		t.Errorf("저장한 값 = %+v", got)
	}
	if all[0].LastUsedAt != nil || all[2].LastUsedAt != nil {
		t.Error("쓰지 않은 토큰에 마지막 사용 시각이 있다")
	}
	// 저장소의 시계가 조금 다를 수 있다.
	if last := all[1].LastUsedAt; last == nil || last.Sub(before).Abs() > time.Minute {
		t.Errorf("마지막 사용 시각 = %v, 쓴 때 = %v", last, before)
	}
}

func deletedTokenStopsAtOnce(t *testing.T, tokens httpapi.Tokens) {
	raw, other := create(t, tokens, "a"), create(t, tokens, "b")
	use(t, tokens, raw)

	if token, ok, err := tokens.Delete(t.Context(), "a"); err != nil || !ok || token.ID != "a" || token.Name != "토큰 a" {
		t.Errorf("지우기 = %+v, %v, %v", token, ok, err)
	}
	if _, _, ok := use(t, tokens, raw); ok {
		t.Error("지운 토큰이 통과했다")
	}
	checkExists(t, tokens, "a", false)
	if token, ok, err := tokens.Delete(t.Context(), "a"); err != nil || ok {
		t.Errorf("없는 토큰 지우기 = %+v, %v, %v", token, ok, err)
	}
	if _, _, ok := use(t, tokens, other); !ok {
		t.Error("지우지 않은 토큰이 막혔다")
	}
	if all := list(t, tokens); len(all) != 1 || all[0].ID != "b" {
		t.Errorf("남은 목록 = %+v", all)
	}
}

// drain 은 막힐 때까지 쓰고 통과한 횟수와 기다릴 시간을 돌려준다.
func drain(t *testing.T, tokens httpapi.Tokens, raw string) (allowed int, wait time.Duration) {
	t.Helper()
	for {
		_, wait, ok := use(t, tokens, raw)
		if !ok {
			t.Fatal("맞는 토큰이 틀렸다고 나왔다")
		}
		if wait > 0 {
			return allowed, wait
		}
		allowed++
		if allowed > 10*httpapi.RequestBurst {
			t.Fatal("요청 제한이 없다")
		}
	}
}

// checkAllowed 는 쉬지 않고 쓴 토큰이 통과한 횟수를 본다. least 와 most 는 첫 요청 뒤로 확실히 지난 시간과 많아야 지난 시간이다.
func checkAllowed(t *testing.T, allowed int, least, most time.Duration) {
	t.Helper()
	low := httpapi.RequestBurst + int(max(0, least-clockSlack)/httpapi.RequestEvery)
	high := httpapi.RequestBurst + int((most+clockSlack)/httpapi.RequestEvery)
	if allowed < low || allowed > high {
		t.Errorf("통과 = %d번, 원하는 값 = %d~%d번", allowed, low, high)
	}
}

func burstThenOnePerSecond(t *testing.T, tokens httpapi.Tokens) {
	raw, other := create(t, tokens, "a"), create(t, tokens, "b")
	start := time.Now()
	use(t, tokens, raw)
	first := time.Now()
	allowed, wait := drain(t, tokens, raw)
	allowed++
	checkAllowed(t, allowed, 0, time.Since(start))
	if wait > httpapi.RequestEvery {
		t.Errorf("기다릴 시간 = %v, 1초를 넘는다", wait)
	}
	if token, wait, ok := use(t, tokens, other); !ok || wait != 0 || token.ID != "b" {
		t.Errorf("다른 토큰까지 막혔다: %+v, %v, %v", token, wait, ok)
	}

	// 막힌 요청을 차감하면 여기서 쓴 만큼 회복이 늦어진다.
	for range 30 {
		use(t, tokens, raw)
	}
	time.Sleep(time.Until(first.Add(2500 * time.Millisecond)))
	resumed := time.Now()
	recovered, _ := drain(t, tokens, raw)
	checkAllowed(t, allowed+recovered, resumed.Sub(first), time.Since(start))
}

func concurrentRequestsShareTheLimit(t *testing.T, tokens httpapi.Tokens) {
	raw := create(t, tokens, "a")
	var allowed atomic.Int64
	var wg sync.WaitGroup
	start := time.Now()
	for range 8 {
		wg.Go(func() {
			for range 25 {
				_, wait, ok, err := tokens.Use(t.Context(), raw)
				if err != nil || !ok {
					t.Errorf("Use = %v, %v", ok, err)
					return
				}
				if wait == 0 {
					allowed.Add(1)
				}
			}
		})
	}
	wg.Wait()
	checkAllowed(t, int(allowed.Load()), 0, time.Since(start))
}

func restDoesNotExceedBurst(t *testing.T, tokens httpapi.Tokens) {
	raw := create(t, tokens, "a")
	use(t, tokens, raw)
	time.Sleep(2500 * time.Millisecond)
	start := time.Now()
	allowed, _ := drain(t, tokens, raw)
	checkAllowed(t, allowed, 0, time.Since(start))
}

func canceledTokenCallsChangeNothing(t *testing.T, tokens httpapi.Tokens) {
	raw := create(t, tokens, "a")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tt := range []struct {
		name string
		call func() error
	}{
		{"Use", func() error {
			_, _, ok, err := tokens.Use(ctx, raw)
			if ok {
				t.Error("취소된 요청이 통과했다")
			}
			return err
		}},
		{"Exists", func() error { _, err := tokens.Exists(ctx, "a"); return err }},
		{"List", func() error { _, err := tokens.List(ctx); return err }},
		{"Create", func() error { return tokens.Create(ctx, httpapi.Token{ID: "b", Name: "b"}, "b") }},
		{"Delete", func() error { _, _, err := tokens.Delete(ctx, "a"); return err }},
	} {
		if err := tt.call(); err == nil {
			t.Errorf("%s: 오류가 없다", tt.name)
		}
	}
	if all := list(t, tokens); len(all) != 1 || all[0].ID != "a" || all[0].LastUsedAt != nil {
		t.Errorf("취소된 뒤의 목록 = %+v", all)
	}
	if _, wait, ok := use(t, tokens, raw); !ok || wait != 0 {
		t.Errorf("취소된 뒤의 Use = %v, %v", wait, ok)
	}
}
