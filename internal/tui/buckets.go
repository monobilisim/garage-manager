package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/monobilisim/garage-manager/internal/garage"
	"github.com/monobilisim/garage-manager/internal/service"
	"github.com/monobilisim/garage-manager/internal/size"
)

type bucketListMsg struct {
	items []garage.BucketListItem
	err   error
}

type bucketInfoMsg struct {
	items []garage.Bucket
	err   error
}

type bucketsTab struct {
	loading     bool
	err         error
	items       []garage.BucketListItem
	info        map[string]*garage.Bucket
	infoLoading bool
	infoErr     error
	list        list
	detail      bool
	sortUsage   bool
}

type bucketRow struct {
	id, name string
	item     garage.BucketListItem
	info     *garage.Bucket
}

func (m *model) loadBuckets() tea.Cmd {
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		items, err := m.svc.C.ListBuckets(c)
		return bucketListMsg{items, wrap("ListBuckets", err)}
	}
}

func (m *model) loadBucketInfo() tea.Cmd {
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		items, err := m.svc.C.ListBucketsInfo(c)
		return bucketInfoMsg{items, wrap("ListBucketsInfo", err)}
	}
}

func (t *bucketsTab) handle(m *model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case bucketListMsg:
		t.loading = false
		t.err = msg.err
		if msg.err != nil {
			return nil
		}
		t.items = msg.items
		t.infoLoading = true
		return m.loadBucketInfo()
	case bucketInfoMsg:
		t.infoLoading = false
		t.infoErr = msg.err
		if msg.err == nil {
			t.info = map[string]*garage.Bucket{}
			for i := range msg.items {
				t.info[msg.items[i].ID] = &msg.items[i]
			}
		}
	}
	return nil
}

func bucketName(it garage.BucketListItem) string {
	if len(it.GlobalAliases) > 0 {
		return it.GlobalAliases[0]
	}
	for _, l := range it.LocalAliases {
		return l.Alias + " (local)"
	}
	return it.ID
}

func (t *bucketsTab) rows(m *model) []bucketRow {
	var rows []bucketRow
	for _, it := range t.items {
		r := bucketRow{id: it.ID, name: bucketName(it), item: it, info: t.info[it.ID]}
		if m.matches(append([]string{r.name, r.id}, it.GlobalAliases...)...) {
			rows = append(rows, r)
		}
	}
	// Buckets without a size quota first, then by name or by usage.
	rank := func(r bucketRow) int {
		if r.info == nil {
			return 1
		}
		if service.UsagePercent(r.info) < 0 {
			return 0
		}
		return 2
	}
	slices.SortStableFunc(rows, func(a, b bucketRow) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		if t.sortUsage && a.info != nil && b.info != nil {
			if d := service.UsagePercent(b.info) - service.UsagePercent(a.info); d != 0 {
				return d
			}
		}
		return strings.Compare(a.name, b.name)
	})
	return rows
}

func (t *bucketsTab) selected(m *model) *bucketRow {
	rows := t.rows(m)
	if t.list.cursor < len(rows) {
		return &rows[t.list.cursor]
	}
	return nil
}

func (m *model) usageStyle(pct int) lipgloss.Style {
	w := m.svc.Cfg.Limits.Warnings
	switch {
	case pct < 0, w.UsageCritPercent > 0 && pct >= w.UsageCritPercent:
		return sRed
	case w.UsageWarnPercent > 0 && pct >= w.UsageWarnPercent:
		return sAmber
	}
	return sGreen
}

func (t *bucketsTab) view(m *model, width, height int) string {
	switch {
	case t.err != nil:
		return sRed.Render("Buckets could not be loaded") + "\n" + lipgloss.NewStyle().Width(width).Render(m.describe(t.err))
	case t.loading && t.items == nil:
		return sDim.Render("loading buckets…")
	}
	rows := t.rows(m)
	if t.detail {
		if r := t.selected(m); r != nil {
			return m.bucketDetail(r, width)
		}
		t.detail = false
	}
	barW := 10
	if width < 100 {
		barW = 6
	}
	cols := []column{
		{title: "NAME"},
		{title: "USED / QUOTA", width: 19, right: true},
		{title: "", width: barW},
		{title: "USE", width: 4, right: true},
		{title: "OBJECTS", width: 8, right: true},
		{title: "KEYS", width: 4, right: true},
		{title: "WEB", width: 3},
	}
	var cells [][]cell
	for _, r := range rows {
		if r.info == nil {
			msg := "loading usage"
			if t.infoErr != nil {
				msg = "usage unavailable"
			}
			cells = append(cells, []cell{c(r.name), cs(msg, sDim), c(""), c(""), c(""), c(""), c("")})
			continue
		}
		b := r.info
		pct := service.UsagePercent(b)
		st := m.usageStyle(pct)
		var usage, pctCell cell
		var barCell cell
		if pct < 0 {
			usage = cparts(c(size.Format(b.Bytes)+" / "), cs("no quota", sRed))
			barCell = c("")
			pctCell = c("")
		} else {
			usage = c(size.Format(b.Bytes) + " / " + size.Format(*b.Quotas.MaxSize))
			barCell = cparts(bar(pct, barW, st)...)
			pctCell = cs(fmt.Sprintf("%d%%", pct), st)
		}
		web := c("")
		if b.WebsiteAccess {
			web = cs("web", sAmber)
		}
		cells = append(cells, []cell{c(r.name), usage, barCell, pctCell, c(strconv.FormatInt(b.Objects, 10)), c(strconv.Itoa(len(b.Keys))), web})
	}
	top := t.summary(m, len(rows))
	if len(rows) == 0 {
		if m.filter.Value() != "" {
			return top + "\n\n" + sDim.Render("No bucket matches the filter. esc clears it.")
		}
		return top + "\n\n" + sDim.Render("No buckets yet. Press n to create one with a quota.")
	}
	return top + "\n" + renderTable(cols, cells, &t.list, width, height-1, true)
}

func (t *bucketsTab) summary(m *model, shown int) string {
	parts := []string{fmt.Sprintf("%d buckets", len(t.items))}
	if shown != len(t.items) {
		parts[0] = fmt.Sprintf("%d of %d buckets", shown, len(t.items))
	}
	if t.info != nil {
		unl := 0
		for _, b := range t.info {
			if service.UsagePercent(b) < 0 {
				unl++
			}
		}
		if unl > 0 {
			parts = append(parts, sRed.Render(fmt.Sprintf("%d without quota", unl)))
		} else {
			parts = append(parts, sGreen.Render("all have a quota"))
		}
	}
	if t.infoLoading {
		parts = append(parts, sDim.Render("loading usage…"))
	}
	if t.infoErr != nil {
		parts = append(parts, sRed.Render("usage: "+m.describe(t.infoErr)))
	}
	if t.sortUsage {
		parts = append(parts, sDim.Render("sorted by usage"))
	}
	return strings.Join(parts, sDim.Render(" · "))
}

func (m *model) bucketDetail(r *bucketRow, width int) string {
	var b strings.Builder
	line := func(label, v string) { b.WriteString(sDim.Render(fit(label, 18, false)) + v + "\n") }
	b.WriteString(sTitle.Render(r.name) + "\n\n")
	line("id", r.id)
	line("global aliases", strings.Join(r.item.GlobalAliases, ", "))
	var locals []string
	for _, l := range r.item.LocalAliases {
		locals = append(locals, l.Alias+" ("+l.AccessKeyID+")")
	}
	if len(locals) > 0 {
		line("local aliases", strings.Join(locals, ", "))
	}
	info := r.info
	if info == nil {
		b.WriteString("\n" + sDim.Render("loading details…"))
		return b.String()
	}
	line("created", info.Created.Format("2006-01-02 15:04"))
	pct := service.UsagePercent(info)
	if pct < 0 {
		line("size quota", sRed.Render("no quota")+sDim.Render("  (e sets one)"))
	} else {
		st := m.usageStyle(pct)
		line("size quota", fmt.Sprintf("%s of %s  ", size.Format(info.Bytes), size.Format(*info.Quotas.MaxSize))+
			renderCell(cparts(bar(pct, 20, st)...), 20, false, false)+st.Render(fmt.Sprintf(" %d%%", pct)))
	}
	if info.Quotas.MaxObjects != nil {
		line("object quota", fmt.Sprintf("%d of %d objects", info.Objects, *info.Quotas.MaxObjects))
	} else {
		line("objects", fmt.Sprintf("%d  %s", info.Objects, sDim.Render("(no object quota)")))
	}
	up := fmt.Sprintf("%d uploads, %d multipart (%s)", info.UnfinishedUploads, info.UnfinishedMultipartUploads, size.Format(info.UnfinishedMultipartUploadBytes))
	if w := m.svc.Cfg.Limits.Warnings.UnfinishedUpload; w > 0 && info.UnfinishedMultipartUploadBytes > int64(w) {
		up = sAmber.Render("over limit ") + up
	}
	line("unfinished", up)
	if info.WebsiteAccess {
		doc := "index.html"
		if info.WebsiteConfig != nil {
			doc = info.WebsiteConfig.IndexDocument
			if info.WebsiteConfig.ErrorDocument != nil {
				doc += ", error " + *info.WebsiteConfig.ErrorDocument
			}
		}
		line("website", sAmber.Render("on")+"  public read on the web endpoint, index "+doc)
	} else {
		line("website", "off")
	}
	b.WriteString("\n" + sHead.Render("KEYS") + "\n")
	if len(info.Keys) == 0 {
		b.WriteString(sAmber.Render("none") + sDim.Render("  no key can use this bucket (grant one from the Keys tab, a)") + "\n")
	}
	for _, k := range info.Keys {
		b.WriteString(fmt.Sprintf("%s  %s  %s\n", k.Permissions.String(), fit(k.AccessKeyID, 26, false), k.Name))
	}
	return b.String()
}

func (t *bucketsTab) hints() string {
	if t.detail {
		return "esc back · e quota · w website · d delete"
	}
	return "enter details · n new · e quota · w website · d delete · s sort"
}

func (t *bucketsTab) key(m *model, msg tea.KeyMsg) tea.Cmd {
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
	case "s":
		t.sortUsage = !t.sortUsage
	case "n":
		f := m.newBucketForm()
		m.overlay = f
		return f.init()
	case "e":
		if r := t.selected(m); r != nil {
			f := m.quotaForm(r)
			m.overlay = f
			return f.init()
		}
	case "w":
		if r := t.selected(m); r != nil && r.info != nil {
			m.overlay = m.websiteConfirm(r)
		}
	case "d":
		if r := t.selected(m); r != nil {
			if r.info != nil && r.info.Objects > 0 {
				m.flash(fmt.Sprintf("%s has %d objects; only empty buckets can be deleted", r.name, r.info.Objects), true)
				return nil
			}
			name := r.name
			t.detail = false
			m.overlay = newTypeConfirm("Delete bucket "+name,
				"The bucket and its aliases are removed. Keys stay. Garage refuses buckets that still hold objects.",
				name, func() tea.Cmd {
					return func() tea.Msg {
						c, cancel := ctx()
						defer cancel()
						err := m.svc.DeleteBucket(c, r.id)
						return actionMsg{status: "bucket " + name + " deleted", err: wrap("DeleteBucket", err), reload: []int{tabBuckets}}
					}
				})
		}
	}
	return nil
}

func (m *model) knownKey(s string) bool {
	for _, k := range m.keys.items {
		if k.ID == s || k.Name == s {
			return true
		}
	}
	return false
}

func (m *model) newBucketForm() *form {
	q := m.svc.Cfg.Limits.Quota
	quotaPH := "e.g. 500GiB"
	if q.Default > 0 {
		quotaPH = "default " + size.Format(int64(q.Default))
	}
	objPH := "none"
	if q.MaxObjects > 0 {
		objPH = fmt.Sprintf("default %d", q.MaxObjects)
	}
	f := &form{
		title: "New bucket",
		note:  "Every bucket gets a size quota. Garage quotas are soft limits.",
		fields: []*field{
			textField("name", "name", "", "<customer>-<env>-<app>", ""),
			textField("quota", "quota", "", quotaPH, "GiB/TiB or GB/TB"),
			textField("objects", "max objects", "", objPH, "optional"),
			choiceField("key", "key", "new key", "existing key", "no key"),
			textField("existing", "existing key", "", "key name or id", ""),
			toggleField("read", "read", true),
			toggleField("write", "write", true),
			toggleField("owner", "owner", false),
		},
	}
	f.get("existing").hidden = func(f *form) bool { return f.choice("key") != "existing key" }
	for _, k := range []string{"read", "write", "owner"} {
		f.get(k).hidden = func(f *form) bool { return f.choice("key") == "no key" }
	}
	input := func(f *form) (service.CreateBucketInput, error) {
		in := service.CreateBucketInput{
			Name:  f.val("name"),
			Quota: f.val("quota"),
			Perm:  garage.Perm{Read: f.on("read"), Write: f.on("write"), Owner: f.on("owner")},
		}
		if s := f.val("objects"); s != "" {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || n < 0 {
				return in, fmt.Errorf("max objects must be a whole number")
			}
			in.MaxObjects = n
		}
		switch f.choice("key") {
		case "new key":
			in.NewKey = true
		case "existing key":
			in.Key = f.val("existing")
		}
		return in, nil
	}
	f.check = func(f *form) (errs, warns, info []string) {
		in, err := input(f)
		if err != nil {
			return []string{err.Error()}, nil, nil
		}
		if in.Name == "" {
			return []string{"name is required"}, nil, nil
		}
		for _, it := range m.buckets.items {
			if slices.Contains(it.GlobalAliases, in.Name) {
				errs = append(errs, "a bucket named "+in.Name+" already exists")
			}
		}
		qs, warns, err := m.svc.ValidateBucket(in)
		if err != nil {
			errs = append(errs, err.Error())
		}
		switch {
		case f.choice("key") == "existing key" && in.Key == "":
			errs = append(errs, "enter the existing key's name or id")
		case in.Key != "" && m.keys.items != nil && !m.knownKey(in.Key):
			errs = append(errs, "no key named "+in.Key)
		}
		if f.choice("key") != "no key" && !in.Perm.Read && !in.Perm.Write && !in.Perm.Owner {
			warns = append(warns, "the key gets no permission")
		}
		if f.choice("key") == "no key" {
			warns = append(warns, "without a key nobody can use the bucket")
		}
		if err == nil && qs.MaxSize != nil {
			s := "quota " + size.Format(*qs.MaxSize)
			if qs.MaxObjects != nil {
				s += fmt.Sprintf(", max %d objects", *qs.MaxObjects)
			}
			if in.NewKey {
				s += ", new key " + in.Name + " with " + in.Perm.String()
			} else if in.Key != "" {
				s += ", key " + in.Key + " with " + in.Perm.String()
			}
			info = append(info, s)
		}
		return errs, warns, info
	}
	f.submit = func(f *form) tea.Cmd {
		in, _ := input(f)
		return func() tea.Msg {
			c, cancel := ctx()
			defer cancel()
			res, err := m.svc.CreateBucket(c, in)
			reload := []int{tabBuckets, tabKeys}
			if err != nil {
				if res != nil && res.Bucket != nil {
					err = fmt.Errorf("%w (the bucket exists; finish from the Keys tab)", err)
				}
				return actionMsg{err: err, reload: reload}
			}
			status := "bucket " + in.Name + " created"
			if len(res.Warnings) > 0 {
				status += "; " + strings.Join(res.Warnings, "; ")
			}
			am := actionMsg{status: status, reload: reload}
			if in.NewKey && res.Key != nil {
				am.show = m.secretView(c, res.Key, "Bucket "+in.Name+" created")
			}
			return am
		}
	}
	return f
}

func (m *model) quotaForm(r *bucketRow) *form {
	cur, obj := "", ""
	if r.info != nil {
		if r.info.Quotas.MaxSize != nil {
			cur = strings.ReplaceAll(size.Format(*r.info.Quotas.MaxSize), " ", "")
		}
		if r.info.Quotas.MaxObjects != nil {
			obj = strconv.FormatInt(*r.info.Quotas.MaxObjects, 10)
		}
	}
	f := &form{
		title: "Quota for " + r.name,
		fields: []*field{
			textField("quota", "max size", cur, "e.g. 500GiB", "GiB/TiB or GB/TB"),
			textField("objects", "max objects", obj, "none", "optional"),
		},
	}
	parse := func(f *form) (int64, error) {
		s := f.val("objects")
		if s == "" {
			return 0, nil
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("max objects must be a whole number")
		}
		return n, nil
	}
	f.check = func(f *form) (errs, warns, info []string) {
		n, err := parse(f)
		if err != nil {
			return []string{err.Error()}, nil, nil
		}
		q, err := service.ResolveQuota(m.svc.Cfg.Limits.Quota, f.val("quota"), false, n)
		if err != nil {
			return []string{err.Error()}, nil, nil
		}
		s := "new quota " + size.Format(*q.MaxSize)
		if r.info != nil {
			s += fmt.Sprintf(" (%s used, %d%%)", size.Format(r.info.Bytes), r.info.Bytes*100 / *q.MaxSize)
			if r.info.Bytes > *q.MaxSize {
				warns = append(warns, "the bucket already holds more than this; writes will be refused")
			}
		}
		return nil, warns, []string{s}
	}
	f.submit = func(f *form) tea.Cmd {
		n, _ := parse(f)
		return func() tea.Msg {
			c, cancel := ctx()
			defer cancel()
			_, err := m.svc.SetQuota(c, r.id, f.val("quota"), false, n)
			return actionMsg{status: "quota of " + r.name + " set to " + f.val("quota"), err: wrap("UpdateBucket", err), reload: []int{tabBuckets}}
		}
	}
	return f
}

func (m *model) websiteConfirm(r *bucketRow) overlay {
	on := !r.info.WebsiteAccess
	title, detail, status := "Enable website access on "+r.name,
		"Every object becomes publicly readable on the web endpoint (index document index.html). Garage has no other kind of public bucket.",
		"website access on for "+r.name
	if !on {
		title, detail, status = "Disable website access on "+r.name, "The bucket is no longer served on the web endpoint.", "website access off for "+r.name
	}
	return &yesNo{title: title, detail: detail, run: func() tea.Cmd {
		return func() tea.Msg {
			c, cancel := ctx()
			defer cancel()
			wa := &garage.WebsiteAccessUpdate{Enabled: on}
			if on {
				idx := "index.html"
				wa.IndexDocument = &idx
			}
			_, err := m.svc.C.UpdateBucket(c, r.id, garage.UpdateBucketRequest{WebsiteAccess: wa})
			return actionMsg{status: status, err: wrap("UpdateBucket", err), reload: []int{tabBuckets}}
		}
	}}
}
