package pgstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
)

const (
	uniqueViolation   = "23505"
	commissionHistory = 10
)

type registry struct {
	*Store
	bell
	key macKey
}

func number(n uint64) string { return strconv.FormatUint(n, 10) }

func (r *registry) Names(ctx context.Context, fabric uint64) (names map[home.DeviceID]string, err error) {
	err = r.do(ctx, func(ctx context.Context) error {
		names, err = r.names(ctx, fabric)
		return err
	})
	return names, err
}

func (r *registry) names(ctx context.Context, fabric uint64) (map[home.DeviceID]string, error) {
	type row struct {
		id   home.DeviceID
		name string
	}
	rows, err := collect(ctx, r.db, func(rows *sql.Rows) (v row, err error) { return v, rows.Scan(&v.id, &v.name) },
		`SELECT device_id, name FROM names WHERE fabric = $1`, number(fabric))
	names := make(map[home.DeviceID]string, len(rows))
	for _, v := range rows {
		names[v.id] = v.name
	}
	return names, err
}

// NameDevice 는 기기마다 따로 커밋한다. 여러 기기를 한 트랜잭션에 묶으면 앱끼리 교착에 빠진다.
func (r *registry) NameDevice(ctx context.Context, fabric uint64, id home.DeviceID, base string) (name string, err error) {
	err = r.do(ctx, func(ctx context.Context) error {
		for {
			names, err := r.names(ctx, fabric)
			if err != nil {
				return err
			}
			if named, ok := names[id]; ok {
				name = named
				return nil
			}
			used := make(map[string]bool, len(names))
			for _, n := range names {
				used[home.NameKey(n)] = true
			}
			name = base
			for i := 2; used[home.NameKey(name)]; i++ {
				name = fmt.Sprintf("%s %d", base, i)
			}
			// 0행이면 그 사이 누가 이 기기의 이름을 정했거나 이 이름을 썼다. 다시 읽으면 어느 쪽인지 안다.
			res, err := r.db.ExecContext(ctx, `WITH named AS (INSERT INTO names VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING RETURNING 1)
				SELECT pg_notify($5, $6) FROM named`, number(fabric), id, name, home.NameKey(name), channel, registryChanged)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n == 1 {
				return err
			}
		}
	})
	return name, err
}

func (r *registry) Rename(ctx context.Context, fabric uint64, id home.DeviceID, name string, evict home.DeviceID) error {
	return r.do(ctx, func(ctx context.Context) error {
		for {
			err := r.locked(ctx, fabric, func(tx *sql.Tx) error { return rename(ctx, tx, fabric, id, name, evict) })
			// NameDevice 는 잠금을 잡지 않아서, 주인이 없는 것을 본 뒤에 그 이름을 가져갈 수 있다.
			if !isCode(err, uniqueViolation) {
				return err
			}
		}
	})
}

func rename(ctx context.Context, tx *sql.Tx, fabric uint64, id home.DeviceID, name string, evict home.DeviceID) error {
	key := home.NameKey(name)
	var holder home.DeviceID
	err := tx.QueryRowContext(ctx, `SELECT device_id FROM names WHERE fabric = $1 AND name_key = $2`, number(fabric), key).Scan(&holder)
	switch {
	case errors.Is(err, sql.ErrNoRows) || err == nil && holder == id:
	case err != nil:
		return err
	case holder != evict:
		return &home.NameHeldError{Holder: holder}
	default:
		if _, err := tx.ExecContext(ctx, `DELETE FROM names WHERE fabric = $1 AND device_id = $2`, number(fabric), evict); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `WITH renamed AS (INSERT INTO names VALUES ($1, $2, $3, $4)
		ON CONFLICT (fabric, device_id) DO UPDATE SET name = excluded.name, name_key = excluded.name_key RETURNING 1)
		SELECT pg_notify($5, $6) FROM renamed`, number(fabric), id, name, key, channel, registryChanged)
	return err
}

// locked 는 여러 행을 바꾸는 일을 fabric 마다 줄 세운다. 서로의 이름을 맞바꾸는 요청이 겹치면 교착에 빠진다.
func (r *registry) locked(ctx context.Context, fabric uint64, f func(tx *sql.Tx) error) error {
	return r.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('alfredo names ' || $1::text, 0))`, number(fabric)); err != nil {
			return err
		}
		return f(tx)
	})
}

func (r *registry) inTx(ctx context.Context, f func(tx *sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *registry) FindName(ctx context.Context, fabric uint64, name string) (id home.DeviceID, err error) {
	err = r.do(ctx, func(ctx context.Context) error {
		err := r.db.QueryRowContext(ctx, `SELECT device_id FROM names WHERE fabric = $1 AND name_key = $2`,
			number(fabric), home.NameKey(name)).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return home.ErrNotFound
		}
		return err
	})
	return id, err
}

func (r *registry) ForgetNode(ctx context.Context, fabric, node uint64) error {
	return r.do(ctx, func(ctx context.Context) error {
		return r.locked(ctx, fabric, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `WITH unnamed AS (DELETE FROM names WHERE fabric = $1 AND starts_with(device_id, $2 || '-') RETURNING 1),
				unpaired AS (DELETE FROM pairings WHERE fabric = $1 AND node = $2)
				SELECT pg_notify($3, $4) FROM unnamed`, number(fabric), number(node), channel, registryChanged)
			return err
		})
	})
}

func (r *registry) SavePairing(ctx context.Context, fabric, node uint64, fingerprint string) error {
	return r.exec(ctx, `INSERT INTO pairings VALUES ($1, $2, $3) ON CONFLICT (fabric, node) DO UPDATE SET mac = excluded.mac`,
		number(fabric), number(node), r.key.mac(fingerprint))
}

func (r *registry) PairedNodes(ctx context.Context, fabric uint64, fingerprint string) (nodes []uint64, err error) {
	err = r.do(ctx, func(ctx context.Context) error {
		nodes, err = collect(ctx, r.db, func(rows *sql.Rows) (node uint64, err error) { return node, rows.Scan(&node) },
			`SELECT node FROM pairings WHERE fabric = $1 AND mac = $2 ORDER BY node::numeric`, number(fabric), r.key.mac(fingerprint))
		return err
	})
	return nodes, err
}

func (r *registry) ReserveCommission(ctx context.Context, id string, lease time.Duration) error {
	return r.do(ctx, func(ctx context.Context) error {
		err := r.inTx(ctx, func(tx *sql.Tx) error { return reserve(ctx, tx, id, lease) })
		if isCode(err, uniqueViolation) { // commissions_one_open
			return home.ErrCommissionBusy
		}
		return err
	})
}

func reserve(ctx context.Context, tx *sql.Tx, id string, lease time.Duration) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM commissions WHERE status = 'reserved' AND lease_until <= clock_timestamp()`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE commissions SET status = 'failed', message = $1
		WHERE status = 'running' AND lease_until <= clock_timestamp()`, home.CommissionLost); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM commissions WHERE seq <= (
		SELECT seq FROM commissions WHERE status <> 'reserved' ORDER BY seq DESC OFFSET $1 LIMIT 1)`, commissionHistory); err != nil {
		return err
	}
	// 같은 id 는 응답을 받지 못해 다시 부른 것이다.
	res, err := tx.ExecContext(ctx, `INSERT INTO commissions (id, status, lease_until) VALUES ($1, 'reserved', clock_timestamp() + make_interval(secs => $2))
		ON CONFLICT (id) DO UPDATE SET lease_until = excluded.lease_until WHERE commissions.status = 'reserved'`, id, lease.Seconds())
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return home.ErrCommissionBusy
}

func (r *registry) ReleaseCommission(ctx context.Context, id string) error {
	return r.exec(ctx, `DELETE FROM commissions WHERE id = $1 AND status = 'reserved'`, id)
}

func (r *registry) SaveCommission(ctx context.Context, c home.Commission) error {
	devices, err := json.Marshal(c.DeviceIDs)
	if err != nil {
		return err
	}
	return r.exec(ctx, `WITH saved AS (UPDATE commissions SET status = $2, message = $3, device_ids = $4, started_at = $5
		WHERE id = $1 AND status IN ('reserved', 'running') AND lease_until > clock_timestamp() RETURNING 1)
		SELECT pg_notify($6, $7) FROM saved`, c.ID, c.Status, c.Message, string(devices), c.StartedAt, channel, registryChanged)
}

func (r *registry) Commissions(ctx context.Context) (list []home.Commission, err error) {
	err = r.do(ctx, func(ctx context.Context) error {
		list, err = collect(ctx, r.db, scanCommission, `SELECT id, status, message, device_ids, started_at, status = 'running' AND lease_until <= clock_timestamp()
			FROM (SELECT * FROM commissions WHERE status <> 'reserved' ORDER BY seq DESC LIMIT $1) recent ORDER BY seq`, commissionHistory)
		return err
	})
	return list, err
}

func scanCommission(rows *sql.Rows) (c home.Commission, err error) {
	var devices []byte
	var lost bool
	if err := rows.Scan(&c.ID, &c.Status, &c.Message, &devices, &c.StartedAt, &lost); err != nil {
		return c, err
	}
	if lost {
		c.Status, c.Message = home.CommissionFailed, home.CommissionLost
	}
	c.StartedAt = c.StartedAt.UTC()
	return c, json.Unmarshal(devices, &c.DeviceIDs)
}

func collect[T any](ctx context.Context, db *sql.DB, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, rows.Err()
}
