package service

import (
	"testing"

	"github.com/monobilisim/garage-manager/internal/config"
)

func TestCheckName(t *testing.T) {
	l := config.NamingLimits{Customers: []string{"telligrup", "did"}, Pattern: `^[a-z0-9][a-z0-9-]{2,62}$`, Enforce: "error"}
	if _, err := CheckName(l, "telligrup-stage-autogong"); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckName(l, "autogong-stage"); err == nil {
		t.Fatal("expected customer prefix error")
	}
	if _, err := CheckName(l, "Telligrup_X"); err == nil {
		t.Fatal("expected pattern error")
	}
	l.Enforce = "warn"
	if w, err := CheckName(l, "autogong-stage"); err != nil || len(w) == 0 {
		t.Fatalf("warn mode: %v %v", w, err)
	}
}

func TestResolveQuota(t *testing.T) {
	l := config.QuotaLimits{Required: true, Min: 1 << 30, Max: 10 << 40}
	q, err := ResolveQuota(l, "500GiB", false, 0)
	if err != nil || *q.MaxSize != 500<<30 {
		t.Fatalf("got %v %v", q, err)
	}
	if _, err := ResolveQuota(l, "", false, 0); err == nil {
		t.Error("expected error without quota and default")
	}
	if _, err := ResolveQuota(l, "", true, 0); err == nil {
		t.Error("expected error for unlimited when required")
	}
	if _, err := ResolveQuota(l, "100MiB", false, 0); err == nil {
		t.Error("expected min error")
	}
	if _, err := ResolveQuota(l, "20TiB", false, 0); err == nil {
		t.Error("expected max error")
	}
	l.Default = 100 << 30
	if q, err := ResolveQuota(l, "", false, 0); err != nil || *q.MaxSize != 100<<30 {
		t.Errorf("default: %v %v", q, err)
	}
}
