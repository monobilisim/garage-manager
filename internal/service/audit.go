package service

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/monobilisim/garage-manager/internal/size"
)

type Severity int

const (
	Info Severity = iota
	Warn
	Crit
)

func (s Severity) String() string { return [...]string{"info", "warn", "crit"}[s] }

func (s Severity) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

type Finding struct {
	Severity Severity `json:"severity"`
	Kind     string   `json:"kind"`
	Target   string   `json:"target"`
	Message  string   `json:"message"`
}

// Audit checks buckets, keys, admin tokens and the cluster against the limits. It only reads.
func (s *Service) Audit(ctx context.Context) ([]Finding, error) {
	var out []Finding
	add := func(sev Severity, kind, target, format string, a ...any) {
		out = append(out, Finding{sev, kind, target, fmt.Sprintf(format, a...)})
	}
	w := s.Cfg.Limits.Warnings

	buckets, err := s.C.ListBucketsInfo(ctx)
	if err != nil {
		return nil, err
	}
	for i := range buckets {
		b := &buckets[i]
		name := b.Name()
		pct := UsagePercent(b)
		switch {
		case pct < 0:
			add(Crit, "bucket", name, "no size quota (%s used)", size.Format(b.Bytes))
		case pct >= w.UsageCritPercent:
			add(Crit, "bucket", name, "%d%% of quota used", pct)
		case pct >= w.UsageWarnPercent:
			add(Warn, "bucket", name, "%d%% of quota used", pct)
		}
		if b.Quotas.MaxSize != nil && s.Cfg.Limits.Quota.Max > 0 && *b.Quotas.MaxSize > int64(s.Cfg.Limits.Quota.Max) {
			add(Warn, "bucket", name, "quota %s is above the configured maximum %s", size.Format(*b.Quotas.MaxSize), size.Format(int64(s.Cfg.Limits.Quota.Max)))
		}
		if len(b.Keys) == 0 {
			add(Warn, "bucket", name, "no key has access")
		}
		if len(b.GlobalAliases) == 0 {
			add(Warn, "bucket", name, "no global alias")
		} else if warns, err := CheckName(s.Cfg.Limits.Naming, name); err != nil {
			add(Warn, "bucket", name, "%v", err)
		} else {
			for _, m := range warns {
				add(Warn, "bucket", name, "%s", m)
			}
		}
		if w.UnfinishedUpload > 0 && b.UnfinishedMultipartUploadBytes > int64(w.UnfinishedUpload) {
			add(Warn, "bucket", name, "%s in unfinished multipart uploads", size.Format(b.UnfinishedMultipartUploadBytes))
		}
		if b.WebsiteAccess {
			add(Info, "bucket", name, "website access enabled (public read on the web endpoint)")
		}
	}

	keys, err := s.C.ListKeys(ctx)
	if err != nil {
		return nil, err
	}
	soon := time.Now().AddDate(0, 0, w.KeyExpiryDays)
	for _, k := range keys {
		label := k.Name + " (" + k.ID + ")"
		switch {
		case k.Expired:
			add(Warn, "key", label, "expired")
		case k.Expiration != nil && k.Expiration.Before(soon):
			add(Warn, "key", label, "expires %s", k.Expiration.Format("2006-01-02"))
		}
		info, err := s.C.GetKey(ctx, k.ID, false)
		if err != nil {
			return nil, err
		}
		if info.Permissions.CreateBucket {
			add(Crit, "key", label, "can create buckets (bypasses quota rules)")
		}
		if len(info.Buckets) == 0 {
			add(Warn, "key", label, "has no bucket")
		}
	}

	if tokens, err := s.C.ListAdminTokens(ctx); err == nil {
		current, _ := s.C.CurrentAdminToken(ctx)
		for _, t := range tokens {
			switch {
			case t.Expired:
				add(Crit, "token", t.Name, "expired")
			case t.Expiration != nil && t.Expiration.Before(soon):
				add(Warn, "token", t.Name, "expires %s", t.Expiration.Format("2006-01-02"))
			}
			if current != nil && t.Name == current.Name && ptrEq(t.ID, current.ID) {
				continue
			}
			if slices.ContainsFunc(t.Scope, func(sc string) bool {
				return sc == "*" || sc == "CreateAdminToken" || sc == "UpdateAdminToken"
			}) {
				add(Crit, "token", t.Name, "full admin scope")
			}
			if t.Expiration == nil {
				add(Info, "token", t.Name, "never expires")
			}
		}
	}

	if err := s.auditCluster(ctx, add); err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(a, b Finding) int { return int(b.Severity) - int(a.Severity) })
	return out, nil
}

func (s *Service) auditCluster(ctx context.Context, add func(Severity, string, string, string, ...any)) error {
	h, err := s.C.ClusterHealth(ctx)
	if err != nil {
		return err
	}
	if h.Status != "healthy" {
		add(Crit, "cluster", "health", "%s: %d/%d storage nodes up, %d/%d partitions with quorum",
			h.Status, h.StorageNodesUp, h.StorageNodes, h.PartitionsQuorum, h.Partitions)
	}
	st, err := s.C.ClusterStatus(ctx)
	if err != nil {
		return err
	}
	for _, n := range st.Nodes {
		name := n.ID[:16]
		if n.Hostname != nil {
			name = *n.Hostname
		}
		switch {
		case !n.IsUp:
			add(Crit, "node", name, "down")
		case n.Role == nil && !n.Draining:
			add(Warn, "node", name, "connected but has no role in the layout")
		}
		if n.Role != nil && n.DataPartition != nil && n.DataPartition.Total > 0 && n.DataPartition.Available*100/n.DataPartition.Total < 15 {
			add(Warn, "node", name, "data disk %d%% free", n.DataPartition.Available*100/n.DataPartition.Total)
		}
		if n.ResyncQueueLen != nil && *n.ResyncQueueLen > 100000 {
			add(Warn, "node", name, "resync queue %d blocks", *n.ResyncQueueLen)
		}
	}
	if l, err := s.C.ClusterLayout(ctx); err == nil && len(l.StagedRoleChanges) > 0 {
		add(Warn, "cluster", "layout", "staged role changes not applied: %d", len(l.StagedRoleChanges))
	}
	if errs, err := s.C.BlockErrors(ctx); err == nil {
		for node, list := range errs {
			if len(list) > 0 {
				add(Warn, "node", node[:min(16, len(node))], "%d block errors", len(list))
			}
		}
	}
	return nil
}

// ExitCode maps findings to 0 (clean or info), 1 (warn) or 2 (crit).
func ExitCode(f []Finding) int {
	code := 0
	for _, x := range f {
		code = max(code, int(x.Severity))
	}
	return code
}

func ptrEq(a, b *string) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}
