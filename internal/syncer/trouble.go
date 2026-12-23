package syncer

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
)

const (
	TroubleUnreachable = "unreachable"
	TroubleRejected    = "rejected"
	TroubleServer      = "server"
	TroubleOther       = "other"
)

type answerError struct {
	code int
	body []byte
}

func (e *answerError) Error() string { return fmt.Sprintf("status %d: %.200s", e.code, e.body) }

func troubleOf(err error) string {
	if err == nil {
		return ""
	}
	var answer *answerError
	if errors.As(err, &answer) {
		if answer.code == http.StatusUnauthorized || answer.code == http.StatusForbidden {
			return TroubleRejected
		}
		return TroubleServer
	}
	var link net.Error
	if errors.As(err, &link) || errors.Is(err, io.ErrUnexpectedEOF) {
		return TroubleUnreachable
	}
	return TroubleOther
}
