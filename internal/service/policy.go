package service

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/monobilisim/garage-manager/internal/config"
	"github.com/monobilisim/garage-manager/internal/garage"
	"github.com/monobilisim/garage-manager/internal/size"
)

// CheckName applies the naming limits. With enforce "warn" problems come back as warnings.
func CheckName(l config.NamingLimits, name string) (warnings []string, err error) {
	var problems []string
	if l.Pattern != "" {
		re, err := regexp.Compile(l.Pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid naming.pattern: %w", err)
		}
		if !re.MatchString(name) {
			problems = append(problems, fmt.Sprintf("name %q does not match %s", name, l.Pattern))
		}
	}
	if len(l.Customers) > 0 && CustomerOf(l, name) == "" {
		problems = append(problems, fmt.Sprintf("name %q must start with a customer identifier (%s-...)", name, strings.Join(l.Customers, "-, ")))
	}
	if len(problems) == 0 {
		return nil, nil
	}
	if l.Enforce == "warn" {
		return problems, nil
	}
	return nil, fmt.Errorf("%s", strings.Join(problems, "; "))
}

// CustomerOf returns the customer identifier the name starts with, or "".
func CustomerOf(l config.NamingLimits, name string) string {
	for _, c := range l.Customers {
		if strings.HasPrefix(name, c+"-") {
			return c
		}
	}
	return ""
}

// ResolveQuota turns user input into Garage quotas, applying default, min and max.
// An empty input uses the default; unlimited must be asked for explicitly.
func ResolveQuota(l config.QuotaLimits, input string, unlimited bool, maxObjects int64) (garage.Quotas, error) {
	var q garage.Quotas
	if maxObjects == 0 && l.MaxObjects > 0 {
		maxObjects = l.MaxObjects
	}
	if maxObjects > 0 {
		q.MaxObjects = &maxObjects
	}
	if unlimited {
		if l.Required {
			return q, fmt.Errorf("a size quota is required by limits.quota.required")
		}
		return q, nil
	}
	var n int64
	switch {
	case input != "":
		v, err := size.Parse(input)
		if err != nil {
			return q, err
		}
		n = v
	case l.Default > 0:
		n = int64(l.Default)
	default:
		return q, fmt.Errorf("quota is required (e.g. --quota 500GiB)")
	}
	if l.Min > 0 && n < int64(l.Min) {
		return q, fmt.Errorf("quota %s is below the minimum %s", size.Format(n), size.Format(int64(l.Min)))
	}
	if l.Max > 0 && n > int64(l.Max) {
		return q, fmt.Errorf("quota %s is above the maximum %s", size.Format(n), size.Format(int64(l.Max)))
	}
	q.MaxSize = &n
	return q, nil
}

// UsagePercent returns used/quota in percent, or -1 when there is no size quota.
func UsagePercent(b *garage.Bucket) int {
	if b.Quotas.MaxSize == nil || *b.Quotas.MaxSize == 0 {
		return -1
	}
	return int(b.Bytes * 100 / *b.Quotas.MaxSize)
}
