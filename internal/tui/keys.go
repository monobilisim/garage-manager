package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/monobilisim/garage-manager/internal/garage"
)

type keyListMsg struct {
	items []garage.KeyListItem
	err   error
}

type keyInfoMsg struct {
	info map[string]*garage.Key
	err  error
}

type keysTab struct {
	loading     bool
	err         error
	items       []garage.KeyListItem
	info        map[string]*garage.Key
	infoLoading bool
	infoErr     error
	list        list
	detail      bool
}

func (m *model) loadKeys() tea.Cmd {
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		items, err := m.svc.C.ListKeys(c)
		return keyListMsg{items, wrap("ListKeys", err)}
	}
}

// loadKeyInfo fetches every key's details (bucket count, create-bucket flag), eight at a time.
func (m *model) loadKeyInfo(items []garage.KeyListItem) tea.Cmd {
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		var (
			mu       sync.Mutex
			wg       sync.WaitGroup
			firstErr error
			sem      = make(chan struct{}, 8)
		)
		out := map[string]*garage.Key{}
		for _, it := range items {
			wg.Add(1)
			sem <- struct{}{}
			go func(id string) {
				defer func() { <-sem; wg.Done() }()
				k, err := m.svc.C.GetKey(c, id, false)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					if firstErr == nil {
						firstErr = err
					}
					return
				}
				out[id] = k
			}(it.ID)
		}
		wg.Wait()
		return keyInfoMsg{out, wrap("GetKeyInfo", firstErr)}
	}
}

func (t *keysTab) handle(m *model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case keyListMsg:
		t.loading = false
		t.err = msg.err
		if msg.err != nil {
			return nil
		}
		t.items = msg.items
		slices.SortFunc(t.items, func(a, b garage.KeyListItem) int { return strings.Compare(a.Name, b.Name) })
		t.infoLoading = true
		return m.loadKeyInfo(msg.items)
	case keyInfoMsg:
		t.infoLoading = false
		t.infoErr = msg.err
		t.info = msg.info
	}
	return nil
}

func (t *keysTab) rows(m *model) []garage.KeyListItem {
	var out []garage.KeyListItem
	for _, k := range t.items {
		if m.matches(k.Name, k.ID) {
			out = append(out, k)
		}
	}
	return out
}

func (t *keysTab) selected(m *model) *garage.KeyListItem {
	rows := t.rows(m)
	if t.list.cursor < len(rows) {
		return &rows[t.list.cursor]
	}
	return nil
}

func (m *model) expiryCell(exp *time.Time, expired bool) cell {
	switch {
	case expired:
		return cs("expired", sRed)
	case exp == nil:
		return cs("never", sDim)
	case time.Until(*exp) < time.Duration(m.svc.Cfg.Limits.Warnings.KeyExpiryDays)*24*time.Hour:
		return cs(exp.Format("2006-01-02"), sAmber)
	}
	return c(exp.Format("2006-01-02"))
}

func (t *keysTab) view(m *model, width, height int) string {
	switch {
	case t.err != nil:
		return sRed.Render("Keys could not be loaded") + "\n" + lipgloss.NewStyle().Width(width).Render(m.describe(t.err))
	case t.loading && t.items == nil:
		return sDim.Render("loading keys…")
	}
	rows := t.rows(m)
	if t.detail {
		if k := t.selected(m); k != nil {
			return m.keyDetail(k)
		}
		t.detail = false
	}
	cols := []column{
		{title: "NAME"},
		{title: "ID", width: 26},
		{title: "EXPIRES", width: 10},
		{title: "BUCKETS", width: 7, right: true},
		{title: "CREATE", width: 6},
	}
	var cells [][]cell
	for _, k := range rows {
		row := []cell{c(k.Name), cs(k.ID, sDim), m.expiryCell(k.Expiration, k.Expired), cs("…", sDim), cs("…", sDim)}
		if info := t.info[k.ID]; info != nil {
			row[3] = c(strconv.Itoa(len(info.Buckets)))
			if len(info.Buckets) == 0 {
				row[3] = cs("0", sAmber)
			}
			row[4] = cs("no", sDim)
			if info.Permissions.CreateBucket {
				row[4] = cs("yes", sRed)
			}
		}
		cells = append(cells, row)
	}
	parts := []string{fmt.Sprintf("%d keys", len(t.items))}
	if len(rows) != len(t.items) {
		parts[0] = fmt.Sprintf("%d of %d keys", len(rows), len(t.items))
	}
	if t.infoLoading {
		parts = append(parts, sDim.Render("loading details…"))
	}
	if t.infoErr != nil {
		parts = append(parts, sRed.Render(m.describe(t.infoErr)))
	}
	top := strings.Join(parts, sDim.Render(" · "))
	if len(rows) == 0 {
		if m.filter.Value() != "" {
			return top + "\n\n" + sDim.Render("No key matches the filter. esc clears it.")
		}
		return top + "\n\n" + sDim.Render("No keys yet. Press n to create one.")
	}
	return top + "\n" + renderTable(cols, cells, &t.list, width, height-1, true)
}

func (m *model) keyDetail(k *garage.KeyListItem) string {
	var b strings.Builder
	line := func(label, v string) { b.WriteString(sDim.Render(fit(label, 16, false)) + v + "\n") }
	b.WriteString(sTitle.Render(k.Name) + "\n\n")
	line("access key id", k.ID)
	if k.Created != nil {
		line("created", k.Created.Format("2006-01-02 15:04"))
	}
	e := m.expiryCell(k.Expiration, k.Expired)
	line("expires", e.style.Render(e.text))
	info := m.keys.info[k.ID]
	if info == nil {
		b.WriteString("\n" + sDim.Render("loading details…"))
		return b.String()
	}
	if info.Permissions.CreateBucket {
		line("create bucket", sRed.Render("yes")+"  can create buckets without a quota")
	} else {
		line("create bucket", "no")
	}
	b.WriteString("\n" + sHead.Render("BUCKETS") + "\n")
	if len(info.Buckets) == 0 {
		b.WriteString(sAmber.Render("none") + sDim.Render("  a grants access to a bucket") + "\n")
	}
	for _, kb := range info.Buckets {
		name := kb.ID
		if len(kb.GlobalAliases) > 0 {
			name = kb.GlobalAliases[0]
		} else if len(kb.LocalAliases) > 0 {
			name = kb.LocalAliases[0] + " (local)"
		}
		b.WriteString(kb.Permissions.String() + "  " + name + "\n")
	}
	return b.String()
}

func (t *keysTab) hints() string {
	if t.detail {
		return "esc back · a allow/deny · x expiration · d delete"
	}
	return "enter details · n new · a allow/deny · x expiration · d delete"
}

func (t *keysTab) key(m *model, msg tea.KeyMsg) tea.Cmd {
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
	case "home", "g":
		t.list.cursor = 0
	case "end", "G":
		t.list.cursor = n - 1
	case "enter":
		t.detail = n > 0
	case "esc":
		t.detail = false
	case "n":
		f := m.newKeyForm()
		m.overlay = f
		return f.init()
	case "a":
		if k := t.selected(m); k != nil {
			f := m.permForm(*k)
			m.overlay = f
			return f.init()
		}
	case "x":
		if k := t.selected(m); k != nil {
			f := m.expiryForm(*k)
			m.overlay = f
			return f.init()
		}
	case "d":
		if k := t.selected(m); k != nil {
			key := *k
			want := key.Name
			if want == "" {
				want = key.ID
			}
			t.detail = false
			m.overlay = newTypeConfirm("Delete key "+want,
				"The key "+key.ID+" stops working at once and loses all bucket permissions. This cannot be undone.",
				want, func() tea.Cmd {
					return func() tea.Msg {
						c, cancel := ctx()
						defer cancel()
						err := m.svc.C.DeleteKey(c, key.ID)
						return actionMsg{status: "key " + want + " deleted", err: wrap("DeleteKey", err), reload: []int{tabKeys, tabBuckets}}
					}
				})
		}
	}
	return nil
}

// parseExpiry reads YYYY-MM-DD (end of that day, UTC) or "never".
func parseExpiry(s string) (t *time.Time, never bool, err error) {
	switch s {
	case "", "never":
		return nil, true, nil
	}
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		return nil, false, fmt.Errorf("expiration must be YYYY-MM-DD or never")
	}
	d = d.Add(24*time.Hour - time.Second)
	if d.Before(time.Now()) {
		return nil, false, fmt.Errorf("expiration %s is in the past", s)
	}
	return &d, false, nil
}

// secretView shows a new key's credentials once.
func (m *model) secretView(c context.Context, k *garage.Key, title string) overlay {
	if k.SecretAccessKey == nil {
		if full, err := m.svc.C.GetKey(c, k.AccessKeyID, true); err == nil {
			k = full
		}
	}
	secret := "(Garage did not return the secret)"
	if k.SecretAccessKey != nil {
		secret = *k.SecretAccessKey
	}
	body := sDim.Render(fit("key name", 20, false)) + k.Name + "\n" +
		sDim.Render(fit("access key id", 20, false)) + k.AccessKeyID + "\n" +
		sDim.Render(fit("secret access key", 20, false)) + sBold.Render(secret) + "\n\n" +
		sAmber.Render("shown once") + "  Store the secret now; it is not shown in lists."
	if ep := m.svc.Cfg.S3Endpoint; ep != "" {
		body += "\n\n" + sDim.Render(fmt.Sprintf("S3 endpoint %s, region %s", ep, m.svc.Cfg.Region))
	}
	cp := ""
	if k.SecretAccessKey != nil {
		cp = *k.SecretAccessKey
	}
	return &textView{title: title, body: body, copy: cp}
}

func (m *model) newKeyForm() *form {
	f := &form{
		title: "New key",
		note:  "The key gets no bucket and no create-bucket permission. Grant buckets with a.",
		fields: []*field{
			textField("name", "name", "", "e.g. acme-prod-app", ""),
			textField("expires", "expires", "", "never", "YYYY-MM-DD or never"),
		},
	}
	f.check = func(f *form) (errs, warns, info []string) {
		if f.val("name") == "" {
			errs = append(errs, "name is required")
		}
		for _, k := range m.keys.items {
			if k.Name == f.val("name") && k.Name != "" {
				warns = append(warns, "another key already has this name")
			}
		}
		if _, _, err := parseExpiry(f.val("expires")); err != nil {
			errs = append(errs, err.Error())
		}
		return
	}
	f.submit = func(f *form) tea.Cmd {
		name := f.val("name")
		exp, _, _ := parseExpiry(f.val("expires"))
		return func() tea.Msg {
			c, cancel := ctx()
			defer cancel()
			k, err := m.svc.C.CreateKey(c, garage.UpdateKeyRequest{Name: &name, Expiration: exp})
			if err != nil {
				return actionMsg{err: wrap("CreateKey", err)}
			}
			return actionMsg{status: "key " + name + " created", reload: []int{tabKeys}, show: m.secretView(c, k, "Key "+name+" created")}
		}
	}
	return f
}

func (m *model) findBucket(s string) *bucketRow {
	for _, it := range m.buckets.items {
		if it.ID == s || slices.Contains(it.GlobalAliases, s) {
			return &bucketRow{id: it.ID, name: bucketName(it), item: it}
		}
	}
	return nil
}

func (m *model) permForm(k garage.KeyListItem) *form {
	f := &form{
		title: "Bucket permission for " + k.Name,
		note:  "allow adds the ticked permissions, deny removes them.",
		fields: []*field{
			choiceField("action", "action", "allow", "deny"),
			textField("bucket", "bucket", "", "bucket name or id", ""),
			toggleField("read", "read", true),
			toggleField("write", "write", true),
			toggleField("owner", "owner", false),
		},
	}
	f.check = func(f *form) (errs, warns, info []string) {
		b := f.val("bucket")
		switch {
		case b == "":
			errs = append(errs, "bucket is required")
		case m.findBucket(b) == nil:
			errs = append(errs, "no bucket named "+b)
		}
		p := garage.Perm{Read: f.on("read"), Write: f.on("write"), Owner: f.on("owner")}
		if p == (garage.Perm{}) {
			errs = append(errs, "tick at least one permission")
		}
		if info := m.keys.info[k.ID]; info != nil && b != "" {
			for _, kb := range info.Buckets {
				if kb.ID == b || slices.Contains(kb.GlobalAliases, b) {
					infoLine := "current: " + kb.Permissions.String()
					return errs, warns, []string{infoLine}
				}
			}
		}
		return
	}
	f.submit = func(f *form) tea.Cmd {
		br := m.findBucket(f.val("bucket"))
		p := garage.Perm{Read: f.on("read"), Write: f.on("write"), Owner: f.on("owner")}
		allow := f.choice("action") == "allow"
		return func() tea.Msg {
			c, cancel := ctx()
			defer cancel()
			if allow {
				err := m.svc.C.AllowBucketKey(c, br.id, k.ID, p)
				return actionMsg{status: fmt.Sprintf("%s allowed %s on %s", k.Name, p, br.name), err: wrap("AllowBucketKey", err), reload: []int{tabKeys, tabBuckets}}
			}
			err := m.svc.C.DenyBucketKey(c, br.id, k.ID, p)
			return actionMsg{status: fmt.Sprintf("%s denied %s on %s", k.Name, p, br.name), err: wrap("DenyBucketKey", err), reload: []int{tabKeys, tabBuckets}}
		}
	}
	return f
}

func (m *model) expiryForm(k garage.KeyListItem) *form {
	cur := "never"
	if k.Expiration != nil {
		cur = k.Expiration.Format("2006-01-02")
	}
	f := &form{
		title:  "Expiration of " + k.Name,
		fields: []*field{textField("expires", "expires", cur, "never", "YYYY-MM-DD or never")},
	}
	f.check = func(f *form) (errs, warns, info []string) {
		if _, _, err := parseExpiry(f.val("expires")); err != nil {
			errs = append(errs, err.Error())
		}
		return
	}
	f.submit = func(f *form) tea.Cmd {
		exp, never, _ := parseExpiry(f.val("expires"))
		return func() tea.Msg {
			c, cancel := ctx()
			defer cancel()
			_, err := m.svc.C.UpdateKey(c, k.ID, garage.UpdateKeyRequest{Expiration: exp, NeverExpires: never})
			status := k.Name + " never expires"
			if exp != nil {
				status = k.Name + " expires " + exp.Format("2006-01-02")
			}
			return actionMsg{status: status, err: wrap("UpdateKey", err), reload: []int{tabKeys}}
		}
	}
	return f
}
