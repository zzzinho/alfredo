// Package pgstore 는 앱의 상태를 Postgres 에 둔다. 앱 여러 개가 같은 데이터베이스를 쓴다.
package pgstore

import (
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/zzzinho/alfredo/internal/home"
	"github.com/zzzinho/alfredo/internal/httpapi"
)

const (
	maxConns       = 5
	migrateTimeout = 30 * time.Second

	// 알림은 "이 표를 다시 읽어라" 는 뜻의 종류만 담는다.
	channel         = "alfredo"
	tokensChanged   = "tokens"
	sessionsChanged = "sessions"
	registryChanged = "registry"
)

type Store struct {
	db       *sql.DB
	listener *pgx.ConnConfig
	log      *slog.Logger
	timeout  time.Duration
	retry    time.Duration
	ping     time.Duration
	ready    atomic.Bool

	tokens   *tokens
	sessions *sessions
	registry *registry
}

// New 는 접속하지 않는다. Run 이 준비를 마칠 때까지 모든 메서드는 home.ErrStoreDown 이다.
func New(c Config) (*Store, error) {
	c = c.withDefaults()
	if len(c.Key) != KeySize {
		return nil, fmt.Errorf("저장 키는 %d바이트여야 합니다", KeySize)
	}
	if c.Password == "" {
		return nil, errors.New("웹 로그인 비밀번호가 비어 있습니다")
	}
	cc, err := c.connConfig()
	if err != nil {
		return nil, err
	}
	s := &Store{log: c.Log, timeout: c.Timeout, retry: c.ConnectTimeout, ping: c.PingEvery, db: stdlib.OpenDB(*cc)}
	s.db.SetMaxOpenConns(maxConns)
	s.db.SetMaxIdleConns(maxConns)
	s.listener = cc.Copy()
	s.listener.RuntimeParams["application_name"] = "alfredo-listen"

	s.tokens = &tokens{Store: s, key: deriveKey(c.Key, "token")}
	s.sessions = &sessions{Store: s, key: deriveKey(c.Key, "session "+c.Password)}
	s.registry = &registry{Store: s, key: deriveKey(c.Key, "pairing")}
	return s, nil
}

func (s *Store) Tokens() httpapi.Tokens     { return s.tokens }
func (s *Store) Sessions() httpapi.Sessions { return s.sessions }
func (s *Store) Registry() home.Registry    { return s.registry }

// Ready 는 한 번이라도 접속해 표를 확인했는지다. 나중에 끊겨도 true 다.
func (s *Store) Ready() bool { return s.ready.Load() }

// Run 은 ctx 가 끝날 때까지 접속을 유지하고, 끝나면 모든 연결을 닫는다. 한 번만 부른다.
func (s *Store) Run(ctx context.Context) {
	defer s.db.Close()
	failure := ""
	for {
		err := s.listen(ctx, func() {
			s.log.Info("Postgres 에 연결했습니다")
			failure = ""
		})
		if ctx.Err() != nil {
			return
		}
		s.dropIdle()
		if r := reason(err); r != failure {
			s.log.Warn("Postgres 에 연결할 수 없습니다. 연결될 때까지 다시 시도합니다", "reason", r)
			failure = r
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.retry):
		}
	}
}

// dropIdle 은 풀의 쉬는 연결을 버린다. 알림 연결이 죽었으면 이들도 소식 없이 죽었을 수 있고,
// 두면 요청마다 하나씩 걸려 제한 시간 뒤에 실패한다.
func (s *Store) dropIdle() {
	s.db.SetMaxIdleConns(0)
	s.db.SetMaxIdleConns(maxConns)
}

func (s *Store) listen(ctx context.Context, connected func()) error {
	conn, err := pgx.ConnectConfig(ctx, s.listener)
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.timeout)
		defer cancel()
		conn.Close(ctx)
	}()
	if err := migrate(ctx, conn); err != nil {
		return err
	}
	if err := s.send(ctx, conn, "LISTEN "+channel); err != nil {
		return err
	}
	s.ready.Store(true)
	connected()
	// 끊긴 사이의 알림은 다시 오지 않는다. LISTEN 뒤에 울려야 읽는 쪽이 그 사이의 변화를 놓치지 않는다.
	for _, kind := range []string{tokensChanged, sessionsChanged, registryChanged} {
		s.changed(kind)
	}
	for {
		wait, cancel := context.WithTimeout(ctx, s.ping)
		n, err := conn.WaitForNotification(wait)
		cancel()
		switch {
		case err == nil:
			s.changed(n.Payload)
		case wait.Err() == nil || ctx.Err() != nil:
			return err
		default: // 조용히 끊긴 연결은 말을 걸어 봐야 드러난다
			if err := s.send(ctx, conn, "SELECT 1"); err != nil {
				return err
			}
		}
	}
}

func (s *Store) send(ctx context.Context, conn *pgx.Conn, query string) error {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	_, err := conn.Exec(ctx, query)
	return err
}

func (s *Store) changed(kind string) {
	switch kind {
	case tokensChanged:
		s.tokens.denied.forget()
	case sessionsChanged:
		s.sessions.ring()
	case registryChanged:
		s.registry.ring()
	}
}

// do 는 메서드 호출 하나가 Postgres 를 기다리는 시간을 모두 합쳐 제한한다.
func (s *Store) do(ctx context.Context, f func(ctx context.Context) error) error {
	if !s.Ready() {
		return fmt.Errorf("%w (아직 연결하지 못함)", home.ErrStoreDown)
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	return storeError(f(ctx))
}

func (s *Store) exec(ctx context.Context, query string, args ...any) error {
	return s.do(ctx, func(ctx context.Context) error {
		_, err := s.db.ExecContext(ctx, query, args...)
		return err
	})
}

// storeError 는 약속한 답이 아닌 오류를 "물어볼 수 없음" 으로 바꾼다.
// pgx 의 오류에는 주소와 계정이 들어 있어 원문을 감싸지 않는다.
func storeError(err error) error {
	for _, answer := range []error{home.ErrNotFound, home.ErrNameTaken, home.ErrInvalid} {
		if err == nil || errors.Is(err, answer) {
			return err
		}
	}
	if e, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch e.Code[:2] {
		case "22": // 글자에 NUL 이 있는 것처럼 저장할 수 없는 값
			return home.ErrInvalid
		case "23": // 제약 위반
			return fmt.Errorf("저장소가 받지 않은 값입니다 (%s)", reason(err))
		}
	}
	return fmt.Errorf("%w (%s)", home.ErrStoreDown, reason(err))
}

func reason(err error) string {
	if e, ok := errors.AsType[*pgconn.PgError](err); ok {
		return "SQLSTATE " + e.Code
	}
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return "서버 이름을 찾지 못함"
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return "서버 인증서를 믿을 수 없음"
	}
	if e, ok := errors.AsType[syscall.Errno](err); ok {
		return e.Error()
	}
	if errors.Is(err, context.Canceled) {
		return "요청이 취소됨"
	}
	if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() || errors.Is(err, context.DeadlineExceeded) {
		return "응답이 없음"
	}
	return "연결이 끊김"
}

func isCode(err error, code string) bool {
	e, ok := errors.AsType[*pgconn.PgError](err)
	return ok && e.Code == code
}

type macKey []byte

func deriveKey(key []byte, use string) macKey {
	k, err := hkdf.Key(sha256.New, key, nil, "alfredo "+use, sha256.Size)
	if err != nil {
		panic(err) // 길이가 상수라 실패하지 않는다
	}
	return k
}

// seal 의 mac 은 행을 찾는 값이고, proof 는 찾은 행을 앱이 직접 확인하는 값이다.
// proof 는 물어볼 때 보내지 않는다. 표의 주인은 비교 방법까지 바꿀 수 있어, Postgres 가 찾았다는 답만 믿으면
// 저장 키를 모르는 사람이 심은 행이 통한다.
func (k macKey) seal(value string) (mac, proof []byte) {
	h := hmac.New(sha512.New, k)
	h.Write([]byte(value))
	sum := h.Sum(nil)
	return sum[:32], sum[32:]
}

// bell 은 다음 변화 때 닫히는 채널을 나눠 준다.
type bell struct {
	mu sync.Mutex
	ch chan struct{}
}

func (b *bell) Changed() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ch == nil {
		b.ch = make(chan struct{})
	}
	return b.ch
}

func (b *bell) ring() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ch != nil {
		close(b.ch)
		b.ch = nil
	}
}
