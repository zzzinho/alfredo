package pgstore_test

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/zzzinho/alfredo/internal/home"
	"github.com/zzzinho/alfredo/internal/httpapi"
	"github.com/zzzinho/alfredo/internal/pgstore"
)

const testPassword = "correct horse battery"

var testKey = bytes.Repeat([]byte{7}, pgstore.KeySize)

// database 는 시험 하나만 쓰는 빈 데이터베이스와 그 관리용 연결이다.
func database(t *testing.T) (dsn string, admin *pgx.Conn) {
	t.Helper()
	server := os.Getenv("ALFREDO_TEST_DATABASE_URL")
	if server == "" {
		if os.Getenv("CI") == "true" {
			t.Fatal("CI 에서는 ALFREDO_TEST_DATABASE_URL 이 있어야 한다")
		}
		t.Skip("ALFREDO_TEST_DATABASE_URL 이 없다")
	}
	name := "t_" + strings.ToLower(rand.Text())
	root := connect(t, server)
	exec(t, root, "CREATE DATABASE "+name)
	t.Cleanup(func() {
		exec(t, root, "DROP DATABASE "+name+" WITH (FORCE)")
		root.Close(context.Background())
	})
	u, err := url.Parse(server)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	admin = connect(t, u.String())
	t.Cleanup(func() { admin.Close(context.Background()) })
	return u.String(), admin
}

func connect(t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func exec(t *testing.T, conn *pgx.Conn, query string, args ...any) {
	t.Helper()
	if _, err := conn.Exec(context.Background(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func query[T any](t *testing.T, conn *pgx.Conn, query string, args ...any) (v T) {
	t.Helper()
	if err := conn.QueryRow(context.Background(), query, args...).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// start 는 c 의 빈 칸을 채워 앱 하나의 저장소를 돌린다. 준비를 기다리지 않는다.
func start(t *testing.T, c pgstore.Config) *pgstore.Store {
	t.Helper()
	if c.Key == nil {
		c.Key = testKey
	}
	c.Password = cmp.Or(c.Password, testPassword)
	s, err := pgstore.New(c)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return s
}

func open(t *testing.T, c pgstore.Config) *pgstore.Store {
	t.Helper()
	s := start(t, c)
	eventually(t, "준비됨", s.Ready)
	return s
}

// twoApps 는 같은 데이터베이스를 쓰는 앱 둘이다.
func twoApps(t *testing.T) (a, b *pgstore.Store, admin *pgx.Conn) {
	t.Helper()
	dsn, admin := database(t)
	return open(t, pgstore.Config{URL: dsn}), open(t, pgstore.Config{URL: dsn}), admin
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("5초를 기다려도 %s 이(가) 아니다", what)
		}
	}
}

func rang(ch <-chan struct{}) func() bool {
	return func() bool {
		select {
		case <-ch:
			return true
		default:
			return false
		}
	}
}

func must[T any](t *testing.T) func(v T, err error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func createToken(t *testing.T, s *pgstore.Store, id string) (raw string) {
	t.Helper()
	raw = "raw-" + id
	check(t, s.Tokens().Create(t.Context(), httpapi.Token{ID: id, Name: id, CreatedAt: time.Now()}, raw))
	return raw
}

// everyMethod 는 저장소의 모든 메서드를 한 번씩 부른다.
func everyMethod(s *pgstore.Store) map[string]func(context.Context) error {
	tk, ss, r := s.Tokens(), s.Sessions(), s.Registry()
	return map[string]func(context.Context) error{
		"Use":               func(c context.Context) error { _, _, _, err := tk.Use(c, "x"); return err },
		"Exists":            func(c context.Context) error { _, err := tk.Exists(c, "x"); return err },
		"List":              func(c context.Context) error { _, err := tk.List(c); return err },
		"CreateToken":       func(c context.Context) error { return tk.Create(c, httpapi.Token{ID: rand.Text()}, rand.Text()) },
		"Delete":            func(c context.Context) error { _, _, err := tk.Delete(c, "x"); return err },
		"CreateSession":     func(c context.Context) error { _, err := ss.Create(c); return err },
		"Alive":             func(c context.Context) error { _, err := ss.Alive(c, "x"); return err },
		"End":               func(c context.Context) error { return ss.End(c, "x") },
		"Names":             func(c context.Context) error { _, err := r.Names(c, 1); return err },
		"NameDevice":        func(c context.Context) error { _, err := r.NameDevice(c, 1, "1-1", "전구"); return err },
		"Rename":            func(c context.Context) error { return r.Rename(c, 1, "1-1", "전구", "") },
		"FindName":          func(c context.Context) error { _, err := r.FindName(c, 1, "전구"); return err },
		"ForgetNode":        func(c context.Context) error { return r.ForgetNode(c, 1, 9) },
		"SavePairing":       func(c context.Context) error { return r.SavePairing(c, 1, 9, "f") },
		"PairedNodes":       func(c context.Context) error { _, err := r.PairedNodes(c, 1, "f"); return err },
		"ReserveCommission": func(c context.Context) error { return r.ReserveCommission(c, "x", time.Minute) },
		"ReleaseCommission": func(c context.Context) error { return r.ReleaseCommission(c, "x") },
		"SaveCommission":    func(c context.Context) error { return r.SaveCommission(c, home.Commission{ID: "x", Status: "running"}) },
		"Commissions":       func(c context.Context) error { _, err := r.Commissions(c); return err },
	}
}

// relay 는 앱과 Postgres 사이에서 장애를 흉내 낸다.
type relay struct {
	t      *testing.T
	target string
	addr   string

	mu      sync.Mutex
	ln      net.Listener
	conns   []*wire
	swallow bool
}

// wire 는 앱이 연 연결 하나다.
type wire struct {
	in, out net.Conn
	dead    bool // 끊겼지만 어느 쪽에도 알려지지 않았다
}

func newRelay(t *testing.T, dsn string) (r *relay, through string) {
	t.Helper()
	u, err := url.Parse(dsn)
	check(t, err)
	r = &relay{t: t, target: u.Host, addr: "127.0.0.1:0"}
	r.accept()
	t.Cleanup(r.refuse)
	u.Host = r.addr
	return r, u.String()
}

func (r *relay) accept() {
	ln, err := net.Listen("tcp", r.addr)
	check(r.t, err)
	r.addr = ln.Addr().String()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ln = ln
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", r.target)
			if err != nil {
				in.Close()
				continue
			}
			w := &wire{in: in, out: out}
			r.mu.Lock()
			r.conns = append(r.conns, w)
			r.mu.Unlock()
			go r.pipe(w, in, out)
			go r.pipe(w, out, in)
		}
	}()
}

func (r *relay) pipe(w *wire, dst, src net.Conn) {
	defer dst.Close()
	buf := make([]byte, 32<<10)
	for {
		n, err := src.Read(buf)
		if err != nil {
			return
		}
		r.mu.Lock()
		swallow := r.swallow || w.dead
		r.mu.Unlock()
		if swallow {
			continue
		}
		if _, err := dst.Write(buf[:n]); err != nil {
			return
		}
	}
}

// refuse 는 열린 연결을 끊고 새 접속을 거부한다. accept 로 돌아온다.
func (r *relay) refuse() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ln.Close()
	for _, w := range r.conns {
		w.in.Close()
		w.out.Close()
	}
	r.conns = nil
}

// killSilently 는 지금 열린 연결만 응답 없이 만든다. 새 연결은 정상이다.
func (r *relay) killSilently() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, w := range r.conns {
		w.dead = true
	}
}

// setSwallow 는 연결을 둔 채 오가는 바이트를 버린다.
func (r *relay) setSwallow(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.swallow = on
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func capture() (*slog.Logger, *syncBuffer) {
	var b syncBuffer
	return slog.New(slog.NewTextHandler(io.Writer(&b), nil)), &b
}
