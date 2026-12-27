package pgstore

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"database/sql"
	"errors"

	"github.com/zzzinho/alfredo/internal/httpapi"
)

type sessions struct {
	*Store
	bell
	key macKey // 비밀번호에도 묶여 있어, 비밀번호를 바꾸면 전에 저장한 행은 어느 id 와도 맞지 않는다
}

func (s *sessions) Create(ctx context.Context) (string, error) {
	id := rand.Text()
	mac, proof := s.key.seal(id)
	err := s.exec(ctx, `WITH expired AS (DELETE FROM sessions WHERE expires_at <= clock_timestamp())
		INSERT INTO sessions (mac, proof, expires_at) VALUES ($1, $2, clock_timestamp() + make_interval(secs => $3))`,
		mac, proof, httpapi.SessionTTL.Seconds())
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *sessions) Alive(ctx context.Context, id string) (alive bool, err error) {
	mac, proof := s.key.seal(id)
	err = s.do(ctx, func(ctx context.Context) error {
		var stored []byte
		err := s.db.QueryRowContext(ctx, `SELECT proof FROM sessions WHERE mac = $1 AND expires_at > clock_timestamp()`, mac).Scan(&stored)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		alive = err == nil && hmac.Equal(stored, proof)
		return err
	})
	return alive, err
}

func (s *sessions) End(ctx context.Context, id string) error {
	mac, _ := s.key.seal(id)
	return s.exec(ctx, `WITH ended AS (DELETE FROM sessions WHERE mac = $1 RETURNING 1)
		SELECT pg_notify($2, $3) FROM ended`, mac, channel, sessionsChanged)
}
