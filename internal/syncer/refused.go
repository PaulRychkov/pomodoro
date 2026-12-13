package syncer

import (
	"errors"
	"strings"

	"github.com/ncruces/go-sqlite3"
)

func refused(err error) bool {
	if errors.Is(err, sqlite3.CONSTRAINT) || errors.Is(err, sqlite3.MISMATCH) {
		return true
	}
	var server interface{ SQLState() string }
	if errors.As(err, &server) {
		state := server.SQLState()
		return strings.HasPrefix(state, "22") || strings.HasPrefix(state, "23")
	}
	return false
}
