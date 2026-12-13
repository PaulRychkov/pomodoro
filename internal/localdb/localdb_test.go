package localdb

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

func TestADamagedDatabaseIsSetAsideAndReplaced(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "pomodoro.db")
	db, aside, err := OpenOrReplace(path)
	if err != nil || aside != "" {
		t.Fatalf("fresh database: %q %v", aside, err)
	}
	Close(db)
	if err := os.WriteFile(path, []byte("this is certainly not a database, only a long line of text that replaces the file header"), 0o644); err != nil {
		t.Fatal(err)
	}
	db, aside, err = OpenOrReplace(path)
	if err != nil {
		t.Fatal(err)
	}
	defer Close(db)
	if aside == "" {
		t.Fatal("the damaged file must be kept aside")
	}
	if _, err := os.Stat(aside); err != nil {
		t.Fatalf("the damaged file is lost: %v", err)
	}
	var s models.Settings
	if err := db.First(&s).Error; err != nil {
		t.Fatalf("the new database has no settings: %v", err)
	}
}
