package syncer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.uber.org/zap"
)

func TestTheStatusNamesTheTrouble(t *testing.T) {
	answer := func(code int) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	for name, tt := range map[string]struct{ url, want string }{
		"nobody listens":  {"http://127.0.0.1:1", TroubleUnreachable},
		"no such host":    {"http://no-such-host.invalid", TroubleUnreachable},
		"a wrong key":     {answer(http.StatusUnauthorized), TroubleRejected},
		"a broken server": {answer(http.StatusBadGateway), TroubleServer},
	} {
		t.Run(name, func(t *testing.T) {
			client := NewClient(openService(t, "phone.db"), NewHTTPHub(tt.url, ""), time.Minute, zap.NewNop())
			_ = client.Now(context.Background())
			if got := client.Status(context.Background()); got.Trouble != tt.want {
				t.Errorf("trouble %q, want %q (%s)", got.Trouble, tt.want, got.LastError)
			}
		})
	}
	if got := troubleOf(nil); got != "" {
		t.Errorf("trouble %q without an error", got)
	}
}
