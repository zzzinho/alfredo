package pgstore

import (
	"context"
	"crypto/hmac"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/zzzinho/alfredo/internal/httpapi"
)

const (
	unknownTokenFor = time.Minute
	maxDenied       = 10_000

	tokenColumns = `id, name, created_at, last_used_at`
)

// 시각은 Postgres 의 시계만 쓴다. clock_timestamp() 를 바깥에서 한 번 읽어 두면, 행 잠금을 기다리는 사이 낡은 값이 된다.
var (
	// nextRest 는 이 요청까지 쓰면 다 회복되는 때다. 회복 시각은 지금부터 burst 를 넘게 앞설 수 없으므로,
	// 두 배를 넘으면 시계가 뒤로 간 것으로 보고 버린다. 딱 맞게 자르면 조금 낡은 시각만으로 제한이 풀린다.
	nextRest = fmt.Sprintf(`CASE WHEN rested_at > clock_timestamp() + interval '%[1]f s' * 2 THEN clock_timestamp()
		ELSE greatest(rested_at, clock_timestamp()) END + interval '%[2]f s'`, burst.Seconds(), httpapi.RequestEvery.Seconds())
	excess = fmt.Sprintf(`(%s - clock_timestamp() - interval '%f s')`, nextRest, burst.Seconds())

	// 한 문장이라야 겹친 요청이 같은 여유를 두 번 쓰지 못한다. 틀린 토큰과 넘친 요청은 0행이라 쓰기가 없다.
	spendToken = `UPDATE tokens SET rested_at = ` + nextRest + `, last_used_at = clock_timestamp()
		WHERE mac = $1 AND ` + excess + ` <= interval '0' RETURNING ` + tokenColumns + `, proof`
	// 따로 읽어야 방금 지운 토큰을 "제한 초과" 로 잘못 답하지 않는다.
	refusedToken = `SELECT ` + tokenColumns + `, proof, extract(epoch FROM ` + excess + `)::float8 FROM tokens WHERE mac = $1`
)

const burst = httpapi.RequestBurst * httpapi.RequestEvery

type tokens struct {
	*Store
	key    macKey
	denied denials
}

func scanToken(row interface{ Scan(...any) error }, more ...any) (t httpapi.Token, err error) {
	err = row.Scan(append([]any{&t.ID, &t.Name, &t.CreatedAt, &t.LastUsedAt}, more...)...)
	t.CreatedAt = t.CreatedAt.UTC()
	if t.LastUsedAt != nil {
		*t.LastUsedAt = t.LastUsedAt.UTC()
	}
	return t, err
}

func (s *tokens) Use(ctx context.Context, raw string) (t httpapi.Token, wait time.Duration, ok bool, err error) {
	mac, proof := s.key.seal(raw)
	d, seen := s.denied.find(string(mac))
	if d.wait > 0 {
		return d.token, d.wait, true, nil
	}
	if d.unknown {
		return httpapi.Token{}, 0, false, nil
	}
	err = s.do(ctx, func(ctx context.Context) error {
		var stored []byte
		t, err = scanToken(s.db.QueryRowContext(ctx, spendToken, mac), &stored)
		if err == nil && hmac.Equal(stored, proof) {
			return nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var seconds float64
		t, err = scanToken(s.db.QueryRowContext(ctx, refusedToken, mac), &stored, &seconds)
		if errors.Is(err, sql.ErrNoRows) || err == nil && !hmac.Equal(stored, proof) {
			d = denial{unknown: true}
			s.denied.remember(string(mac), d, unknownTokenFor, seen)
			return nil
		}
		if err != nil {
			return err
		}
		wait = time.Duration(seconds * float64(time.Second))
		s.denied.remember(string(mac), denial{token: t}, wait, seen)
		if wait <= 0 { // 두 문장 사이에 회복됐다. 쓰지 않았으므로 허용으로 읽히면 안 된다
			wait = time.Second
		}
		return nil
	})
	if err != nil || d.unknown {
		return httpapi.Token{}, 0, false, err
	}
	return t, wait, true, nil
}

func (s *tokens) Exists(ctx context.Context, id string) (exists bool, err error) {
	err = s.do(ctx, func(ctx context.Context) error {
		return s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM tokens WHERE id = $1)`, id).Scan(&exists)
	})
	return exists, err
}

func (s *tokens) List(ctx context.Context) (list []httpapi.Token, err error) {
	err = s.do(ctx, func(ctx context.Context) error {
		list, err = collect(ctx, s.db, func(rows *sql.Rows) (httpapi.Token, error) { return scanToken(rows) },
			`SELECT `+tokenColumns+` FROM tokens ORDER BY seq`)
		return err
	})
	return list, err
}

func (s *tokens) Create(ctx context.Context, t httpapi.Token, raw string) error {
	defer s.denied.forget() // 방금 만든 토큰을 모르는 토큰으로 기억하고 있을 수 있다
	mac, proof := s.key.seal(raw)
	return s.exec(ctx, `WITH created AS (INSERT INTO tokens (id, name, mac, proof, created_at, last_used_at) VALUES ($1, $2, $3, $4, $5, $6) RETURNING 1)
		SELECT pg_notify($7, $8) FROM created`, t.ID, t.Name, mac, proof, t.CreatedAt, t.LastUsedAt, channel, tokensChanged)
}

func (s *tokens) Delete(ctx context.Context, id string) (t httpapi.Token, ok bool, err error) {
	defer s.denied.forget()
	err = s.do(ctx, func(ctx context.Context) error {
		var notified string
		t, err = scanToken(s.db.QueryRowContext(ctx, `WITH deleted AS (DELETE FROM tokens WHERE id = $1 RETURNING `+tokenColumns+`)
			SELECT `+tokenColumns+`, pg_notify($2, $3)::text FROM deleted`, id, channel, tokensChanged), &notified)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		ok = err == nil
		return err
	})
	return t, ok, err
}

// denials 는 거부만 기억한다. 지운 토큰 하나로 모든 연결을 차지하지 못하게 하는 용도다.
// 허용을 기억하면 지운 토큰이 그동안 통한다.
type denials struct {
	mu    sync.Mutex
	byMAC map[string]denial
	epoch int
}

type denial struct {
	unknown bool
	token   httpapi.Token
	wait    time.Duration // find 가 채운다
	until   time.Time
}

// find 의 epoch 은 remember 에 그대로 넘긴다.
func (d *denials) find(mac string) (found denial, epoch int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	found = d.byMAC[mac]
	left := time.Until(found.until)
	if left <= 0 {
		delete(d.byMAC, mac)
		return denial{}, d.epoch
	}
	if !found.unknown {
		found.wait = left
	}
	return found, d.epoch
}

// remember 는 물어보는 사이 토큰이 바뀌었으면 기억하지 않는다. 그 답은 바뀌기 전의 것일 수 있다.
func (d *denials) remember(mac string, v denial, keep time.Duration, epoch int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if epoch != d.epoch || keep <= 0 {
		return
	}
	if d.byMAC == nil {
		d.byMAC = map[string]denial{}
	}
	for old := range d.byMAC {
		if len(d.byMAC) < maxDenied {
			break
		}
		delete(d.byMAC, old)
	}
	v.until = time.Now().Add(keep)
	d.byMAC[mac] = v
}

func (d *denials) forget() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.epoch++
	clear(d.byMAC)
}
