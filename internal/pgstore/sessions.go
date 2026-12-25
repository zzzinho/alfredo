package pgstore

import (
	"context"
	"crypto/rand"

	"github.com/zzzinho/alfredo/internal/httpapi"
)

type sessions struct {
	*Store
	bell
	key macKey // 비밀번호에도 묶여 있어, 비밀번호를 바꾸면 전에 저장한 mac 은 어느 id 와도 맞지 않는다
}

func (s *sessions) Create(ctx context.Context) (string, error) {
	id := rand.Text()
	err := s.exec(ctx, `WITH expired AS (DELETE FROM sessions WHERE expires_at <= clock_timestamp())
		INSERT INTO sessions VALUES ($1, clock_timestamp() + make_interval(secs => $2))`,
		s.key.mac(id), httpapi.SessionTTL.Seconds())
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *sessions) Alive(ctx context.Context, id string) (alive bool, err error) {
	err = s.do(ctx, func(ctx context.Context) error {
		return s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM sessions WHERE mac = $1 AND expires_at > clock_timestamp())`,
			s.key.mac(id)).Scan(&alive)
	})
	return alive, err
}

func (s *sessions) End(ctx context.Context, id string) error {
	return s.exec(ctx, `WITH ended AS (DELETE FROM sessions WHERE mac = $1 RETURNING 1)
		SELECT pg_notify($2, $3) FROM ended`, s.key.mac(id), channel, sessionsChanged)
}
