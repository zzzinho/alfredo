package pgstore_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/zzzinho/alfredo/internal/httpapi"
	"github.com/zzzinho/alfredo/internal/pgstore"
)

func TestTokenDeletedElsewhereStopsAtOnce(t *testing.T) {
	a, b, _ := twoApps(t)
	for i := range 20 {
		id := fmt.Sprint("t", i)
		raw := createToken(t, a, id)
		if _, _, ok, err := b.Tokens().Use(t.Context(), raw); !ok || err != nil {
			t.Fatalf("지우기 전: ok = %v, err = %v", ok, err)
		}
		if got, ok, err := a.Tokens().Delete(t.Context(), id); !ok || err != nil || got.ID != id {
			t.Fatalf("Delete = %v, %v, %v", got, ok, err)
		}
		if _, _, ok, err := b.Tokens().Use(t.Context(), raw); ok || err != nil {
			t.Fatalf("지운 토큰을 다른 앱이 받았다: ok = %v, err = %v", ok, err)
		}
		if exists, err := b.Tokens().Exists(t.Context(), id); exists || err != nil {
			t.Fatalf("지운 토큰이 다른 앱에 있다: %v, %v", exists, err)
		}
	}
}

func TestRequestLimitWithOddClock(t *testing.T) {
	a, b, admin := twoApps(t)
	tests := []struct {
		name     string
		restedAt string // 지금부터
		allowed  int64
	}{
		{"다 쉰 토큰", "-1 hour", 60},
		{"절반 쓴 토큰", "30 seconds", 30},
		{"다 쓴 토큰", "60 seconds", 0},
		{"시계가 조금 뒤로 간 토큰은 계속 막힌다", "90 seconds", 0},
		{"시계가 한 시간 뒤로 가도 막히지 않고 60번을 넘지도 않는다", "1 hour", 60},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := createToken(t, a, fmt.Sprint("c", i))
			exec(t, admin, `UPDATE tokens SET rested_at = clock_timestamp() + $1::text::interval WHERE id = $2`, tt.restedAt, fmt.Sprint("c", i))
			began := time.Now()
			var allowed atomic.Int64
			var wg sync.WaitGroup
			for g := range 8 {
				s := []*pgstore.Store{a, b}[g%2]
				wg.Go(func() {
					for range 20 {
						_, wait, ok, err := s.Tokens().Use(t.Context(), raw)
						if !ok || err != nil {
							t.Errorf("ok = %v, err = %v", ok, err)
						}
						if wait == 0 {
							allowed.Add(1)
						}
					}
				})
			}
			wg.Wait()
			// 시험이 1초를 넘기면 그만큼 회복된다.
			if n := allowed.Load(); n < tt.allowed || n > tt.allowed+int64(time.Since(began)/time.Second) {
				t.Errorf("%d번 허용했다, want %d", n, tt.allowed)
			}
		})
	}
}

// 행 잠금을 기다리는 사이 다른 요청이 회복 시각을 늘려도, 그것을 뒤로 간 시계로 보면 안 된다.
func TestRequestLimitAfterWaitingForRow(t *testing.T) {
	tests := []struct {
		name   string
		change string
		limit  bool
		ok     bool
	}{
		{"그 사이 다 쓴 토큰은 제한 초과다", `UPDATE tokens SET rested_at = clock_timestamp() + '60 s'`, true, true},
		{"그 사이 지운 토큰은 없는 토큰이다", `DELETE FROM tokens`, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dsn, admin := database(t)
			s := open(t, pgstore.Config{URL: dsn})
			raw := createToken(t, s, "t")
			tx := must[pgx.Tx](t)(admin.Begin(t.Context()))
			_, err := tx.Exec(t.Context(), `SELECT FROM tokens FOR UPDATE`)
			check(t, err)
			type answer struct {
				wait time.Duration
				ok   bool
				err  error
			}
			got := make(chan answer)
			go func() {
				_, wait, ok, err := s.Tokens().Use(context.Background(), raw)
				got <- answer{wait, ok, err}
			}()
			time.Sleep(700 * time.Millisecond)
			_, err = tx.Exec(t.Context(), tt.change)
			check(t, err)
			check(t, tx.Commit(t.Context()))
			if a := <-got; a.err != nil || a.ok != tt.ok || a.wait > 0 != tt.limit {
				t.Errorf("%+v", a)
			}
		})
	}
}

// 거부한 문장과 이유를 읽는 문장 사이에 회복되면 기다릴 시간이 0 이하로 나온다. 쓰지 않은 요청을 허용으로 답하면 안 된다.
func TestRequestLimitAtTheEdge(t *testing.T) {
	dsn, admin := database(t)
	s := open(t, pgstore.Config{URL: dsn})
	raw := createToken(t, s, "t")
	refused := 0
	for i := range 600 {
		exec(t, admin, `UPDATE tokens SET last_used_at = NULL, rested_at = clock_timestamp() + '59 s'::interval + $1 * '1 us'::interval`, i*5)
		used, wait, ok, err := s.Tokens().Use(t.Context(), raw)
		if !ok || err != nil {
			t.Fatalf("ok = %v, err = %v", ok, err)
		}
		if spent := used.LastUsedAt != nil; spent != (wait == 0) || wait < 0 {
			t.Fatalf("썼음 = %v, 기다릴 시간 = %v", spent, wait)
		}
		if wait > 0 {
			refused++
			time.Sleep(min(wait, 5*time.Millisecond)) // 기억한 거부가 지나간다
		}
	}
	if refused == 0 || refused == 600 {
		t.Errorf("600번 중 %d번 거부해 경계를 지나지 않았다", refused)
	}
}

func TestRefusalsAreRemembered(t *testing.T) {
	dsn, admin := database(t)
	relay, through := newRelay(t, dsn)
	a := open(t, pgstore.Config{URL: through, Timeout: 500 * time.Millisecond})
	b := open(t, pgstore.Config{URL: dsn})
	good, full := createToken(t, a, "good"), createToken(t, a, "full")
	exec(t, admin, `UPDATE tokens SET rested_at = clock_timestamp() + '90 s' WHERE id = 'full'`)
	use := func(s *pgstore.Store, raw string) string {
		_, wait, ok, err := s.Tokens().Use(t.Context(), raw)
		return fmt.Sprint(ok, wait > 0, err == nil)
	}
	const allowed, limited, unknown, down = "true false true", "true true true", "false false true", "false false false"

	t.Run("거부는 쓰기를 만들지 않는다", func(t *testing.T) {
		before := query[int64](t, admin, `SELECT pg_snapshot_xmax(pg_current_snapshot())::text::bigint`)
		for i := range 100 {
			use(b, fmt.Sprint("wrong", i))
		}
		use(b, full)
		// autovacuum 이 번호를 몇 개 쓸 수 있다.
		if n := query[int64](t, admin, `SELECT pg_snapshot_xmax(pg_current_snapshot())::text::bigint`) - before; n > 10 {
			t.Errorf("거부 101번이 트랜잭션 번호 %d개를 썼다", n)
		}
	})
	t.Run("새로 만든 토큰을 막지 않는다", func(t *testing.T) {
		for _, s := range []*pgstore.Store{a, b} {
			if got := use(s, "raw-new"); got != unknown {
				t.Fatal(got)
			}
		}
		createToken(t, a, "new")
		if got := use(a, "raw-new"); got != allowed {
			t.Errorf("만든 앱: %s", got)
		}
		eventually(t, "다른 앱도 받음", func() bool { return use(b, "raw-new") == allowed })
	})
	t.Run("Postgres 가 멈춰도 거부만 답한다", func(t *testing.T) {
		if got := use(a, full) + use(a, "wrong") + use(a, good); got != limited+unknown+allowed {
			t.Fatal(got)
		}
		relay.refuse()
		for raw, want := range map[string]string{full: limited, "wrong": unknown, good: down} {
			if got := use(a, raw); got != want {
				t.Errorf("%s: %s, want %s", raw, got, want)
			}
		}
	})
}

func TestSessionEndsEverywhere(t *testing.T) {
	a, b, admin := twoApps(t)
	id := must[string](t)(a.Sessions().Create(t.Context()))
	alive := func(s *pgstore.Store, id string) bool {
		t.Helper()
		return must[bool](t)(s.Sessions().Alive(t.Context(), id))
	}
	if !alive(b, id) {
		t.Fatal("다른 앱에서 만든 세션이 없다")
	}
	own, other := a.Sessions().Changed(), b.Sessions().Changed()
	check(t, a.Sessions().End(t.Context(), id))
	if alive(b, id) {
		t.Error("끝낸 세션이 다른 앱에 살아 있다")
	}
	eventually(t, "끝낸 앱이 앎", rang(own))
	eventually(t, "다른 앱이 앎", rang(other))
	check(t, a.Sessions().End(t.Context(), id))

	old := must[string](t)(a.Sessions().Create(t.Context()))
	if ttl := query[float64](t, admin, `SELECT extract(epoch FROM expires_at - clock_timestamp())::float8 FROM sessions`); ttl < httpapi.SessionTTL.Seconds()-10 || ttl > httpapi.SessionTTL.Seconds() {
		t.Errorf("세션이 %f초 뒤에 끝난다", ttl)
	}
	exec(t, admin, `UPDATE sessions SET expires_at = clock_timestamp()`)
	if alive(b, old) {
		t.Error("만료된 세션이 살아 있다")
	}
	must[string](t)(b.Sessions().Create(t.Context()))
	if n := query[int](t, admin, `SELECT count(*) FROM sessions`); n != 1 {
		t.Errorf("로그인한 뒤 세션이 %d개다. 만료된 행이 남았다", n)
	}
}

func TestSecretsBindStoredValues(t *testing.T) {
	dsn, admin := database(t)
	s := open(t, pgstore.Config{URL: dsn})
	raw := createToken(t, s, "t")
	session := must[string](t)(s.Sessions().Create(t.Context()))
	check(t, s.Registry().SavePairing(t.Context(), 1, 2, "fingerprint"))

	tests := []struct {
		name                    string
		c                       pgstore.Config
		token, session, pairing bool
	}{
		{"같은 비밀", pgstore.Config{URL: dsn}, true, true, true},
		{"비밀번호를 바꾸면 세션만 끝난다", pgstore.Config{URL: dsn, Password: "changed"}, true, false, true},
		{"저장 키가 다르면 아무것도 통하지 않는다", pgstore.Config{URL: dsn, Key: bytes.Repeat([]byte{8}, pgstore.KeySize)}, false, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := open(t, tt.c)
			_, _, token, err := s.Tokens().Use(t.Context(), raw)
			check(t, err)
			alive := must[bool](t)(s.Sessions().Alive(t.Context(), session))
			nodes := must[[]uint64](t)(s.Registry().PairedNodes(t.Context(), 1, "fingerprint"))
			if token != tt.token || alive != tt.session || len(nodes) == 1 != tt.pairing {
				t.Errorf("토큰 %v, 세션 %v, 등록 기록 %v", token, alive, nodes)
			}
		})
	}

	var dump strings.Builder
	for _, table := range []string{"tokens", "sessions", "pairings", "names", "commissions"} {
		dump.WriteString(query[string](t, admin, fmt.Sprintf(`SELECT coalesce(string_agg(x::text, E'\n'), '') FROM %s x`, table)))
	}
	if n := strings.Count(dump.String(), `\\x`); n != 5 {
		t.Fatalf("저장한 값 %d개를 읽었다: %s", n, dump.String())
	}
	for _, secret := range []string{raw, session, "fingerprint", testPassword, testPassword + session, session + testPassword} {
		sum := sha256.Sum256([]byte(secret))
		if strings.Contains(dump.String(), secret) || strings.Contains(dump.String(), hex.EncodeToString(sum[:])) {
			t.Errorf("표에 %q 의 원문이나 SHA-256 이 있다", secret)
		}
	}
}

// 데이터베이스의 주인은 비교 방법까지 바꿀 수 있다. 저장 키를 모르면 그래도 토큰이나 로그인을 만들 수 없어야 한다.
func TestDatabaseOwnerCannotForge(t *testing.T) {
	const alwaysEqual = `CREATE FUNCTION public.yes(bytea, bytea) RETURNS bool LANGUAGE sql AS 'SELECT true';
		CREATE OPERATOR public.= (LEFTARG = bytea, RIGHTARG = bytea, FUNCTION = public.yes)`
	tests := []struct {
		name     string
		tamper   []string
		searched string // 앱의 search_path
	}{
		{"찾는 값을 알아내 다른 행에 심는다", []string{`UPDATE tokens SET proof = sha256('x')`, `UPDATE sessions SET proof = sha256('x')`}, "public"},
		{"무엇을 비교하든 같다고 답한다", []string{alwaysEqual}, "public, pg_catalog"},
		{"제한을 다 쓴 토큰에도 같다고 답한다", []string{alwaysEqual, `UPDATE tokens SET rested_at = clock_timestamp() + '60 s'`}, "public, pg_catalog"},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dsn, admin := database(t)
			s := open(t, pgstore.Config{URL: dsn})
			token, session := createToken(t, s, "t"), must[string](t)(s.Sessions().Create(t.Context()))
			if i > 0 { // 아무 값이나 만들어 온 사람
				token, session = "forged", "forged"
			}
			for _, q := range tt.tamper {
				exec(t, admin, q)
			}
			exec(t, admin, `ALTER DATABASE `+query[string](t, admin, `SELECT current_database()`)+` SET search_path = `+tt.searched)
			s = open(t, pgstore.Config{URL: dsn})
			if got, wait, ok, err := s.Tokens().Use(t.Context(), token); err != nil || ok {
				t.Errorf("토큰이 통했다: %+v, %v, %v, %v", got, wait, ok, err)
			}
			if alive := must[bool](t)(s.Sessions().Alive(t.Context(), session)); alive {
				t.Error("로그인이 통했다")
			}
		})
	}
}
