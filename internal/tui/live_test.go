package tui

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/monobilisim/garage-manager/internal/config"
	"github.com/monobilisim/garage-manager/internal/service"
)

// TestLiveFlow drives create, quota, website and delete against a local dev Garage.
// Run with GM_LIVE_CONFIG=/path/to/dev-config.yaml; never point it at production.
func TestLiveFlow(t *testing.T) {
	path := os.Getenv("GM_LIVE_CONFIG")
	if path == "" {
		t.Skip("GM_LIVE_CONFIG not set")
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := service.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	driveTimeout = 5 * time.Second
	m := newModel(svc)
	m.Update(tea_size(100))
	drive(t, m, m.Init())
	typ := func(s string) {
		for _, r := range s {
			press(t, m, string(r))
		}
	}
	screen := func(name string) string {
		v := m.View()
		dump(t, "live-"+name, v)
		return ansi.Strip(v)
	}
	const name = "globex-test-tui"
	press(t, m, "n")
	typ(name)
	press(t, m, "tab")
	typ("2GiB")
	press(t, m, "enter")
	if p := screen("created"); !strings.Contains(p, "secret access key") {
		t.Fatalf("expected the secret view:\n%s", p)
	}
	press(t, m, "esc", "/")
	typ(name)
	press(t, m, "enter")
	if p := screen("list"); !strings.Contains(p, "0 B / 2 GiB") {
		t.Fatalf("new bucket row:\n%s", p)
	}
	press(t, m, "e")
	for range 4 {
		press(t, m, "backspace")
	}
	typ("5GiB")
	press(t, m, "enter")
	press(t, m, "w", "y")
	if p := screen("quota"); !strings.Contains(p, "0 B / 5 GiB") || !strings.Contains(p, "web") {
		t.Fatalf("quota/website:\n%s", p)
	}
	press(t, m, "enter")
	screen("detail")
	press(t, m, "esc", "d")
	typ(name)
	press(t, m, "enter")
	if p := screen("deleted"); !strings.Contains(p, "bucket "+name+" deleted") {
		t.Fatalf("delete:\n%s", p)
	}
	press(t, m, "esc", "2", "/")
	typ(name)
	press(t, m, "enter", "d")
	typ(name)
	press(t, m, "enter")
	if p := screen("key-deleted"); !strings.Contains(p, "key "+name+" deleted") {
		t.Fatalf("key delete:\n%s", p)
	}
}
