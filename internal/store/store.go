package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

type ActionRun struct {
	ID          int64     `json:"id"`
	Host        string    `json:"host"`
	Service     string    `json:"service"`
	Action      string    `json:"action"`
	Revision    string    `json:"revision"`
	StartedAt   time.Time `json:"startedAt"`
	CompletedAt time.Time `json:"completedAt"`
	ExitCode    int       `json:"exitCode"`
	Output      string    `json:"output"`
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;
		CREATE TABLE IF NOT EXISTS action_runs (
			id INTEGER PRIMARY KEY,
			host TEXT NOT NULL,
			service TEXT NOT NULL,
			action TEXT NOT NULL,
			revision TEXT NOT NULL,
			started_at TEXT NOT NULL,
			completed_at TEXT NOT NULL,
			exit_code INTEGER NOT NULL,
			output TEXT NOT NULL
		);`); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (store *Store) Close() error { return store.db.Close() }

func (store *Store) Record(ctx context.Context, run ActionRun) error {
	_, err := store.db.ExecContext(ctx, `INSERT INTO action_runs
		(host, service, action, revision, started_at, completed_at, exit_code, output)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, run.Host, run.Service, run.Action, run.Revision,
		run.StartedAt.Format(time.RFC3339Nano), run.CompletedAt.Format(time.RFC3339Nano), run.ExitCode, run.Output)
	return err
}

func (store *Store) Recent(ctx context.Context, limit int) ([]ActionRun, error) {
	if limit < 1 || limit > 100 {
		limit = 20
	}
	rows, err := store.db.QueryContext(ctx, `SELECT id, host, service, action, revision,
		started_at, completed_at, exit_code, output FROM action_runs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := make([]ActionRun, 0, limit)
	for rows.Next() {
		var run ActionRun
		var started, completed string
		if err := rows.Scan(&run.ID, &run.Host, &run.Service, &run.Action, &run.Revision, &started, &completed, &run.ExitCode, &run.Output); err != nil {
			return nil, err
		}
		var parseErr error
		if run.StartedAt, parseErr = time.Parse(time.RFC3339Nano, started); parseErr != nil {
			return nil, fmt.Errorf("parse action start: %w", parseErr)
		}
		if run.CompletedAt, parseErr = time.Parse(time.RFC3339Nano, completed); parseErr != nil {
			return nil, fmt.Errorf("parse action completion: %w", parseErr)
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}
