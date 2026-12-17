package localdb

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	migrationssqlite "github.com/PaulRychkov/pomodoro/internal/migrate/migrations_sqlite"
	"github.com/PaulRychkov/pomodoro/internal/sqlitemigrate"
	"github.com/PaulRychkov/pomodoro/internal/utcstore"
)

const pragmas = "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate"

func Open(path string) (*gorm.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("directory of the local database: %w", err)
	}
	dialector, sqlDB, err := utcstore.Open("file:" + strings.ReplaceAll(path, "\\", "/") + pragmas)
	if err != nil {
		return nil, err
	}
	db, err := prepare(dialector, sqlDB)
	if err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return db, nil
}

func prepare(dialector gorm.Dialector, sqlDB *sql.DB) (*gorm.DB, error) {
	db, err := gorm.Open(dialector, &gorm.Config{
		Logger:  gormlogger.Default.LogMode(gormlogger.Silent),
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		return nil, fmt.Errorf("open the local database: %w", err)
	}
	if err := sqlitemigrate.Up(sqlDB, migrationssqlite.FS); err != nil {
		return nil, fmt.Errorf("migrate the local database: %w", err)
	}
	if _, err := utcstore.Rewrite(sqlDB); err != nil {
		return nil, err
	}
	return db, nil
}

func OpenOrReplace(path string) (*gorm.DB, string, error) {
	db, err := Open(path)
	if err == nil || !damaged(err) {
		return db, "", err
	}
	aside := path + ".damaged-" + time.Now().Format("20060102-150405")
	if moveErr := os.Rename(path, aside); moveErr != nil {
		return nil, "", fmt.Errorf("%w; set aside: %v", err, moveErr)
	}
	for _, tail := range []string{"-wal", "-shm"} {
		_ = os.Remove(path + tail)
	}
	db, err = Open(path)
	return db, aside, err
}

func Close(db *gorm.DB) {
	if db == nil {
		return
	}
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
}
