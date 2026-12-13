package localdb

import (
	"errors"

	"github.com/ncruces/go-sqlite3"
)

func damaged(err error) bool {
	return errors.Is(err, sqlite3.CORRUPT) || errors.Is(err, sqlite3.NOTADB)
}
