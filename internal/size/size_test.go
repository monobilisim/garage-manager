package size

import "testing"

func TestParse(t *testing.T) {
	cases := map[string]int64{"1T": 1 << 40, "500GiB": 500 << 30, "1.5TiB": 3 << 39, "10GB": 10e9, "1024": 1024}
	for in, want := range cases {
		got, err := Parse(in)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := Parse("12XB"); err == nil {
		t.Error("expected error for bad unit")
	}
}

func TestFormat(t *testing.T) {
	if got := Format(1 << 40); got != "1 TiB" {
		t.Errorf("got %q", got)
	}
	if got := Format(3 << 39); got != "1.5 TiB" {
		t.Errorf("got %q", got)
	}
}
