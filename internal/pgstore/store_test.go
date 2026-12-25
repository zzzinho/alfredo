package pgstore_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/zzzinho/alfredo/internal/home"
	"github.com/zzzinho/alfredo/internal/pgstore"
)

func quick(url string) pgstore.Config {
	return pgstore.Config{URL: url, Timeout: 400 * time.Millisecond, ConnectTimeout: 200 * time.Millisecond, PingEvery: 100 * time.Millisecond}
}

// callAll 은 모든 메서드를 한꺼번에 불러 가장 오래 걸린 시간을 돌려준다.
func callAll(t *testing.T, s *pgstore.Store, check func(name string, err error)) (slowest time.Duration) {
	t.Helper()
	var mu sync.Mutex
	var wg sync.WaitGroup
	for name, call := range everyMethod(s) {
		wg.Go(func() {
			began := time.Now()
			err := call(context.Background())
			mu.Lock()
			defer mu.Unlock()
			slowest = max(slowest, time.Since(began))
			check(name, err)
		})
	}
	wg.Wait()
	return slowest
}

func TestOutage(t *testing.T) {
	dsn, _ := database(t)
	other := open(t, pgstore.Config{URL: dsn})
	tests := []struct {
		name  string
		begin func(*relay)
		end   func(*relay)
		limit time.Duration // 메서드 하나가 답할 때까지
	}{
		{"접속을 거부하면", (*relay).refuse, (*relay).accept, 200 * time.Millisecond},
		{"응답이 없으면", func(r *relay) { r.setSwallow(true) }, func(r *relay) { r.setSwallow(false) }, 700 * time.Millisecond},
	}
	for _, tt := range tests {
		t.Run(tt.name+" 바로 거절하고, 돌아오면 저절로 낫는다", func(t *testing.T) {
			relay, through := newRelay(t, dsn)
			s := open(t, quick(through))
			down := func(name string, err error) {
				if !errors.Is(err, home.ErrStoreDown) {
					t.Errorf("%s: err = %v", name, err)
				}
			}
			works := func() (ok bool) {
				ok = true
				callAll(t, s, func(name string, err error) { ok = ok && !errors.Is(err, home.ErrStoreDown) })
				return ok
			}
			if !works() {
				t.Fatal("장애 전에 실패한다")
			}
			tt.begin(relay)
			for range 2 {
				if d := callAll(t, s, down); d > tt.limit {
					t.Errorf("답하는 데 %v 걸렸다", d)
				}
			}
			if !s.Ready() {
				t.Error("준비된 뒤에는 장애로 준비 상태를 거두지 않는다")
			}
			tt.end(relay)
			eventually(t, "메서드가 나음", works)
			// 알림 연결도 돌아와야 한다. 다시 접속하면서 울리는 것과 구분하려고 여러 번 확인한다.
			time.Sleep(300 * time.Millisecond)
			for range 3 {
				id := must[string](t)(other.Sessions().Create(t.Context()))
				changed := s.Sessions().Changed()
				check(t, other.Sessions().End(t.Context(), id))
				eventually(t, "알림이 나음", rang(changed))
			}
		})
	}
}

// 서버가 다른 곳에서 다시 뜨면 옛 연결은 끊겼다는 소식 없이 죽는다. 풀에 두면 요청이 하나씩 걸려 실패한다.
func TestSilentlyDeadConnectionsAreNotReused(t *testing.T) {
	dsn, _ := database(t)
	relay, through := newRelay(t, dsn)
	s := open(t, quick(through))
	raw := createToken(t, s, "t")
	callAll(t, s, func(string, error) {}) // 풀의 연결을 모두 연다
	changed := s.Sessions().Changed()
	relay.killSilently()
	eventually(t, "알림 연결이 나음", rang(changed))
	for i := range 6 {
		if _, _, ok, err := s.Tokens().Use(t.Context(), raw); !ok || err != nil {
			t.Errorf("나은 뒤 %d번째 요청: ok = %v, err = %v", i+1, ok, err)
		}
	}
}

// 주 서버가 바뀌는 사이 읽기 전용인 서버에 붙은 연결을 계속 쓰면, 바뀐 뒤에도 낫지 않는다.
func TestReadOnlyServerIsNotKept(t *testing.T) {
	dsn, admin := database(t)
	s := open(t, quick(dsn))
	raw := createToken(t, s, "t")
	name := query[string](t, admin, `SELECT current_database()`)
	restart := func(setting string) {
		exec(t, admin, "ALTER DATABASE "+name+" "+setting)
		exec(t, admin, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = current_database() AND application_name LIKE 'alfredo%'`)
	}
	use := func() error { _, _, _, err := s.Tokens().Use(t.Context(), raw); return err }

	restart("SET default_transaction_read_only = on")
	for range 10 { // 풀의 연결이 모두 새로 붙을 만큼
		if err := use(); !errors.Is(err, home.ErrStoreDown) {
			t.Fatalf("읽기 전용일 때 err = %v", err)
		}
	}
	exec(t, admin, "ALTER DATABASE "+name+" RESET default_transaction_read_only")
	eventually(t, "쓰기가 나음", func() bool { return use() == nil })
}

// 앱이 실패로 답한 일이 나중에 이루어지면 안 된다. 연결이 끊기면 취소도 Postgres 에 닿지 않는다.
func TestAbandonedStatementDoesNotRunLate(t *testing.T) {
	dsn, admin := database(t)
	relay, through := newRelay(t, dsn)
	s, watch := open(t, quick(through)), connect(t, dsn)
	defer watch.Close(context.Background())
	createToken(t, s, "t")
	tx := must[pgx.Tx](t)(admin.Begin(t.Context()))
	_, err := tx.Exec(t.Context(), `SELECT FROM tokens FOR UPDATE`)
	check(t, err)
	failed := make(chan error)
	go func() {
		_, _, err := s.Tokens().Delete(context.Background(), "t")
		failed <- err
	}()
	waiting := func() int {
		return query[int](t, watch, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`)
	}
	eventually(t, "지우기가 행을 기다림", func() bool { return waiting() == 1 })
	relay.refuse()
	if err := <-failed; !errors.Is(err, home.ErrStoreDown) {
		t.Fatalf("err = %v", err)
	}
	eventually(t, "Postgres 가 포기함", func() bool { return waiting() == 0 })
	check(t, tx.Commit(t.Context()))
	if n := query[int](t, watch, `SELECT count(*) FROM tokens`); n != 1 {
		t.Error("실패로 답한 지우기가 뒤늦게 실행됐다")
	}
}

func TestChangesWhileListenIsDown(t *testing.T) {
	tests := []struct {
		name  string
		begin func(*relay)
		end   func(*relay)
	}{
		{"연결이 끊긴 사이", (*relay).refuse, (*relay).accept},
		{"연결이 조용히 죽은 사이", func(r *relay) { r.setSwallow(true) }, func(r *relay) { r.setSwallow(false) }},
	}
	dsn, _ := database(t)
	other := open(t, pgstore.Config{URL: dsn})
	for _, tt := range tests {
		t.Run(tt.name+"의 변화를 다시 연결하며 알린다", func(t *testing.T) {
			relay, through := newRelay(t, dsn)
			s := open(t, quick(through))
			id := must[string](t)(other.Sessions().Create(t.Context()))
			time.Sleep(100 * time.Millisecond) // 처음 연결하며 울린 것이 지나간다
			sessions, registry := s.Sessions().Changed(), s.Registry().Changed()
			tt.begin(relay)
			check(t, other.Sessions().End(t.Context(), id))
			time.Sleep(300 * time.Millisecond)
			if rang(sessions)() || rang(registry)() {
				t.Fatal("끊겼는데 울렸다")
			}
			tt.end(relay)
			eventually(t, "세션 변화를 앎", rang(sessions))
			eventually(t, "등록부 변화를 앎", rang(registry))
			if must[bool](t)(s.Sessions().Alive(t.Context(), id)) {
				t.Error("울린 뒤에 읽었는데 끝낸 세션이 살아 있다")
			}
		})
	}
}

func TestNotReady(t *testing.T) {
	dsn, _ := database(t)
	u, err := url.Parse(dsn)
	check(t, err)
	password, _ := u.User.Password()
	with := func(change func(u *url.URL)) string {
		u := *u
		change(&u)
		return u.String()
	}
	relay, through := newRelay(t, dsn)
	relay.setSwallow(true)
	tests := []struct {
		name, url, reason string
	}{
		{"접속 거부", with(func(u *url.URL) { u.Host = "127.0.0.1:1" }), "connection refused"},
		{"응답 없음", through, "응답이 없음"},
		{"틀린 비밀번호", with(func(u *url.URL) { u.User = url.UserPassword(u.User.Username(), "s3cret") }), "SQLSTATE 28P01"},
		{"없는 데이터베이스", with(func(u *url.URL) { u.Path = "/data1" }), "SQLSTATE 3D000"},
		{"인증서를 확인할 수 없는 서버", with(func(u *url.URL) { u.RawQuery = "sslmode=verify-full" }), "연결이 끊김"},
		{"찾을 수 없는 이름", with(func(u *url.URL) { u.Host, u.RawQuery = "db.invalid", "sslmode=verify-full" }), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name+": 바로 거절하고 주소를 남기지 않는다", func(t *testing.T) {
			c := quick(tt.url)
			var logs *syncBuffer
			c.Log, logs = capture()
			s := start(t, c)
			var said strings.Builder
			slowest := callAll(t, s, func(name string, err error) {
				if !errors.Is(err, home.ErrStoreDown) {
					t.Errorf("%s: err = %v", name, err)
				}
				fmt.Fprintf(&said, "%v %+v\n", err, err)
			})
			if slowest > 100*time.Millisecond {
				t.Errorf("답하는 데 %v 걸렸다", slowest)
			}
			eventually(t, "실패를 기록함", func() bool { return strings.Contains(logs.String(), tt.reason) && logs.String() != "" })
			time.Sleep(450 * time.Millisecond)
			if n := strings.Count(logs.String(), "\n"); n != 1 {
				t.Errorf("같은 실패를 %d번 기록했다", n)
			}
			if s.Ready() {
				t.Error("준비되었다고 한다")
			}
			bad, err := url.Parse(tt.url)
			check(t, err)
			// 짧은 시험용 비밀번호는 다른 낱말에 섞일 수 있어, 특별한 것만 원문으로 찾는다.
			for _, secret := range []string{"s3cret", ":" + password + "@", bad.Host, strings.TrimPrefix(bad.Path, "/"), "user=", "postgres://"} {
				if strings.Contains(said.String()+logs.String(), secret) {
					t.Errorf("오류나 로그에 %q 가 있다\n%s%s", secret, said.String(), logs.String())
				}
			}
		})
	}
	t.Run("늦게 뜬 Postgres 에 저절로 붙는다", func(t *testing.T) {
		s := start(t, quick(through))
		time.Sleep(300 * time.Millisecond)
		if s.Ready() {
			t.Fatal("응답이 없는데 준비되었다고 한다")
		}
		relay.setSwallow(false)
		eventually(t, "준비됨", s.Ready)
	})
}

func TestAppsCreateTablesTogether(t *testing.T) {
	for range 5 {
		dsn, admin := database(t)
		log, logs := capture()
		apps := make([]*pgstore.Store, 3)
		for i := range apps {
			apps[i] = start(t, pgstore.Config{URL: dsn, Log: log})
		}
		for _, s := range apps {
			eventually(t, "준비됨", s.Ready)
		}
		if strings.Contains(logs.String(), "WARN") {
			t.Errorf("표를 동시에 만들다 실패했다: %s", logs.String())
		}
		if n := query[int](t, admin, `SELECT count(*) FROM alfredo_schema`); n != 1 {
			t.Errorf("적용 기록이 %d개다", n)
		}
	}
}

func TestOldVersionStartsOnNewerTables(t *testing.T) {
	dsn, admin := database(t)
	createToken(t, open(t, pgstore.Config{URL: dsn}), "t")
	exec(t, admin, `INSERT INTO alfredo_schema VALUES (999)`)
	exec(t, admin, `ALTER TABLE tokens ADD COLUMN later text`)
	s := open(t, pgstore.Config{URL: dsn})
	if _, _, ok, err := s.Tokens().Use(t.Context(), "raw-t"); !ok || err != nil {
		t.Errorf("ok = %v, err = %v", ok, err)
	}
}
