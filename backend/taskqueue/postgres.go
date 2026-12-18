package taskqueue

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Postgres struct {
	pool     *pgxpool.Pool
	capacity int
}

func NewPostgres(pool *pgxpool.Pool) *Postgres      { return &Postgres{pool: pool, capacity: 100000} }
func (*Postgres) Close()                            {}
func (q *Postgres) Healthy(c context.Context) error { return q.pool.Ping(c) }
func (q *Postgres) Publish(c context.Context, t Task) error {
	if !t.valid() {
		return errors.New("invalid task reference")
	}
	var exists bool
	if err := q.pool.QueryRow(c, `SELECT EXISTS(SELECT 1 FROM task_queue WHERE kind=$1 AND task_id=$2)`, t.Kind, t.ID).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	tx, err := q.pool.Begin(c)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(c)) }()
	// Serialize only new publications. Duplicate reconciliation reads stay cheap.
	if _, err = tx.Exec(c, `SELECT pg_advisory_xact_lock(hashtext(current_schema()),194728)`); err != nil {
		return err
	}
	tag, err := tx.Exec(c, `INSERT INTO task_queue(kind,task_id) SELECT $1,$2 WHERE
  (SELECT count(*) FROM (SELECT 1 FROM task_queue LIMIT $3) pending)<$3
  ON CONFLICT(kind,task_id) DO NOTHING`, t.Kind, t.ID, q.capacity)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		if err = tx.QueryRow(c, `SELECT EXISTS(SELECT 1 FROM task_queue WHERE kind=$1 AND task_id=$2)`, t.Kind, t.ID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrFull
		}
	}
	return tx.Commit(c)
}
func (q *Postgres) Receive(c context.Context, kinds []string) (*Delivery, error) {
	token := rand.Text()
	var t Task
	err := q.pool.QueryRow(c, `WITH next AS (
 SELECT kind,task_id FROM task_queue WHERE kind=ANY($1) AND available_at<=clock_timestamp()
 ORDER BY available_at,kind,task_id FOR UPDATE SKIP LOCKED LIMIT 1
 ) UPDATE task_queue q SET token=$2,available_at=clock_timestamp()+$3*interval '1 second'
 FROM next WHERE q.kind=next.kind AND q.task_id=next.task_id RETURNING q.kind,q.task_id`, kinds, token, Lease.Seconds()).Scan(&t.Kind, &t.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	update := func(c context.Context, action string) error {
		sql := `UPDATE task_queue SET available_at=clock_timestamp()+$4*interval '1 second' WHERE kind=$1 AND task_id=$2 AND token=$3 AND available_at>clock_timestamp()`
		delay := Lease
		if action == "retry" {
			delay = 2 * time.Second
			sql = `UPDATE task_queue SET token='',available_at=clock_timestamp()+$4*interval '1 second' WHERE kind=$1 AND task_id=$2 AND token=$3 AND available_at>clock_timestamp()`
		}
		args := []any{t.Kind, t.ID, token, delay.Seconds()}
		if action == "ack" {
			sql = `DELETE FROM task_queue WHERE kind=$1 AND task_id=$2 AND token=$3 AND available_at>clock_timestamp()`
			args = args[:3]
		}
		tag, err := q.pool.Exec(c, sql, args...)
		if err == nil && tag.RowsAffected() != 1 {
			return ErrLeaseLost
		}
		return err
	}
	return &Delivery{Task: t, Ack: func(c context.Context) error { return update(c, "ack") }, Retry: func(c context.Context) error { return update(c, "retry") }, Renew: func(c context.Context) error { return update(c, "renew") }}, nil
}
