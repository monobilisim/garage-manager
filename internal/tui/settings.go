package tui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/monobilisim/garage-manager/internal/config"
	"github.com/monobilisim/garage-manager/internal/size"
)

type setting struct {
	group, label string
	options      []string // set for booleans and enums: enter cycles them
	get          func() string
	set          func(string) error
}

type settingsTab struct {
	cfg     *config.Config
	items   []setting
	list    list
	editing bool
	input   textinput.Model
	dirty   bool
}

func sizeSetting(group, label string, v *size.Value) setting {
	return setting{group: group, label: label,
		get: func() string {
			if *v == 0 {
				return ""
			}
			return strings.ReplaceAll(size.Format(int64(*v)), " ", "")
		},
		set: func(s string) error {
			if s == "" {
				*v = 0
				return nil
			}
			n, err := size.Parse(s)
			if err != nil {
				return err
			}
			*v = size.Value(n)
			return nil
		}}
}

func intSetting(group, label string, get func() int64, set func(int64)) setting {
	return setting{group: group, label: label,
		get: func() string { return strconv.FormatInt(get(), 10) },
		set: func(s string) error {
			if s == "" {
				s = "0"
			}
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || n < 0 {
				return fmt.Errorf("%s must be a whole number", label)
			}
			set(n)
			return nil
		}}
}

func (t *settingsTab) init(cfg *config.Config) {
	t.cfg = cfg
	l := &cfg.Limits
	t.input = textinput.New()
	t.input.Prompt = ""
	t.input.Width = 40
	t.items = []setting{
		{group: "quota", label: "required", options: []string{"true", "false"},
			get: func() string { return strconv.FormatBool(l.Quota.Required) },
			set: func(s string) error { l.Quota.Required = s == "true"; return nil }},
		sizeSetting("quota", "min", &l.Quota.Min),
		sizeSetting("quota", "max", &l.Quota.Max),
		sizeSetting("quota", "default", &l.Quota.Default),
		intSetting("quota", "maxObjects", func() int64 { return l.Quota.MaxObjects }, func(n int64) { l.Quota.MaxObjects = n }),
		{group: "naming", label: "customers",
			get: func() string { return strings.Join(l.Naming.Customers, ", ") },
			set: func(s string) error {
				l.Naming.Customers = nil
				for _, p := range strings.Split(s, ",") {
					if p = strings.TrimSpace(p); p != "" {
						l.Naming.Customers = append(l.Naming.Customers, p)
					}
				}
				return nil
			}},
		{group: "naming", label: "pattern",
			get: func() string { return l.Naming.Pattern },
			set: func(s string) error {
				if _, err := regexp.Compile(s); err != nil {
					return fmt.Errorf("invalid pattern: %v", err)
				}
				l.Naming.Pattern = s
				return nil
			}},
		{group: "naming", label: "enforce", options: []string{"error", "warn"},
			get: func() string {
				if l.Naming.Enforce == "" {
					return "error"
				}
				return l.Naming.Enforce
			},
			set: func(s string) error { l.Naming.Enforce = s; return nil }},
		intSetting("warnings", "usageWarnPercent", func() int64 { return int64(l.Warnings.UsageWarnPercent) }, func(n int64) { l.Warnings.UsageWarnPercent = int(n) }),
		intSetting("warnings", "usageCritPercent", func() int64 { return int64(l.Warnings.UsageCritPercent) }, func(n int64) { l.Warnings.UsageCritPercent = int(n) }),
		intSetting("warnings", "keyExpiryDays", func() int64 { return int64(l.Warnings.KeyExpiryDays) }, func(n int64) { l.Warnings.KeyExpiryDays = int(n) }),
		sizeSetting("warnings", "unfinishedUploads", &l.Warnings.UnfinishedUpload),
	}
}

func (t *settingsTab) view(m *model, width, height int) string {
	var b strings.Builder
	path := t.cfg.Path()
	b.WriteString(sDim.Render("Limits from ") + path)
	if t.dirty {
		b.WriteString("  " + sAmber.Render("unsaved") + sDim.Render("  s saves; changes already apply here"))
	}
	b.WriteString("\n")
	group := ""
	for i, s := range t.items {
		if s.group != group {
			group = s.group
			b.WriteString("\n" + sHead.Render(strings.ToUpper(group)) + "\n")
		}
		sel := i == t.list.cursor
		label := fit(s.label, 20, false) + "  "
		val := s.get()
		if val == "" {
			val = sDim.Render("not set")
		}
		switch {
		case sel && t.editing:
			b.WriteString(sAccent.Bold(true).Render(label) + t.input.View() + "\n")
		case sel:
			b.WriteString(renderRow([]column{{width: 20}, {width: max(20, min(width-22, 60))}}, []int{20, max(20, min(width-22, 60))},
				[]cell{c(s.label), c(s.get())}, true) + "\n")
		default:
			b.WriteString(label + val + "\n")
		}
	}
	return b.String()
}

func (t *settingsTab) hints() string {
	if t.editing {
		return "enter apply · esc cancel"
	}
	return "↑↓ move · enter edit · s save"
}

func (t *settingsTab) key(m *model, msg tea.KeyMsg) tea.Cmd {
	cur := &t.items[t.list.cursor]
	if t.editing {
		switch msg.String() {
		case "esc":
			t.editing = false
		case "enter":
			if err := cur.set(strings.TrimSpace(t.input.Value())); err != nil {
				m.flash(err.Error(), true)
				return nil
			}
			t.editing = false
			t.dirty = true
			m.status = ""
		default:
			var cmd tea.Cmd
			t.input, cmd = t.input.Update(msg)
			return cmd
		}
		return nil
	}
	switch msg.String() {
	case "up", "k":
		t.list.move(-1, len(t.items))
	case "down", "j":
		t.list.move(1, len(t.items))
	case "enter", " ":
		if cur.options != nil {
			v := cur.get()
			next := cur.options[0]
			for i, o := range cur.options {
				if o == v {
					next = cur.options[(i+1)%len(cur.options)]
				}
			}
			_ = cur.set(next)
			t.dirty = true
			return nil
		}
		t.editing = true
		t.input.SetValue(cur.get())
		t.input.CursorEnd()
		return t.input.Focus()
	case "s":
		if err := t.cfg.Save(); err != nil {
			m.flash("save failed: "+err.Error(), true)
			return nil
		}
		t.dirty = false
		m.flash("saved to "+t.cfg.Path(), false)
	}
	return nil
}
