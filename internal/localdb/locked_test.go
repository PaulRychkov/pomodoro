package localdb

import (
	"path/filepath"
	"sync"
	"testing"

	"gorm.io/gorm"
)

func TestTwoWritersWaitForEachOther(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pomodoro.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer Close(first)
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer Close(second)
	if err := first.Exec("CREATE TABLE counters (id integer PRIMARY KEY, n integer NOT NULL)").Error; err != nil {
		t.Fatal(err)
	}
	if err := first.Exec("INSERT INTO counters VALUES (1, 0)").Error; err != nil {
		t.Fatal(err)
	}
	const rounds = 50
	var wg sync.WaitGroup
	failures := make(chan error, 2*rounds)
	for _, db := range []*gorm.DB{first, second} {
		wg.Go(func() {
			for range rounds {
				failures <- db.Transaction(func(tx *gorm.DB) error {
					var n int
					if err := tx.Raw("SELECT n FROM counters WHERE id = 1").Scan(&n).Error; err != nil {
						return err
					}
					return tx.Exec("UPDATE counters SET n = ? WHERE id = 1", n+1).Error
				})
			}
		})
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := first.Raw("SELECT n FROM counters WHERE id = 1").Scan(&n).Error; err != nil || n != 2*rounds {
		t.Errorf("counter %d, %v", n, err)
	}
}
