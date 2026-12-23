package pgtest

import (
	"fmt"
	"net/url"
	"os"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/PaulRychkov/pomodoro/internal/migrate"
)

const Env = "POMO_TEST_PG_DSN"

func Database(t testing.TB) string {
	t.Helper()
	dsn := os.Getenv(Env)
	if dsn == "" {
		t.Skipf("%s is not set", Env)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	name := "pomo_test_" + uuid.NewString()[:8]
	if err := admin.Exec(fmt.Sprintf(`CREATE DATABASE %q`, name)).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = admin.Exec(fmt.Sprintf(`DROP DATABASE IF EXISTS %q WITH (FORCE)`, name)).Error
		if raw, err := admin.DB(); err == nil {
			_ = raw.Close()
		}
	})
	u.Path = "/" + name
	if err := migrate.Up(u.String()); err != nil {
		t.Fatal(err)
	}
	return u.String()
}
