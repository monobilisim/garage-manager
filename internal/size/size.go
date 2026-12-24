// Package size parses and formats byte sizes such as "500GiB" or "1T".
package size

import (
	"fmt"
	"strconv"
	"strings"
)

var units = map[string]int64{
	"":    1,
	"B":   1,
	"K":   1 << 10,
	"KI":  1 << 10,
	"KIB": 1 << 10,
	"M":   1 << 20,
	"MI":  1 << 20,
	"MIB": 1 << 20,
	"G":   1 << 30,
	"GI":  1 << 30,
	"GIB": 1 << 30,
	"T":   1 << 40,
	"TI":  1 << 40,
	"TIB": 1 << 40,
	"P":   1 << 50,
	"PI":  1 << 50,
	"PIB": 1 << 50,
	"KB":  1e3,
	"MB":  1e6,
	"GB":  1e9,
	"TB":  1e12,
	"PB":  1e15,
}

// Parse reads a size. Bare letters (K, M, G, T, P) are binary units; KB, MB... are decimal.
func Parse(s string) (int64, error) {
	s = strings.TrimSpace(s)
	i := 0
	for i < len(s) && (s[i] >= '0' && s[i] <= '9' || s[i] == '.') {
		i++
	}
	if i == 0 {
		return 0, fmt.Errorf("invalid size %q", s)
	}
	n, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return 0, fmt.Errorf("invalid size %q", s)
	}
	mult, ok := units[strings.ToUpper(strings.TrimSpace(s[i:]))]
	if !ok {
		return 0, fmt.Errorf("invalid size unit in %q", s)
	}
	return int64(n * float64(mult)), nil
}

// Format prints a size in binary units, e.g. "1.5 TiB".
func Format(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit && exp < 4; n /= unit {
		div *= unit
		exp++
	}
	v := float64(b) / float64(div)
	suffix := []string{"KiB", "MiB", "GiB", "TiB", "PiB"}[exp]
	if v == float64(int64(v)) {
		return fmt.Sprintf("%d %s", int64(v), suffix)
	}
	return fmt.Sprintf("%.1f %s", v, suffix)
}

// Value is a size that reads from and writes to YAML as a human string.
type Value int64

func (v Value) MarshalYAML() (any, error) {
	if v == 0 {
		return "", nil
	}
	return strings.ReplaceAll(Format(int64(v)), " ", ""), nil
}

func (v *Value) UnmarshalYAML(unmarshal func(any) error) error {
	var s string
	if err := unmarshal(&s); err != nil {
		return err
	}
	if s == "" {
		*v = 0
		return nil
	}
	n, err := Parse(s)
	*v = Value(n)
	return err
}
