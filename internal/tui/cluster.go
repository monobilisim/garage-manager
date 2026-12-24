package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/monobilisim/garage-manager/internal/garage"
	"github.com/monobilisim/garage-manager/internal/service"
	"github.com/monobilisim/garage-manager/internal/size"
)

type clusterMsg struct {
	health *garage.ClusterHealth
	status *garage.ClusterStatus
	stats  *garage.ClusterStatistics
	layout *garage.ClusterLayout
	err    error
}

type clusterTab struct {
	loading bool
	err     error
	health  *garage.ClusterHealth
	status  *garage.ClusterStatus
	stats   *garage.ClusterStatistics
	layout  *garage.ClusterLayout
	list    list
}

func (m *model) loadCluster() tea.Cmd {
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		var msg clusterMsg
		var err error
		if msg.health, err = m.svc.C.ClusterHealth(c); err != nil {
			return clusterMsg{err: wrap("GetClusterHealth", err)}
		}
		if msg.status, err = m.svc.C.ClusterStatus(c); err != nil {
			msg.err = wrap("GetClusterStatus", err)
		}
		if l, err := m.svc.C.ClusterLayout(c); err == nil {
			msg.layout = l
		}
		if s, err := m.svc.C.ClusterStatistics(c); err == nil {
			msg.stats = s
		}
		return msg
	}
}

func (t *clusterTab) handle(msg clusterMsg) {
	t.loading = false
	t.err = msg.err
	if msg.health != nil {
		t.health, t.status, t.stats, t.layout = msg.health, msg.status, msg.stats, msg.layout
	}
}

func nodeName(n garage.Node) string {
	if n.Hostname != nil {
		return *n.Hostname
	}
	return n.ID[:min(16, len(n.ID))]
}

func (t *clusterTab) nodes(m *model) []garage.Node {
	if t.status == nil {
		return nil
	}
	var out []garage.Node
	for _, n := range t.status.Nodes {
		zone := ""
		if n.Role != nil {
			zone = n.Role.Zone
		}
		if m.matches(nodeName(n), n.ID, zone) {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b garage.Node) int { return strings.Compare(nodeName(a), nodeName(b)) })
	return out
}

func (t *clusterTab) view(m *model, width, height int) string {
	if t.health == nil {
		switch {
		case t.err != nil:
			return sRed.Render("Cluster status could not be loaded") + "\n" + lipgloss.NewStyle().Width(width).Render(m.describe(t.err))
		default:
			return sDim.Render("loading cluster…")
		}
	}
	h := t.health
	var lines []string
	st := sGreen
	if h.Status != "healthy" {
		st = sRed
		if h.Status == "degraded" {
			st = sAmber
		}
	}
	lines = append(lines, st.Render(h.Status)+fmt.Sprintf("  %d/%d storage nodes up · %d/%d connected · partitions %d ok, %d quorum of %d",
		h.StorageNodesUp, h.StorageNodes, h.ConnectedNodes, h.KnownNodes, h.PartitionsAllOk, h.PartitionsQuorum, h.Partitions))
	var info []string
	if t.layout != nil {
		info = append(info, fmt.Sprintf("layout v%d", t.layout.Version))
		if n := len(t.layout.StagedRoleChanges); n > 0 {
			info = append(info, sAmber.Render(plural(n, "staged role change"))+sDim.Render(" (garage-manager layout preview/apply)"))
		}
	}
	if t.stats != nil {
		if t.stats.BucketCount != nil {
			info = append(info, fmt.Sprintf("%d buckets", *t.stats.BucketCount))
		}
		if t.stats.DataAvail != nil {
			info = append(info, size.Format(*t.stats.DataAvail)+" data available")
		}
	}
	if len(info) > 0 {
		lines = append(lines, sDim.Render(strings.Join(info, " · ")))
	}
	if t.err != nil {
		lines = append(lines, sRed.Render(m.describe(t.err)))
	}
	nodes := t.nodes(m)
	cols := []column{
		{title: "HOST"},
		{title: "ZONE", width: 6},
		{title: "CAPACITY", width: 9, right: true},
		{title: "DATA FREE", width: 14, right: true},
		{title: "RESYNC", width: 7, right: true},
		{title: "STATE", width: 5},
		{title: "ROLE", width: 8},
	}
	var cells [][]cell
	for _, n := range nodes {
		row := []cell{c(nodeName(n)), c(""), c(""), c(""), c(""), cs("up", sGreen), cs("no role", sAmber)}
		if n.Role != nil {
			row[1] = c(n.Role.Zone)
			if n.Role.Capacity != nil {
				row[2] = c(size.Format(*n.Role.Capacity))
				row[6] = c("storage")
			} else {
				row[6] = c("gateway")
			}
		}
		if n.Draining {
			row[6] = cs("draining", sAmber)
		}
		if d := n.DataPartition; d != nil && d.Total > 0 {
			pct := int(d.Available * 100 / d.Total)
			s := sPlain
			if pct < 15 {
				s = sAmber
			}
			row[3] = cs(fmt.Sprintf("%s %d%%", size.Format(d.Available), pct), s)
		}
		if n.ResyncQueueLen != nil {
			row[4] = c(fmt.Sprint(*n.ResyncQueueLen))
		}
		if !n.IsUp {
			row[5] = cs("down", sRed)
		}
		cells = append(cells, row)
	}
	top := strings.Join(lines, "\n")
	if len(cells) == 0 {
		return top + "\n\n" + sDim.Render("No node matches.")
	}
	return top + "\n\n" + renderTable(cols, cells, &t.list, width, height-len(lines)-1, true)
}

func (t *clusterTab) key(m *model, msg tea.KeyMsg) tea.Cmd {
	n := len(t.nodes(m))
	switch msg.String() {
	case "up", "k":
		t.list.move(-1, n)
	case "down", "j":
		t.list.move(1, n)
	}
	return nil
}

type auditMsg struct {
	findings []service.Finding
	err      error
}

type auditTab struct {
	loading  bool
	err      error
	findings []service.Finding
	list     list
}

func (m *model) runAudit() tea.Cmd {
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		f, err := m.svc.Audit(c)
		if f == nil && err == nil {
			f = []service.Finding{}
		}
		return auditMsg{f, err}
	}
}

func (t *auditTab) handle(msg auditMsg) {
	t.loading = false
	t.err = msg.err
	if msg.err == nil {
		t.findings = msg.findings
	}
}

func (t *auditTab) rows(m *model) []service.Finding {
	var out []service.Finding
	for _, f := range t.findings {
		if m.matches(f.Severity.String(), f.Kind, f.Target, f.Message) {
			out = append(out, f)
		}
	}
	return out
}

func sevStyle(s service.Severity) lipgloss.Style {
	switch s {
	case service.Crit:
		return sRed
	case service.Warn:
		return sAmber
	}
	return sDim
}

func (t *auditTab) view(m *model, width, height int) string {
	switch {
	case t.loading:
		return sDim.Render("running audit… (reads every bucket and key)")
	case t.err != nil:
		return sRed.Render("Audit failed") + "\n" + lipgloss.NewStyle().Width(width).Render(m.describe(t.err))
	case t.findings == nil:
		return sDim.Render("Press r to run the audit.")
	}
	var n [3]int
	for _, f := range t.findings {
		n[f.Severity]++
	}
	top := sRed.Render(fmt.Sprintf("%d crit", n[service.Crit])) + sDim.Render(" · ") +
		sAmber.Render(fmt.Sprintf("%d warn", n[service.Warn])) + sDim.Render(" · ") +
		fmt.Sprintf("%d info", n[service.Info])
	if n[service.Crit]+n[service.Warn] == 0 {
		top = sGreen.Render("clean") + sDim.Render(fmt.Sprintf("  no crit or warn findings, %d info", n[service.Info]))
	}
	rows := t.rows(m)
	cols := []column{
		{title: "SEV", width: 4},
		{title: "KIND", width: 7},
		{title: "TARGET", width: min(28, max(14, width/4))},
		{title: "FINDING"},
	}
	var cells [][]cell
	for _, f := range rows {
		cells = append(cells, []cell{cs(f.Severity.String(), sevStyle(f.Severity)), cs(f.Kind, sDim), c(f.Target), c(f.Message)})
	}
	if len(cells) == 0 {
		if len(t.findings) > 0 {
			return top + "\n\n" + sDim.Render("No finding matches the filter.")
		}
		return top
	}
	return top + "\n\n" + renderTable(cols, cells, &t.list, width, height-2, true)
}

func (t *auditTab) key(m *model, msg tea.KeyMsg) tea.Cmd {
	n := len(t.rows(m))
	switch msg.String() {
	case "up", "k":
		t.list.move(-1, n)
	case "down", "j":
		t.list.move(1, n)
	case "pgup":
		t.list.move(-10, n)
	case "pgdown":
		t.list.move(10, n)
	}
	return nil
}
