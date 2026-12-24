package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/monobilisim/garage-manager/internal/config"
	"github.com/monobilisim/garage-manager/internal/garage"
	"github.com/monobilisim/garage-manager/internal/service"
)

var driveTimeout = 300 * time.Millisecond

// drive runs a command and feeds the resulting messages back into the model, like the tea runtime.
func drive(t *testing.T, m *model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(driveTimeout):
		return // ticks (cursor blink) never matter here
	}
	switch msg := msg.(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			drive(t, m, c)
		}
	default:
		if strings.Contains(strings.ToLower(fmt.Sprintf("%T", msg)), "blink") {
			return
		}
		_, next := m.Update(msg)
		drive(t, m, next)
	}
}

func press(t *testing.T, m *model, keys ...string) {
	t.Helper()
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "backspace":
			msg = tea.KeyMsg{Type: tea.KeyBackspace}
		case "space":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		_, cmd := m.Update(msg)
		drive(t, m, cmd)
	}
}

func tea_size(w int) tea.WindowSizeMsg { return tea.WindowSizeMsg{Width: w, Height: 30} }

func i64(n int64) *int64 { return &n }

func fakeGarage(t *testing.T) *httptest.Server {
	buckets := []garage.Bucket{
		{ID: "b1", GlobalAliases: []string{"acme-prod-app"}, Bytes: 90 << 30, Objects: 1200, Quotas: garage.Quotas{MaxSize: i64(100 << 30)},
			Keys: []garage.BucketKey{{AccessKeyID: "GK1", Name: "acme-prod-app", Permissions: garage.Perm{Read: true, Write: true}}}},
		{ID: "b2", GlobalAliases: []string{"acme-stage-web"}, Bytes: 5 << 30, Objects: 10},
		{ID: "b3", GlobalAliases: []string{"globex-prod-site"}, Bytes: 1 << 30, Quotas: garage.Quotas{MaxSize: i64(50 << 30)}, WebsiteAccess: true},
	}
	h := http.NewServeMux()
	reply := func(path string, v any) {
		h.HandleFunc("/v2/"+path, func(w http.ResponseWriter, r *http.Request) { _ = json.NewEncoder(w).Encode(v) })
	}
	var list []garage.BucketListItem
	for _, b := range buckets {
		list = append(list, garage.BucketListItem{ID: b.ID, GlobalAliases: b.GlobalAliases})
	}
	reply("ListBuckets", list)
	reply("ListBucketsInfo", buckets)
	reply("ListKeys", []garage.KeyListItem{{ID: "GK1", Name: "acme-prod-app"}, {ID: "GK2", Name: "legacy"}})
	h.HandleFunc("/v2/GetKeyInfo", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("search")
		k := garage.Key{AccessKeyID: id, Name: id, Permissions: garage.KeyPerm{CreateBucket: id == "GK2"}}
		if id == "GK1" {
			k.Buckets = []garage.KeyBucket{{ID: "b1", GlobalAliases: []string{"acme-prod-app"}, Permissions: garage.Perm{Read: true, Write: true}}}
		}
		_ = json.NewEncoder(w).Encode(k)
	})
	reply("GetClusterHealth", garage.ClusterHealth{Status: "healthy", KnownNodes: 4, ConnectedNodes: 4, StorageNodes: 3, StorageNodesUp: 3, Partitions: 256, PartitionsQuorum: 256, PartitionsAllOk: 256})
	host := "pve91.ank1"
	reply("GetClusterStatus", garage.ClusterStatus{LayoutVersion: 7, Nodes: []garage.Node{
		{ID: "aaaaaaaaaaaaaaaaaaaa", Hostname: &host, IsUp: true, Role: &garage.NodeRole{Zone: "ank1", Capacity: i64(109 << 40)}, DataPartition: &garage.FreeSpace{Available: 60 << 40, Total: 109 << 40}, ResyncQueueLen: i64(0)},
		{ID: "bbbbbbbbbbbbbbbbbbbb", IsUp: true},
	}})
	reply("GetClusterLayout", map[string]any{"version": 7, "stagedRoleChanges": []any{map[string]any{"id": "x"}}})
	reply("GetClusterStatistics", map[string]any{"freeform": ""})
	soon := time.Now().AddDate(0, 0, 3)
	later := time.Now().AddDate(1, 0, 0)
	t1, t2 := "t1", "t2"
	reply("ListAdminTokens", []garage.AdminToken{
		{ID: &t1, Name: "ops-rw", Expiration: &soon, Scope: []string{"ListBuckets", "CreateBucket"}},
		{ID: &t2, Name: "test", Expiration: &later, Scope: []string{"ListBuckets"}},
	})
	reply("GetCurrentAdminTokenInfo", garage.AdminToken{ID: &t2, Name: "test"})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func newTestModel(t *testing.T, endpoint string, width int) *model {
	cfg := config.Default()
	cfg.Endpoint = endpoint
	cfg.Token = "test"
	cfg.Limits.Naming.Customers = []string{"acme", "globex"}
	m := newModel(&service.Service{C: garage.New(endpoint, "test"), Cfg: cfg})
	m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
	drive(t, m, m.Init())
	return m
}

func checkWidth(t *testing.T, view string, width int) {
	t.Helper()
	for _, l := range strings.Split(view, "\n") {
		if w := ansi.StringWidth(l); w > width {
			t.Errorf("line wider than %d (%d): %q", width, w, ansi.Strip(l))
		}
	}
}

func dump(t *testing.T, name, view string) {
	if dir := os.Getenv("GM_DUMP"); dir != "" {
		_ = os.WriteFile(dir+"/"+name+".txt", []byte(view), 0o644)
	}
}

func TestBucketsScreen(t *testing.T) {
	srv := fakeGarage(t)
	for _, width := range []int{80, 120} {
		m := newTestModel(t, srv.URL, width)
		v := m.View()
		dump(t, fmt.Sprintf("buckets-%d", width), v)
		checkWidth(t, v, width)
		plain := ansi.Strip(v)
		for _, want := range []string{"healthy", "1 staged change", "no quota", "90%", "1 without quota"} {
			if !strings.Contains(plain, want) {
				t.Errorf("width %d: missing %q in\n%s", width, want, plain)
			}
		}
		if strings.Index(plain, "acme-stage-web") > strings.Index(plain, "globex-prod-site") {
			t.Errorf("bucket without quota must sort first:\n%s", plain)
		}
	}
}

func TestTabs(t *testing.T) {
	srv := fakeGarage(t)
	m := newTestModel(t, srv.URL, 80)
	for _, tab := range []string{"2", "3", "4", "5", "6"} {
		press(t, m, tab)
		v := m.View()
		dump(t, "tab"+tab, v)
		checkWidth(t, v, 80)
	}
	press(t, m, "2")
	if p := ansi.Strip(m.View()); !strings.Contains(p, "yes") || !strings.Contains(p, "never") {
		t.Errorf("keys tab should flag create-bucket keys:\n%s", p)
	}
	press(t, m, "3")
	if p := ansi.Strip(m.View()); !strings.Contains(p, "ops-rw") || !strings.Contains(p, "(this)") {
		t.Errorf("tokens tab should list admin tokens:\n%s", p)
	}
	press(t, m, "5")
	if p := ansi.Strip(m.View()); !strings.Contains(p, "no size quota") || !strings.Contains(p, "expires") {
		t.Errorf("audit should list the unlimited bucket:\n%s", p)
	}
	press(t, m, "1", "enter")
	v := m.View()
	dump(t, "bucket-detail", v)
	if p := ansi.Strip(v); !strings.Contains(p, "no quota") || !strings.Contains(p, "KEYS") {
		t.Errorf("detail pane:\n%s", p)
	}
}

func TestNewBucketFormValidates(t *testing.T) {
	srv := fakeGarage(t)
	m := newTestModel(t, srv.URL, 80)
	press(t, m, "n", "x", "y", "z", "-", "a")
	p := ansi.Strip(m.View())
	dump(t, "form-bad", m.View())
	if !strings.Contains(p, "customer identifier") {
		t.Errorf("expected naming error:\n%s", p)
	}
	press(t, m, "esc", "n")
	for _, r := range "globex-prod-new" {
		press(t, m, string(r))
	}
	press(t, m, "tab")
	for _, r := range "20GiB" {
		press(t, m, string(r))
	}
	p = ansi.Strip(m.View())
	dump(t, "form-ok", m.View())
	if strings.Contains(p, "error") || !strings.Contains(p, "quota 20 GiB") {
		t.Errorf("expected a valid form:\n%s", p)
	}
	press(t, m, "esc", "/")
	for _, r := range "globex" {
		press(t, m, string(r))
	}
	if p := ansi.Strip(m.View()); strings.Contains(p, "acme-stage") || !strings.Contains(p, "globex-prod-site") {
		t.Errorf("filter:\n%s", p)
	}
}

func TestUnreachable(t *testing.T) {
	m := newTestModel(t, "http://127.0.0.1:1", 80)
	p := ansi.Strip(m.View())
	dump(t, "unreachable", m.View())
	if !strings.Contains(p, "cannot reach http://127.0.0.1:1") || !strings.Contains(p, "unreachable") {
		t.Errorf("unreachable state:\n%s", p)
	}
}
