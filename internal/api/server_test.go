package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/monobilisim/garage-manager/internal/config"
	"github.com/monobilisim/garage-manager/internal/garage"
	"github.com/monobilisim/garage-manager/internal/service"
)

const tok = "0123456789abcdef0123456789abcdef"

func get(h http.Handler, path, remote, auth string) int {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr = remote
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestAccess(t *testing.T) {
	svc := &service.Service{C: garage.New("http://127.0.0.1:1", "x"), Cfg: config.Default()}

	h := Handler(svc, Options{Token: tok})
	if c := get(h, "/healthz", "1.2.3.4:1", ""); c != 200 {
		t.Errorf("healthz: %d", c)
	}
	if c := get(h, "/v1/buckets", "1.2.3.4:1", ""); c != 401 {
		t.Errorf("no token: %d", c)
	}

	h = Handler(svc, Options{AllowedNetworks: []string{"100.64.0.0/10"}})
	if c := get(h, "/healthz", "8.8.8.8:1", ""); c != 403 {
		t.Errorf("outside network: %d", c)
	}
	if c := get(h, "/healthz", "100.88.0.5:1", ""); c != 200 {
		t.Errorf("inside network: %d", c)
	}
}

func TestCheck(t *testing.T) {
	ok := []Options{
		{Listen: "127.0.0.1:8080", Token: tok},
		{Listen: "10.0.0.1:8080", AllowedNetworks: []string{"10.0.0.0/8"}},
	}
	bad := []Options{
		{Listen: "127.0.0.1:8080"},
		{Listen: "0.0.0.0:8080", Token: tok},
		{Listen: "127.0.0.1:8080", Token: "short"},
		{Listen: "10.0.0.1:8080", AllowedNetworks: []string{"nope"}},
	}
	for _, o := range ok {
		if err := o.Check(); err != nil {
			t.Errorf("%+v: %v", o, err)
		}
	}
	for _, o := range bad {
		if err := o.Check(); err == nil {
			t.Errorf("%+v: expected error", o)
		}
	}
}
