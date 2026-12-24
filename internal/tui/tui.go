// Package tui is the terminal interface of garage-manager.
package tui

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/monobilisim/garage-manager/internal/garage"
	"github.com/monobilisim/garage-manager/internal/service"
)

// Run starts the TUI and blocks until the user quits.
func Run(svc *service.Service) error {
	_, err := tea.NewProgram(newModel(svc), tea.WithAltScreen()).Run()
	return err
}

const (
	tabBuckets = iota
	tabKeys
	tabTokens
	tabCluster
	tabAudit
	tabSettings
)

var tabNames = []string{"Buckets", "Keys", "Tokens", "Cluster", "Audit", "Settings"}

type model struct {
	svc           *service.Service
	width, height int
	tab           int

	filter    textinput.Model
	filtering bool
	overlay   overlay
	status    string
	statusErr bool

	buckets bucketsTab
	keys    keysTab
	tokens  tokensTab
	cluster clusterTab
	audit   auditTab
	setting settingsTab
}

func newModel(svc *service.Service) *model {
	f := textinput.New()
	f.Prompt = "/"
	f.Placeholder = "filter"
	m := &model{svc: svc, filter: f, width: 80, height: 24}
	m.setting.init(svc.Cfg)
	return m
}

func (m *model) Init() tea.Cmd {
	m.buckets.loading, m.keys.loading, m.tokens.loading, m.cluster.loading = true, true, true, true
	return tea.Batch(m.loadBuckets(), m.loadKeys(), m.loadTokens(), m.loadCluster())
}

// opError names the Admin API call that failed, so missing scopes are clear.
type opError struct {
	op  string
	err error
}

func (e opError) Error() string { return e.op + ": " + e.err.Error() }
func (e opError) Unwrap() error { return e.err }

func wrap(op string, err error) error {
	if err == nil {
		return nil
	}
	return opError{op, err}
}

// describe turns a load error into one line that names the problem and the way out.
func (m *model) describe(err error) string {
	var api *garage.APIError
	var oe opError
	op := "request"
	if errors.As(err, &oe) {
		op = oe.op
	}
	var ue *url.Error
	var ne net.Error
	switch {
	case errors.As(err, &api) && (api.Status == 401 || api.Status == 403):
		if oe.op == "" {
			op = api.Op
		}
		return fmt.Sprintf("the admin token may not call %s (HTTP %d). Add it to the token scope. %s", op, api.Status, api.Message)
	case errors.As(err, &ue):
		return fmt.Sprintf("cannot reach %s: %v. Press r to retry.", m.svc.Cfg.Endpoint, ue.Err)
	case errors.As(err, &ne):
		return fmt.Sprintf("cannot reach %s: %v. Press r to retry.", m.svc.Cfg.Endpoint, ne)
	}
	return err.Error()
}

func ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 60*time.Second)
}

// actionMsg ends a change made from a form or confirm dialog.
type actionMsg struct {
	status string
	err    error
	reload []int
	// show, when set, replaces the closed overlay (e.g. a new key's secret).
	show overlay
}

func (m *model) flash(s string, isErr bool) {
	m.status, m.statusErr = s, isErr
}

func (m *model) reload(tab int) tea.Cmd {
	switch tab {
	case tabBuckets:
		m.buckets.loading = true
		return m.loadBuckets()
	case tabKeys:
		m.keys.loading = true
		return m.loadKeys()
	case tabTokens:
		m.tokens.loading = true
		return m.loadTokens()
	case tabCluster:
		m.cluster.loading = true
		return m.loadCluster()
	case tabAudit:
		m.audit.loading = true
		return m.runAudit()
	}
	return nil
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case bucketListMsg, bucketInfoMsg:
		return m, m.buckets.handle(m, msg)
	case keyListMsg, keyInfoMsg:
		return m, m.keys.handle(m, msg)
	case tokensMsg:
		m.tokens.handle(msg)
		return m, nil
	case clusterMsg:
		m.cluster.handle(msg)
		return m, nil
	case auditMsg:
		m.audit.handle(msg)
		return m, nil
	case actionMsg:
		var cmds []tea.Cmd
		if msg.err != nil {
			text := m.describe(msg.err)
			switch o := m.overlay.(type) {
			case *form:
				o.pending = false
				o.errs = append(o.errs, text)
			case *typeConfirm:
				o.pending = false
				m.overlay = nil
				m.flash(text, true)
			case *yesNo:
				m.overlay = nil
				m.flash(text, true)
			default:
				m.flash(text, true)
			}
		} else {
			m.overlay = msg.show
			m.flash(msg.status, false)
		}
		for _, t := range msg.reload {
			cmds = append(cmds, m.reload(t))
		}
		return m, tea.Batch(cmds...)
	case tea.KeyMsg:
		return m, m.key(msg)
	}
	if m.filtering {
		var cmd tea.Cmd
		m.filter, cmd = m.filter.Update(msg)
		return m, cmd
	}
	if f, ok := m.overlay.(*form); ok {
		// cursor blink for the focused text field
		if f.focus >= 0 && f.fields[f.focus].kind == fText {
			var cmd tea.Cmd
			f.fields[f.focus].input, cmd = f.fields[f.focus].input.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m *model) key(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	if k == "ctrl+c" {
		return tea.Quit
	}
	if m.overlay != nil {
		closed, cmd := m.overlay.update(m, msg)
		if closed {
			m.overlay = nil
		}
		return cmd
	}
	if m.filtering {
		switch k {
		case "esc":
			m.filtering = false
			m.filter.SetValue("")
			m.filter.Blur()
		case "enter":
			m.filtering = false
			m.filter.Blur()
		default:
			var cmd tea.Cmd
			m.filter, cmd = m.filter.Update(msg)
			m.resetCursor()
			return cmd
		}
		return nil
	}
	if m.tab == tabSettings && m.setting.editing {
		return m.setting.key(m, msg)
	}
	m.status = ""
	switch k {
	case "q":
		return tea.Quit
	case "1", "2", "3", "4", "5", "6":
		return m.switchTab(int(k[0] - '1'))
	case "tab":
		return m.switchTab((m.tab + 1) % len(tabNames))
	case "shift+tab":
		return m.switchTab((m.tab + len(tabNames) - 1) % len(tabNames))
	case "/":
		m.filtering = true
		m.filter.Focus()
		return textinput.Blink
	case "esc":
		inDetail := m.tab == tabBuckets && m.buckets.detail || m.tab == tabKeys && m.keys.detail
		if m.filter.Value() != "" && !inDetail {
			m.filter.SetValue("")
			m.resetCursor()
			return nil
		}
	case "r":
		cmds := []tea.Cmd{m.reload(m.tab)}
		if m.tab != tabCluster {
			cmds = append(cmds, m.loadCluster()) // keeps the header current
		}
		return tea.Batch(cmds...)
	case "?":
		m.overlay = &textView{title: "Keys", body: helpText}
		return nil
	}
	switch m.tab {
	case tabBuckets:
		return m.buckets.key(m, msg)
	case tabKeys:
		return m.keys.key(m, msg)
	case tabTokens:
		return m.tokens.key(m, msg)
	case tabCluster:
		return m.cluster.key(m, msg)
	case tabAudit:
		return m.audit.key(m, msg)
	case tabSettings:
		return m.setting.key(m, msg)
	}
	return nil
}

func (m *model) switchTab(t int) tea.Cmd {
	if t == m.tab {
		return nil
	}
	m.tab = t
	m.filter.SetValue("")
	if t == tabAudit && m.audit.findings == nil && !m.audit.loading && m.audit.err == nil {
		return m.reload(tabAudit)
	}
	return nil
}

func (m *model) resetCursor() {
	m.buckets.list = list{}
	m.keys.list = list{}
	m.tokens.list = list{}
	m.cluster.list = list{}
	m.audit.list = list{}
}

func (m *model) matches(s ...string) bool {
	f := strings.ToLower(m.filter.Value())
	if f == "" {
		return true
	}
	for _, x := range s {
		if strings.Contains(strings.ToLower(x), f) {
			return true
		}
	}
	return false
}

func (m *model) View() string {
	w := m.width
	header := m.headerView()
	tabs := m.tabsView()
	footer := m.footerView()
	bodyH := max(3, m.height-lipgloss.Height(header)-lipgloss.Height(tabs)-lipgloss.Height(footer)-1)

	var body string
	if m.overlay != nil {
		body = m.overlay.view(w)
	} else {
		switch m.tab {
		case tabBuckets:
			body = m.buckets.view(m, w, bodyH)
		case tabKeys:
			body = m.keys.view(m, w, bodyH)
		case tabTokens:
			body = m.tokens.view(m, w, bodyH)
		case tabCluster:
			body = m.cluster.view(m, w, bodyH)
		case tabAudit:
			body = m.audit.view(m, w, bodyH)
		case tabSettings:
			body = m.setting.view(m, w, bodyH)
		}
	}
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	if len(lines) > bodyH {
		lines = lines[:bodyH]
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, w, "…")
	}
	for len(lines) < bodyH {
		lines = append(lines, "")
	}
	return header + "\n" + tabs + "\n\n" + strings.Join(lines, "\n") + "\n" + footer
}

func (m *model) headerView() string {
	var parts []string
	if m.width >= 100 {
		parts = append(parts, sBold.Render("garage-manager"))
	}
	parts = append(parts, m.svc.Cfg.Endpoint)
	cl := &m.cluster
	switch {
	case cl.health != nil:
		h := cl.health
		st := sGreen
		if h.Status != "healthy" {
			st = sRed
			if h.Status == "degraded" {
				st = sAmber
			}
		}
		parts = append(parts, st.Render(h.Status)+sDim.Render(fmt.Sprintf(" %d/%d nodes", h.StorageNodesUp, h.StorageNodes)))
	case cl.err != nil:
		parts = append(parts, sRed.Render("unreachable"))
	default:
		parts = append(parts, sDim.Render("connecting…"))
	}
	if cl.layout != nil {
		parts = append(parts, sDim.Render(fmt.Sprintf("layout v%d", cl.layout.Version)))
		if n := len(cl.layout.StagedRoleChanges); n > 0 {
			parts = append(parts, sAmber.Render(plural(n, "staged change")))
		}
	}
	return ansi.Truncate(strings.Join(parts, sDim.Render("  ·  ")), m.width, "…")
}

func (m *model) tabsView() string {
	var parts []string
	for i, n := range tabNames {
		label := fmt.Sprintf("%d %s", i+1, n)
		if i == m.tab {
			parts = append(parts, sTitle.Underline(true).Render(label))
		} else {
			parts = append(parts, sDim.Render(label))
		}
	}
	s := strings.Join(parts, "   ")
	if m.filtering || m.filter.Value() != "" {
		s += "   " + m.filter.View()
	}
	return ansi.Truncate(s, m.width, "…")
}

func (m *model) footerView() string {
	var hints string
	switch {
	case m.overlay != nil:
		hints = m.overlay.hints()
	case m.filtering:
		hints = "type to filter · enter keep · esc clear"
	default:
		switch m.tab {
		case tabBuckets:
			hints = m.buckets.hints()
		case tabKeys:
			hints = m.keys.hints()
		case tabTokens, tabCluster:
			hints = "↑↓ move"
		case tabAudit:
			hints = "↑↓ move"
		case tabSettings:
			hints = m.setting.hints()
		}
		for _, extra := range []string{" · / filter · r refresh · ? help · q quit", " · ? help · q quit", " · ? help"} {
			if ansi.StringWidth(hints+extra) <= m.width {
				hints += extra
				break
			}
		}
	}
	line := sDim.Render(ansi.Truncate(hints, m.width, "…"))
	if m.status != "" {
		st := sGreen
		if m.statusErr {
			st = sRed
		}
		return lipgloss.NewStyle().Width(m.width).Render(st.Render(m.status)) + "\n" + line
	}
	return line
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// copyToClipboard uses the local clipboard when there is one and OSC 52 for remote terminals (jump hosts).
func copyToClipboard(s string) {
	_ = clipboard.WriteAll(s)
	termenv.DefaultOutput().Copy(s)
}

const helpText = `Global
  1-6, tab        switch tab
  /               filter the current list (esc clears)
  r               refresh
  ?               this help
  q, ctrl+c       quit

Buckets
  enter           details: keys, aliases, quota, uploads, website
  n               new bucket (name, quota, key, permissions)
  e               set quota
  w               website access on/off (Garage's only form of public read)
  d               delete (empty buckets only, type the name to confirm)
  s               sort: no quota first / by usage

Keys
  enter           details: buckets and permissions
  n               new key (the secret is shown once, c copies it)
  a               allow or deny on a bucket
  x               set expiration
  d               delete (type the name to confirm)

Tokens
  admin tokens, expiring first (create and delete: garage-manager token)

Settings
  enter           edit the selected limit
  s               save to the config file

Quotas in Garage are soft: concurrent uploads can pass them.`
