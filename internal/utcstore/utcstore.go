package utcstore

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
	"github.com/ncruces/go-sqlite3/gormlite"
	"gorm.io/gorm"
)

const layout = "2006-01-02T15:04:05.000000000Z"

func Open(dsn string) (gorm.Dialector, *sql.DB, error) {
	db, err := driver.Open(dsn)
	if err != nil {
		return nil, nil, fmt.Errorf("open sqlite: %w", err)
	}
	return gormlite.OpenDB(pool{db: db}), db, nil
}

func text(t time.Time) string { return t.UTC().Format(layout) }

func inUTC(args []any) []any {
	var out []any
	for i, arg := range args {
		converted, ok := utcArg(arg)
		if !ok {
			continue
		}
		if out == nil {
			out = append([]any{}, args...)
		}
		out[i] = converted
	}
	if out == nil {
		return args
	}
	return out
}

func utcArg(arg any) (any, bool) {
	switch v := arg.(type) {
	case time.Time:
		return text(v), true
	case *time.Time:
		if v == nil {
			return nil, true
		}
		return text(*v), true
	case sql.NullTime:
		if !v.Valid {
			return nil, true
		}
		return text(v.Time), true
	case gorm.DeletedAt:
		if !v.Valid {
			return nil, true
		}
		return text(v.Time), true
	}
	return nil, false
}

type pool struct {
	db *sql.DB
}

func (p pool) GetDBConn() (*sql.DB, error) { return p.db, nil }

func (p pool) Ping() error { return p.db.Ping() }

func (p pool) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return p.db.PrepareContext(ctx, query)
}

func (p pool) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return p.db.ExecContext(ctx, query, inUTC(args)...)
}

func (p pool) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return p.db.QueryContext(ctx, query, inUTC(args)...)
}

func (p pool) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return p.db.QueryRowContext(ctx, query, inUTC(args)...)
}

func (p pool) BeginTx(ctx context.Context, opts *sql.TxOptions) (gorm.ConnPool, error) {
	t, err := p.db.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &tx{tx: t, db: p.db}, nil
}

type tx struct {
	tx *sql.Tx
	db *sql.DB
}

func (t *tx) GetDBConn() (*sql.DB, error) { return t.db, nil }

func (t *tx) Commit() error { return t.tx.Commit() }

func (t *tx) Rollback() error { return t.tx.Rollback() }

func (t *tx) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return t.tx.PrepareContext(ctx, query)
}

func (t *tx) StmtContext(ctx context.Context, stmt *sql.Stmt) *sql.Stmt {
	return t.tx.StmtContext(ctx, stmt)
}

func (t *tx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return t.tx.ExecContext(ctx, query, inUTC(args)...)
}

func (t *tx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return t.tx.QueryContext(ctx, query, inUTC(args)...)
}

func (t *tx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return t.tx.QueryRowContext(ctx, query, inUTC(args)...)
}

type column struct {
	table string
	name  string
}

func Rewrite(db *sql.DB) (int64, error) {
	columns, err := timeColumns(db)
	if err != nil {
		return 0, err
	}
	var changed int64
	for _, c := range columns {
		res, err := db.Exec(rewriteSQL(c))
		if err != nil {
			return changed, fmt.Errorf("times of %s.%s in UTC: %w", c.table, c.name, err)
		}
		n, _ := res.RowsAffected()
		changed += n
	}
	return changed, nil
}

func timeColumns(db *sql.DB) ([]column, error) {
	rows, err := db.Query(`SELECT m.name, c.name FROM sqlite_master m JOIN pragma_table_info(m.name) c
WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' AND lower(c.type) IN ('datetime', 'timestamp')
ORDER BY m.name, c.cid`)
	if err != nil {
		return nil, fmt.Errorf("list time columns: %w", err)
	}
	defer rows.Close()
	var out []column
	for rows.Next() {
		var c column
		if err := rows.Scan(&c.table, &c.name); err != nil {
			return nil, fmt.Errorf("read time columns: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const rewrite = `UPDATE "{t}" SET "{c}" =
strftime('%Y-%m-%dT%H:%M:%S', substr("{c}", 1, 19) ||
  CASE WHEN substr("{c}", -6, 1) IN ('+', '-') THEN substr("{c}", -6) ELSE '' END)
|| '.' || substr(
  CASE WHEN substr("{c}", 20, 1) = '.'
    THEN replace(CASE WHEN substr("{c}", -6, 1) IN ('+', '-') THEN substr("{c}", 21, length("{c}") - 26) ELSE substr("{c}", 21) END, 'Z', '')
    ELSE '' END || '000000000', 1, 9) || 'Z'
WHERE typeof("{c}") = 'text' AND length("{c}") >= 19 AND NOT (length("{c}") = 30 AND substr("{c}", 11, 1) = 'T' AND substr("{c}", -1) = 'Z')
AND strftime('%s', substr("{c}", 1, 19)) IS NOT NULL`

func rewriteSQL(c column) string {
	return strings.NewReplacer("{t}", c.table, "{c}", c.name).Replace(rewrite)
}
