package ui

import "testing"

func TestShortDuration(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"24h0m0s": "24h", "12h0m0s": "12h", "1m0s": "1m", "1h30m0s": "1h30m",
		"1m30s": "1m30s", "45s": "45s", "0s": "0s", "soon": "soon",
		"48h0m0s": "2 days", "720h0m0s": "30 days", "2160h0m0s": "90 days", "9600h0m0s": "400 days",
		"50h0m0s": "50h",
	} {
		if got := shortDuration(in); got != want {
			t.Errorf("shortDuration(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatBytes(t *testing.T) {
	t.Parallel()
	for in, want := range map[int64]string{
		16 << 20:  "16 MiB",
		1 << 20:   "1 MiB",
		512 << 10: "512 KiB",
		1000:      "1000 bytes",
		1:         "1 byte",
		0:         "0 bytes",
	} {
		if got := formatBytes(in); got != want {
			t.Errorf("formatBytes(%d) = %q, want %q", in, got, want)
		}
	}
}
