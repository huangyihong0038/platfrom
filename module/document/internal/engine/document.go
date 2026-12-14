// This file applies the schema and implements transactional MySQL document storage.
package engine

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"

	"mainplatform/module/document/internal/engine/model"
)

//go:embed migrations/001_documents.sql
var createDocuments string

//go:embed migrations/002_document_tasks.sql
var createDocumentTasks string

const lockDocumentTask = `INSERT INTO document_tasks (task_id) VALUES (?)
	ON DUPLICATE KEY UPDATE task_id = task_id`

const selectVersion = `SELECT id, status, created_at FROM documents WHERE task_id = ? AND version = ?`
const selectDocumentID = `SELECT 1 FROM documents WHERE id = ?`
const selectFinalVersion = `SELECT version FROM documents WHERE task_id = ? AND status = 'final'`
const retireFinal = `UPDATE documents SET status = 'superseded', updated_at = ?
	WHERE task_id = ? AND status = 'final' AND version < ?`

const insertDocument = `INSERT INTO documents
	(id, task_id, title, content, format, version, status, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`

const updateDocument = `UPDATE documents SET title = ?, content = ?, format = ?, status = ?, updated_at = ?
	WHERE id = ?`

const selectDocuments = `SELECT id, task_id, title, content, format, version, status, created_at, updated_at
	FROM documents WHERE task_id = ?`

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
	if options.Params == nil {
		options.Params = make(map[string]string)
	}
	options.Params["transaction_isolation"] = "'READ-COMMITTED'"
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
		return nil, fmt.Errorf("ping MySQL document repository: %w", err)
	}
	for _, migration := range []string{createDocuments, createDocumentTasks} {
		if _, err := db.ExecContext(ctx, migration); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("migrate MySQL document repository: %w", err)
		}
	}
	return &MySQLRepository{db: db}, nil
}

func (r *MySQLRepository) SaveDocument(ctx context.Context, doc model.Document) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateDocument(&doc); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin MySQL document write: %w", err)
	}
	defer tx.Rollback()

	// Serialize writes for the task across all repository instances, including its first write.
	taskKey := []byte(doc.TaskID)
	if _, err := tx.ExecContext(ctx, lockDocumentTask, taskKey); err != nil {
		return fmt.Errorf("lock MySQL document task: %w", err)
	}
	previous, exists, err := r.loadVersion(ctx, tx, doc)
	if err != nil {
		return err
	}
	if exists {
		if err := updateVersion(&doc, previous); err != nil {
			return err
		}
	}
	if doc.Status == model.DocFinal {
		if err := r.retirePreviousFinal(ctx, tx, doc); err != nil {
			return err
		}
	}

	if exists {
		_, err = tx.ExecContext(ctx, updateDocument, doc.Title, doc.Markdown, doc.Format,
			doc.Status, documentDateTime(doc.UpdatedAt), []byte(doc.ID))
	} else {
		_, err = tx.ExecContext(ctx, insertDocument, []byte(doc.ID), taskKey, doc.Title, doc.Markdown,
			doc.Format, doc.Version, doc.Status, documentDateTime(doc.CreatedAt), documentDateTime(doc.UpdatedAt))
		var duplicate *mysql.MySQLError
		if errors.As(err, &duplicate) && duplicate.Number == 1062 {
			return model.ErrDocumentConflict
		}
	}
	if err != nil {
		return fmt.Errorf("save MySQL document: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit MySQL document: %w", err)
	}
	return nil
}

func (r *MySQLRepository) loadVersion(ctx context.Context, tx *sql.Tx, doc model.Document) (model.Document, bool, error) {
	var previous model.Document
	var createdAt sql.NullTime
	err := tx.QueryRowContext(ctx, selectVersion, []byte(doc.TaskID), doc.Version).
		Scan(&previous.ID, &previous.Status, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Document{}, false, nil
	}
	if err != nil {
		return model.Document{}, false, fmt.Errorf("load MySQL document version: %w", err)
	}
	if previous.ID != doc.ID {
		var used int
		err := tx.QueryRowContext(ctx, selectDocumentID, []byte(doc.ID)).Scan(&used)
		switch {
		case err == nil:
			return model.Document{}, false, model.ErrDocumentConflict
		case !errors.Is(err, sql.ErrNoRows):
			return model.Document{}, false, fmt.Errorf("check MySQL document ID: %w", err)
		}
	}
	previous.CreatedAt = createdAt.Time
	return previous, true, nil
}

func (r *MySQLRepository) retirePreviousFinal(ctx context.Context, tx *sql.Tx, doc model.Document) error {
	var version int
	taskKey := []byte(doc.TaskID)
	err := tx.QueryRowContext(ctx, selectFinalVersion, taskKey).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load previous final MySQL document: %w", err)
	}
	if version == doc.Version {
		return nil
	}
	if err := checkPublication(doc.Version, version); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, retireFinal, documentDateTime(doc.UpdatedAt), taskKey, doc.Version); err != nil {
		return fmt.Errorf("supersede previous final MySQL document: %w", err)
	}
	return nil
}

func (r *MySQLRepository) LatestDocument(ctx context.Context, taskID string) (model.Document, bool, error) {
	row := r.db.QueryRowContext(ctx, selectDocuments+" ORDER BY version DESC LIMIT 1", []byte(taskID))
	doc, err := scanDocument(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Document{}, false, nil
	}
	if err != nil {
		return model.Document{}, false, fmt.Errorf("load latest MySQL document: %w", err)
	}
	return doc, true, nil
}

func (r *MySQLRepository) ListDocuments(ctx context.Context, taskID string) ([]model.Document, error) {
	rows, err := r.db.QueryContext(ctx, selectDocuments+" ORDER BY version", []byte(taskID))
	if err != nil {
		return nil, fmt.Errorf("query MySQL documents: %w", err)
	}
	defer rows.Close()
	var docs []model.Document
	for rows.Next() {
		doc, err := scanDocument(rows)
		if err != nil {
			return nil, fmt.Errorf("scan MySQL document: %w", err)
		}
		docs = append(docs, doc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read MySQL documents: %w", err)
	}
	return docs, nil
}

func (r *MySQLRepository) Close() error {
	return r.db.Close()
}

func scanDocument(row interface{ Scan(...any) error }) (model.Document, error) {
	var doc model.Document
	var createdAt, updatedAt sql.NullTime
	if err := row.Scan(&doc.ID, &doc.TaskID, &doc.Title, &doc.Markdown, &doc.Format, &doc.Version,
		&doc.Status, &createdAt, &updatedAt); err != nil {
		return model.Document{}, err
	}
	doc.CreatedAt = createdAt.Time
	doc.UpdatedAt = updatedAt.Time
	return doc, nil
}

func documentDateTime(value time.Time) sql.NullTime {
	return sql.NullTime{Time: value.UTC().Truncate(time.Microsecond), Valid: !value.IsZero()}
}
