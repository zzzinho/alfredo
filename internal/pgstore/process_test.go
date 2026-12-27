package pgstore_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	osexec "os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
	"github.com/zzzinho/alfredo/internal/pgstore"
)

const workerEnv = "PGSTORE_TEST_WORKER"

// 시험 바이너리를 다시 띄워 진짜 다른 프로세스인 앱으로 쓴다.
func TestMain(m *testing.M) {
	if job := os.Getenv(workerEnv); job != "" {
		if err := work(job); err != nil {
			fmt.Println("error", err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

const hammerFor = 3500 * time.Millisecond

// work 는 준비되면 "ready" 를 쓰고, 한 줄을 받으면 일을 시작해 결과를 쓴다.
func work(job string) error {
	ctx := context.Background()
	s, err := pgstore.New(pgstore.Config{URL: os.Getenv("ALFREDO_TEST_DATABASE_URL"), Key: testKey, Password: testPassword})
	if err != nil {
		return err
	}
	go s.Run(ctx)
	for !s.Ready() {
		time.Sleep(5 * time.Millisecond)
	}
	fmt.Println("ready")
	bufio.NewReader(os.Stdin).ReadString('\n')
	switch job {
	case "hammer":
		var allowed atomic.Int64
		var failed atomic.Value
		var wg sync.WaitGroup
		end := time.Now().Add(hammerFor)
		for range 4 {
			wg.Go(func() {
				for time.Now().Before(end) {
					_, wait, ok, err := s.Tokens().Use(ctx, "raw-hammer")
					if err != nil || !ok {
						failed.Store(fmt.Sprint(ok, err))
						return
					}
					if wait == 0 {
						allowed.Add(1)
					}
				}
			})
		}
		wg.Wait()
		if v := failed.Load(); v != nil {
			return errors.New(v.(string))
		}
		fmt.Println(allowed.Load())
	case "commission":
		if err := s.Registry().ReserveCommission(ctx, "dead", time.Second); err != nil {
			return err
		}
		fmt.Println("reserved")
		select {} // 죽을 때까지 쥐고 있는다
	}
	return nil
}

type worker struct {
	t   *testing.T
	cmd *osexec.Cmd
	in  io.Writer
	out *bufio.Scanner
}

func spawn(t *testing.T, job, dsn string) *worker {
	t.Helper()
	cmd := osexec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), workerEnv+"="+job, "ALFREDO_TEST_DATABASE_URL="+dsn)
	in, err := cmd.StdinPipe()
	check(t, err)
	out, err := cmd.StdoutPipe()
	check(t, err)
	check(t, cmd.Start())
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
	})
	w := &worker{t, cmd, in, bufio.NewScanner(out)}
	if got := w.line(); got != "ready" {
		t.Fatal(got)
	}
	return w
}

func (w *worker) line() string {
	w.out.Scan()
	return strings.TrimSpace(w.out.Text())
}

func TestTwoProcessesShareOneRequestLimit(t *testing.T) {
	dsn, admin := database(t)
	// 서버의 기본 격리 수준이 더 엄격해도 겹친 요청이 실패하지 않아야 한다.
	exec(t, admin, fmt.Sprintf("ALTER DATABASE %s SET default_transaction_isolation = 'repeatable read'", query[string](t, admin, "SELECT current_database()")))
	createToken(t, open(t, pgstore.Config{URL: dsn}), "hammer")
	a, b := spawn(t, "hammer", dsn), spawn(t, "hammer", dsn)
	fmt.Fprintln(a.in)
	fmt.Fprintln(b.in)
	outA, outB := a.line(), b.line()
	nA, errA := strconv.Atoi(outA)
	nB, errB := strconv.Atoi(outB)
	if errA != nil || errB != nil {
		t.Fatal(outA, outB)
	}
	if nA+nB != 63 {
		t.Errorf("3.5초 동안 %d+%d번 허용했다, 60번과 초당 1번으로 63번이어야 한다", nA, nB)
	}
}

func TestKilledProcessFreesTheSlotAfterLease(t *testing.T) {
	dsn, _ := database(t)
	s := open(t, pgstore.Config{URL: dsn})
	w := spawn(t, "commission", dsn)
	fmt.Fprintln(w.in)
	if got := w.line(); got != "reserved" {
		t.Fatal(got)
	}
	check(t, w.cmd.Process.Kill())
	if err := s.Registry().ReserveCommission(t.Context(), "next", time.Minute); !errors.Is(err, home.ErrCommissionBusy) {
		t.Fatalf("err = %v, lease 전에 자리가 풀렸다", err)
	}
	eventually(t, "자리가 풀림", func() bool {
		return s.Registry().ReserveCommission(t.Context(), "next", time.Minute) == nil
	})
}
