package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// overlay takes the main area and all keys until it closes.
type overlay interface {
	update(m *model, msg tea.KeyMsg) (closed bool, cmd tea.Cmd)
	view(width int) string
	hints() string
}

type fieldKind int

const (
	fText fieldKind = iota
	fToggle
	fChoice
)

type field struct {
	key, label string
	kind       fieldKind
	input      textinput.Model
	on         bool
	options    []string
	choice     int
	hint       string
	// hidden fields are skipped (e.g. "existing key" when a new key is chosen).
	hidden func(f *form) bool
}

func textField(key, label, value, placeholder, hint string) *field {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = placeholder
	in.SetValue(value)
	in.Width = 40
	return &field{key: key, label: label, kind: fText, input: in, hint: hint}
}

func toggleField(key, label string, on bool) *field {
	return &field{key: key, label: label, kind: fToggle, on: on}
}

func choiceField(key, label string, options ...string) *field {
	return &field{key: key, label: label, kind: fChoice, options: options}
}

type form struct {
	title  string
	note   string
	fields []*field
	focus  int
	// check runs on every change: errors block submit, warnings and info are shown.
	check   func(f *form) (errs, warns, info []string)
	submit  func(f *form) tea.Cmd
	errs    []string
	warns   []string
	info    []string
	pending bool
}

func (f *form) get(key string) *field {
	for _, x := range f.fields {
		if x.key == key {
			return x
		}
	}
	panic("tui: no form field " + key)
}

func (f *form) val(key string) string    { return strings.TrimSpace(f.get(key).input.Value()) }
func (f *form) on(key string) bool       { return f.get(key).on }
func (f *form) choice(key string) string { x := f.get(key); return x.options[x.choice] }

func (f *form) visible(i int) bool {
	h := f.fields[i].hidden
	return h == nil || !h(f)
}

func (f *form) init() tea.Cmd {
	f.focus = -1
	f.step(1)
	f.revalidate()
	return textinput.Blink
}

func (f *form) step(d int) {
	n := len(f.fields)
	for i := 1; i <= n; i++ {
		j := ((f.focus+d*i)%n + n) % n
		if f.visible(j) {
			f.focus = j
			break
		}
	}
	for i, x := range f.fields {
		if x.kind == fText {
			if i == f.focus {
				x.input.Focus()
			} else {
				x.input.Blur()
			}
		}
	}
}

func (f *form) revalidate() {
	f.errs, f.warns, f.info = nil, nil, nil
	if f.check != nil {
		f.errs, f.warns, f.info = f.check(f)
	}
}

func (f *form) update(m *model, msg tea.KeyMsg) (bool, tea.Cmd) {
	if f.pending {
		return msg.String() == "esc", nil
	}
	cur := f.fields[f.focus]
	switch msg.String() {
	case "esc":
		return true, nil
	case "tab", "down":
		f.step(1)
		return false, nil
	case "shift+tab", "up":
		f.step(-1)
		return false, nil
	case "enter":
		f.revalidate()
		if len(f.errs) > 0 {
			return false, nil
		}
		f.pending = true
		return false, f.submit(f)
	}
	var cmd tea.Cmd
	switch cur.kind {
	case fText:
		cur.input, cmd = cur.input.Update(msg)
	case fToggle:
		if k := msg.String(); k == " " || k == "x" || k == "left" || k == "right" {
			cur.on = !cur.on
		}
	case fChoice:
		switch msg.String() {
		case " ", "right", "l":
			cur.choice = (cur.choice + 1) % len(cur.options)
		case "left", "h":
			cur.choice = (cur.choice + len(cur.options) - 1) % len(cur.options)
		}
	}
	f.revalidate()
	return false, cmd
}

func (f *form) view(width int) string {
	var b strings.Builder
	b.WriteString(sTitle.Render(f.title) + "\n")
	if f.note != "" {
		b.WriteString(sDim.Width(min(width, 76)).Render(f.note) + "\n")
	}
	b.WriteString("\n")
	for i, x := range f.fields {
		if !f.visible(i) {
			continue
		}
		focused := i == f.focus
		label := sDim.Render(fit(x.label, 16, false))
		if focused {
			label = sAccent.Bold(true).Render(fit(x.label, 16, false))
		}
		var v string
		switch x.kind {
		case fText:
			v = x.input.View()
		case fToggle:
			mark := "[ ]"
			if x.on {
				mark = "[x]"
			}
			if focused {
				v = sAccent.Render(mark)
			} else {
				v = mark
			}
		case fChoice:
			opts := make([]string, len(x.options))
			for j, o := range x.options {
				switch {
				case j == x.choice && focused:
					opts[j] = sAccent.Bold(true).Underline(true).Render(o)
				case j == x.choice:
					opts[j] = sBold.Underline(true).Render(o)
				default:
					opts[j] = sDim.Render(o)
				}
			}
			v = strings.Join(opts, sDim.Render(" · "))
		}
		line := label + v
		if x.hint != "" && focused {
			line += "  " + sDim.Render(x.hint)
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n")
	wrap := lipgloss.NewStyle().Width(min(width, 100))
	for _, e := range f.errs {
		b.WriteString(wrap.Render(sRed.Render("error  ")+e) + "\n")
	}
	for _, w := range f.warns {
		b.WriteString(wrap.Render(sAmber.Render("warn   ")+w) + "\n")
	}
	for _, s := range f.info {
		b.WriteString(wrap.Render(sDim.Render(s)) + "\n")
	}
	if f.pending {
		b.WriteString(sDim.Render("working…") + "\n")
	}
	return b.String()
}

func (f *form) hints() string {
	return "tab/↑↓ field · space toggle · ←→ choose · enter submit · esc cancel"
}

// typeConfirm asks the user to type a name before a destructive action.
type typeConfirm struct {
	title, detail, want string
	input               textinput.Model
	run                 func() tea.Cmd
	pending             bool
}

func newTypeConfirm(title, detail, want string, run func() tea.Cmd) *typeConfirm {
	in := textinput.New()
	in.Prompt = "> "
	in.Placeholder = want
	in.Focus()
	return &typeConfirm{title: title, detail: detail, want: want, input: in, run: run}
}

func (t *typeConfirm) update(m *model, msg tea.KeyMsg) (bool, tea.Cmd) {
	switch msg.String() {
	case "esc":
		return true, nil
	case "enter":
		if t.input.Value() == t.want && !t.pending {
			t.pending = true
			return false, t.run()
		}
		return false, nil
	}
	var cmd tea.Cmd
	t.input, cmd = t.input.Update(msg)
	return false, cmd
}

func (t *typeConfirm) view(width int) string {
	s := sTitle.Render(t.title) + "\n\n" + lipgloss.NewStyle().Width(min(width, 80)).Render(t.detail) + "\n\n" +
		"Type " + sBold.Render(t.want) + " to confirm:\n" + t.input.View() + "\n"
	if t.pending {
		s += "\n" + sDim.Render("working…")
	}
	return s
}

func (t *typeConfirm) hints() string { return "enter confirm · esc cancel" }

// yesNo is a short confirmation for reversible changes.
type yesNo struct {
	title, detail string
	run           func() tea.Cmd
	pending       bool
}

func (y *yesNo) update(m *model, msg tea.KeyMsg) (bool, tea.Cmd) {
	switch msg.String() {
	case "y", "enter":
		if !y.pending {
			y.pending = true
			return false, y.run()
		}
	case "n", "esc":
		return true, nil
	}
	return false, nil
}

func (y *yesNo) view(width int) string {
	s := sTitle.Render(y.title) + "\n\n" + lipgloss.NewStyle().Width(min(width, 80)).Render(y.detail) + "\n"
	if y.pending {
		s += "\n" + sDim.Render("working…")
	}
	return s
}

func (y *yesNo) hints() string { return "y confirm · n cancel" }

// textView shows text (help, secrets); copy, when set, is what c copies.
type textView struct {
	title, body, copy string
	copied            bool
}

func (t *textView) update(m *model, msg tea.KeyMsg) (bool, tea.Cmd) {
	switch msg.String() {
	case "c":
		if t.copy != "" {
			copyToClipboard(t.copy)
			t.copied = true
		}
	case "esc", "enter", "q", "?":
		return true, nil
	}
	return false, nil
}

func (t *textView) view(width int) string {
	s := sTitle.Render(t.title) + "\n\n" + t.body + "\n"
	if t.copied {
		s += "\n" + sGreen.Render("copied") + sDim.Render(" (OSC 52; the terminal must allow clipboard access)")
	}
	return s
}

func (t *textView) hints() string {
	if t.copy != "" {
		return "c copy secret · esc close"
	}
	return "esc close"
}
