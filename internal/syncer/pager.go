package syncer

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"go.uber.org/zap"
)

const (
	smallestBatch = 10
	pageTimeout   = 40 * time.Second
	cloudTimeout  = 524
)

type pager struct {
	largest int
	patient time.Duration

	size int
}

func (p *pager) limit() int {
	if p.size == 0 {
		return p.largest
	}
	return p.size
}

func (p *pager) patience() time.Duration {
	if p.patient == 0 {
		return pageTimeout
	}
	return p.patient
}

func (p *pager) deliver(ctx context.Context, log *zap.Logger, send func(context.Context) error) (again bool, err error) {
	size := p.limit()
	began := time.Now()
	one, done := context.WithTimeout(ctx, p.patience())
	defer done()
	err = send(one)
	switch {
	case err != nil && ctx.Err() == nil && size > smallestBatch && tooMuch(err, one):
		p.size = max(smallestBatch, size/4)
		log.Info("связь с сервером медленная, страница обмена меньше", zap.Int("rows", p.size), zap.Error(err))
		return true, nil
	case err != nil:
		return false, err
	case time.Since(began) < p.patience()/4:
		p.size = min(p.largest, size*2)
	}
	return false, nil
}

func tooMuch(err error, one context.Context) bool {
	if one.Err() != nil {
		return true
	}
	var answer *answerError
	if errors.As(err, &answer) {
		switch answer.code {
		case http.StatusRequestTimeout, http.StatusRequestEntityTooLarge, http.StatusBadGateway, http.StatusGatewayTimeout, cloudTimeout:
			return true
		}
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var link *net.OpError
	if errors.As(err, &link) {
		return link.Op != "dial"
	}
	var carried *url.Error
	return errors.As(err, &carried)
}
