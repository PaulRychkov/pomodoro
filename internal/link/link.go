package link

import (
	"encoding/json"
	"net/http"
	"path"
	"strings"
)

const (
	Path      = "/api/v1/sync/link"
	localHost = "localhost"
)

func Allowed(requested string) bool {
	clean := path.Clean("/" + requested)
	if requested != clean && requested != clean+"/" {
		return false
	}
	switch {
	case clean == "/healthz" || clean == "/mcp":
		return true
	case clean == "/api/v1/sync" || strings.HasPrefix(clean, "/api/v1/sync/"):
		return false
	}
	return strings.HasPrefix(clean, "/api/v1/")
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func refuse(w http.ResponseWriter, status int, code, message string) {
	reply(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
