// This file manages the MySQL run schema and stores execution snapshots.
package engine

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"

	"mainplatform/module/run/internal/engine/model"
)

//go:embed migrations/001_runs.sql
var createRuns string

const roundColumn = "`round`"

const runColumns = `id, task_id, phase, ` + roundColumn + `, rounds, status,
	error_code, error_message, result, started_at, finished_at`

const saveRun = `INSERT INTO runs (` + runColumns + `)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON DUPLICATE KEY UPDATE task_id = VALUES(task_id), phase = VALUES(phase),
	` + roundColumn + ` = VALUES(` + roundColumn + `), rounds = VALUES(rounds), status = VALUES(status),
	error_code = VALUES(error_code), error_message = VALUES(error_message), result = VALUES(result),
	started_at = VALUES(started_at), finished_at = VALUES(finished_at)`

const getRun = `SELECT ` + runColumns + ` FROM runs WHERE id = ?`

const listRuns = `SELECT ` + runColumns + ` FROM runs WHERE task_id = ? ORDER BY ` + roundColumn + `, started_at, id`

type MySQLRepository struct {
	db *sql.DB
}

func NewMySQLRepository(ctx context.Context, cfg model.MySQLConfig) (*MySQLRepository, error) {
	if cfg.MaxOpenConns < 0 || cfg.MaxIdleConns < 0 || cfg.ConnMaxLifetime < 0 {
		return nil, fmt.Errorf("%w: pool settings must be nonnegative", model.ErrInvalidConfig)
	}
	options, err := mysql.ParseDSN(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("%w: malformed DSN", model.ErrInvalidConfig)
	}
	if options.DBName == "" {
		return nil, fmt.Errorf("%w: DSN must select a database", model.ErrInvalidConfig)
	}
	options.ParseTime = true
	options.Loc = time.UTC
	connector, err := mysql.NewConnector(options)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot configure MySQL connector", model.ErrInvalidConfig)
	}

	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(cfg.MaxOpenConns)
	if cfg.MaxIdleConns > 0 {
		db.SetMaxIdleConns(cfg.MaxIdleConns)
	}
	db.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping MySQL run repository: %w", err)
	}
	if _, err := db.ExecContext(ctx, createRuns); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate MySQL run repository: %w", err)
	}
	return &MySQLRepository{db: db}, nil
}

func (r *MySQLRepository) SaveRun(ctx context.Context, run model.Run) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	result, err := json.Marshal(run.Result)
	if err != nil {
		return fmt.Errorf("encode run result: %w", err)
	}
	startedAt := sql.NullTime{Time: mysqlRunTime(run.StartedAt), Valid: !run.StartedAt.IsZero()}
	var finishedAt *time.Time
	if run.FinishedAt != nil {
		value := mysqlRunTime(*run.FinishedAt)
		finishedAt = &value
	}
	_, err = r.db.ExecContext(ctx, saveRun, []byte(run.ID), []byte(run.TaskID), run.Phase, run.Round, run.Rounds,
		run.Status, run.ErrorCode, run.ErrorMessage, string(result), startedAt, finishedAt)
	if err != nil {
		return fmt.Errorf("save MySQL run: %w", err)
	}
	return nil
}

func (r *MySQLRepository) GetRun(ctx context.Context, runID string) (model.Run, bool, error) {
	run, err := scanRun(r.db.QueryRowContext(ctx, getRun, []byte(runID)))
	if errors.Is(err, sql.ErrNoRows) {
		return model.Run{}, false, nil
	}
	if err != nil {
		return model.Run{}, false, fmt.Errorf("get MySQL run: %w", err)
	}
	return run, true, nil
}

func (r *MySQLRepository) ListRuns(ctx context.Context, taskID string) ([]model.Run, error) {
	rows, err := r.db.QueryContext(ctx, listRuns, []byte(taskID))
	if err != nil {
		return nil, fmt.Errorf("query MySQL runs: %w", err)
	}
	defer rows.Close()

	var runs []model.Run
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, fmt.Errorf("read MySQL run: %w", err)
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read MySQL runs: %w", err)
	}
	return runs, nil
}

func (r *MySQLRepository) Close() error {
	return r.db.Close()
}

type runScanner interface {
	Scan(dest ...any) error
}

func scanRun(row runScanner) (model.Run, error) {
	var run model.Run
	var result []byte
	var startedAt sql.NullTime
	if err := row.Scan(&run.ID, &run.TaskID, &run.Phase, &run.Round, &run.Rounds, &run.Status,
		&run.ErrorCode, &run.ErrorMessage, &result, &startedAt, &run.FinishedAt); err != nil {
		return model.Run{}, err
	}
	if err := json.Unmarshal(result, &run.Result); err != nil {
		return model.Run{}, fmt.Errorf("decode run result: %w", err)
	}
	run.StartedAt = startedAt.Time
	return run, nil
}

func mysqlRunTime(value time.Time) time.Time {
	return value.UTC().Truncate(time.Microsecond)
}
