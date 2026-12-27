package pgstore

import (
	"context"
	"embed"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// 배포하는 동안 바로 전 버전도 같은 표를 쓴다. 적용한 파일은 고치지 않고, 전 버전이 계속 동작하는 변경만 새 번호로 더한다.
//
//go:embed migrations/*.sql
var migrations embed.FS

const migrateLock = 0x616c6672 // "alfr"

// migrate 는 아직 적용하지 않은 번호만 적용한다. 모르는 더 높은 번호가 있으면 되돌린 옛 버전이라 그대로 쓴다.
func migrate(ctx context.Context, conn *pgx.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, migrateTimeout)
	defer cancel()
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		// 다른 앱이 표를 만드는 동안 기다리므로 문장의 시간 제한을 푼다. 전체는 ctx 가 제한한다.
		if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = 0`); err != nil {
			return err
		}
		// CREATE TABLE IF NOT EXISTS 도 동시에 실행하면 실패하므로 잠금이 먼저다.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrateLock); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS alfredo_schema (version int PRIMARY KEY)`); err != nil {
			return err
		}
		var applied int
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(version), 0) FROM alfredo_schema`).Scan(&applied); err != nil {
			return err
		}
		for _, f := range files {
			version, err := strconv.Atoi(f.Name()[:3])
			if err != nil {
				return fmt.Errorf("표를 만드는 파일의 이름: %w", err)
			}
			if version <= applied {
				continue
			}
			query, err := migrations.ReadFile("migrations/" + f.Name())
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(query)); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO alfredo_schema VALUES ($1)`, version); err != nil {
				return err
			}
		}
		return nil
	})
}
