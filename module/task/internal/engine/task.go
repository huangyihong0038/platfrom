// This file manages the MySQL task schema and persists complete task snapshots.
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

	discussioncontract "mainplatform/module/discussion/contract"
	"mainplatform/module/task/internal/engine/model"
)

//go:embed migrations/001_tasks.sql
var createTasks string

//go:embed migrations/002_task_user.sql
var addTaskUserID string

const taskUserColumnExists = `SELECT EXISTS (
	SELECT 1 FROM information_schema.COLUMNS
	WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'tasks' AND COLUMN_NAME = 'user_id'
)`

const saveTask = `INSERT INTO tasks
	(id, user_id, requirement, ` + "`constraints`" + `, roles, status, questions, answers, error, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON DUPLICATE KEY UPDATE requirement = VALUES(requirement), ` + "`constraints` = VALUES(`constraints`)" + `,
	roles = VALUES(roles), status = VALUES(status), questions = VALUES(questions), answers = VALUES(answers),
	error = VALUES(error), created_at = VALUES(created_at), updated_at = VALUES(updated_at)`

const getTask = `SELECT id, user_id, requirement, ` + "`constraints`" + `, roles, status, questions, answers, error, created_at, updated_at
	FROM tasks WHERE id = ?`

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
		return nil, fmt.Errorf("ping MySQL task repository: %w", err)
	}
	if err := migrateTaskSchema(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate MySQL task repository: %w", err)
	}
	return &MySQLRepository{db: db}, nil
}

func migrateTaskSchema(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, createTasks); err != nil {
		return fmt.Errorf("create tasks table: %w", err)
	}
	var hasUserID bool
	if err := db.QueryRowContext(ctx, taskUserColumnExists).Scan(&hasUserID); err != nil {
		return fmt.Errorf("check tasks.user_id column: %w", err)
	}
	if hasUserID {
		return nil
	}
	_, err := db.ExecContext(ctx, addTaskUserID)
	if duplicate, ok := errors.AsType[*mysql.MySQLError](err); ok && duplicate.Number == 1060 {
		// Another instance may have added the column after the schema check.
		return nil
	}
	if err != nil {
		return fmt.Errorf("add tasks.user_id column: %w", err)
	}
	return nil
}

func (r *MySQLRepository) SaveTask(ctx context.Context, task model.Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Keep an explicitly empty notes list distinguishable from a nil list.
	constraints := struct {
		discussioncontract.TechConstraints
		Notes []string `json:"notes"`
	}{TechConstraints: task.Constraints, Notes: task.Constraints.Notes}
	fields := []struct {
		name  string
		value any
	}{
		{"constraints", constraints},
		{"roles", task.Roles},
		{"questions", task.Questions},
		{"answers", task.Answers},
	}
	var payloads [4]string
	for i, field := range fields {
		data, err := json.Marshal(field.value)
		if err != nil {
			return fmt.Errorf("encode task %s: %w", field.name, err)
		}
		payloads[i] = string(data)
	}
	_, err := r.db.ExecContext(ctx, saveTask, []byte(task.ID), task.UserID, task.Requirement, payloads[0], payloads[1],
		task.Status, payloads[2], payloads[3], task.Error, taskDateTime(task.CreatedAt), taskDateTime(task.UpdatedAt))
	if err != nil {
		return fmt.Errorf("save MySQL task: %w", err)
	}
	return nil
}

func (r *MySQLRepository) GetTask(ctx context.Context, taskID string) (model.Task, bool, error) {
	var task model.Task
	var constraints, roles, questions, answers []byte
	var createdAt, updatedAt sql.NullTime
	err := r.db.QueryRowContext(ctx, getTask, []byte(taskID)).Scan(&task.ID, &task.UserID, &task.Requirement, &constraints,
		&roles, &task.Status, &questions, &answers, &task.Error, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Task{}, false, nil
	}
	if err != nil {
		return model.Task{}, false, fmt.Errorf("get MySQL task: %w", err)
	}
	fields := []struct {
		name   string
		data   []byte
		target any
	}{
		{"constraints", constraints, &task.Constraints},
		{"roles", roles, &task.Roles},
		{"questions", questions, &task.Questions},
		{"answers", answers, &task.Answers},
	}
	for _, field := range fields {
		if err := json.Unmarshal(field.data, field.target); err != nil {
			return model.Task{}, false, fmt.Errorf("decode task %s: %w", field.name, err)
		}
	}
	task.CreatedAt = createdAt.Time
	task.UpdatedAt = updatedAt.Time
	return task, true, nil
}

func (r *MySQLRepository) Close() error {
	return r.db.Close()
}

func taskDateTime(value time.Time) sql.NullTime {
	// MySQL DATETIME is timezone-free and stores up to six fractional digits.
	return sql.NullTime{Time: value.UTC().Truncate(time.Microsecond), Valid: !value.IsZero()}
}
