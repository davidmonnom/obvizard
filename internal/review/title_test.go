package review

import "testing"

func TestCleanTitleRemovesEmojiAndSeverityPrefix(t *testing.T) {
	cases := map[string]string{
		"🟠 HIGH — Reconciling a cash movement":     "Reconciling a cash movement",
		"🟡 MEDIUM — Closing corrections appear":    "Closing corrections appear",
		"⚫ TEST — Cash calculations lack coverage": "Cash calculations lack coverage",
		"[High]: Missing access check":             "Missing access check",
		"⚠️ Regression - totals are wrong":         "totals are wrong",
		"High precision rounding breaks totals":    "High precision rounding breaks totals",
		"Test fixtures leak between runs":          "Test fixtures leak between runs",
		"HIGH —":                                   "HIGH —",
		"  Plain title  ":                          "Plain title",
	}
	for in, want := range cases {
		if got := cleanTitle(in); got != want {
			t.Errorf("cleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
}
