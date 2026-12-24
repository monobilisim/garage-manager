package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/monobilisim/garage-manager/internal/config"
	"github.com/monobilisim/garage-manager/internal/garage"
	"github.com/monobilisim/garage-manager/internal/service"
)

func TestAuthAndHealth(t *testing.T) {
	svc := &service.Service{C: garage.New("http://127.0.0.1:1", "x"), Cfg: config.Default()}
	h := Handler(svc, "0123456789abcdef0123456789abcdef")
	for path, want := range map[string]int{"/healthz": 200, "/v1/buckets": 401} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("%s: got %d, want %d", path, rec.Code, want)
		}
	}
}

func TestCheck(t *testing.T) {
	tok := "0123456789abcdef0123456789abcdef"
	if err := (Options{Listen: "127.0.0.1:8080", Token: tok}).Check(); err != nil {
		t.Error(err)
	}
	if err := (Options{Listen: "0.0.0.0:8080", Token: tok}).Check(); err == nil {
		t.Error("expected error for remote listen without allowRemote")
	}
	if err := (Options{Listen: "127.0.0.1:8080", Token: "short"}).Check(); err == nil {
		t.Error("expected error for short token")
	}
}
