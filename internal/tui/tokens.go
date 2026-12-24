package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/monobilisim/garage-manager/internal/garage"
)

type tokensMsg struct {
	items   []garage.AdminToken
	current *garage.AdminToken
	err     error
}

type tokensTab struct {
	loading bool
	err     error
	items   []garage.AdminToken
	current *garage.AdminToken
	list    list
}

func (m *model) loadTokens() tea.Cmd {
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		items, err := m.svc.C.ListAdminTokens(c)
		if err != nil {
			return tokensMsg{err: wrap("ListAdminTokens", err)}
		}
		current, _ := m.svc.C.CurrentAdminToken(c)
		return tokensMsg{items: items, current: current}
	}
}

func (t *tokensTab) handle(msg tokensMsg) {
	t.loading = false
	t.err = msg.err
	if msg.err == nil {
		t.items, t.current = msg.items, msg.current
	}
}

// rows lists expiring tokens first and tokens without expiration last.
func (t *tokensTab) rows(m *model) []garage.AdminToken {
	var out []garage.AdminToken
	for _, tk := range t.items {
		if m.matches(tk.Name, strings.Join(tk.Scope, " ")) {
			out = append(out, tk)
		}
	}
	slices.SortStableFunc(out, func(a, b garage.AdminToken) int {
		switch {
		case a.Expiration == nil && b.Expiration == nil:
			return strings.Compare(a.Name, b.Name)
		case a.Expiration == nil:
			return 1
		case b.Expiration == nil:
			return -1
		}
		return a.Expiration.Compare(*b.Expiration)
	})
	return out
}

func (t *tokensTab) isCurrent(tk garage.AdminToken) bool {
	return t.current != nil && tk.Name == t.current.Name && tk.ID != nil && t.current.ID != nil && *tk.ID == *t.current.ID
}

func scopeText(s []string) string {
	if slices.Contains(s, "*") {
		return "* (full)"
	}
	if len(s) <= 3 {
		return strings.Join(s, ", ")
	}
	return fmt.Sprintf("%s, … (%d)", strings.Join(s[:2], ", "), len(s))
}

func (t *tokensTab) view(m *model, width, height int) string {
	switch {
	case t.err != nil:
		return sRed.Render("Admin tokens could not be loaded") + "\n" + lipgloss.NewStyle().Width(width).Render(m.describe(t.err))
	case t.loading && t.items == nil:
		return sDim.Render("loading admin tokens…")
	}
	rows := t.rows(m)
	cols := []column{
		{title: "NAME", width: min(32, max(16, width/3))},
		{title: "EXPIRES", width: 10},
		{title: "CREATED", width: 10},
		{title: "SCOPE"},
	}
	var cells [][]cell
	for _, tk := range rows {
		name := c(tk.Name)
		if t.isCurrent(tk) {
			name = cparts(c(tk.Name), cs(" (this)", sDim))
		}
		created := cs("-", sDim)
		if tk.Created != nil {
			created = cs(tk.Created.Format("2006-01-02"), sDim)
		}
		scope := c(scopeText(tk.Scope))
		if slices.Contains(tk.Scope, "*") {
			scope = cs(scopeText(tk.Scope), sAmber)
		}
		cells = append(cells, []cell{name, m.expiryCell(tk.Expiration, tk.Expired), created, scope})
	}
	top := fmt.Sprintf("%d admin tokens", len(t.items)) + sDim.Render(" · secrets are shown only once, at creation")
	if len(cells) == 0 {
		return top + "\n\n" + sDim.Render("No token matches.")
	}
	return top + "\n" + renderTable(cols, cells, &t.list, width, height-1, true)
}

func (t *tokensTab) key(m *model, msg tea.KeyMsg) tea.Cmd {
	n := len(t.rows(m))
	switch msg.String() {
	case "up", "k":
		t.list.move(-1, n)
	case "down", "j":
		t.list.move(1, n)
	}
	return nil
}
