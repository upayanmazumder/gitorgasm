package analytics

import (
	"testing"
	"time"
)

func TestHeatmapStart(t *testing.T) {
	to := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	day := func(y int, m time.Month, d int) *time.Time { v := time.Date(y, m, d, 0, 0, 0, 0, time.UTC); return &v }
	year := to.AddDate(0, 0, -365)
	for _, tc := range []struct {
		name  string
		start *time.Time
		first *time.Time
		want  time.Time
	}{
		{"no start is one year", nil, nil, year},
		{"a week", day(2026, 12, 1), nil, *day(2026, 12, 1)},
		{"a start inside a day uses its UTC date", func() *time.Time { v := time.Date(2026, 11, 8, 17, 30, 0, 0, time.UTC); return &v }(), nil, *day(2026, 11, 8)},
		{"all time starts at the first active day", day(2008, 1, 1), day(2023, 3, 4), *day(2023, 3, 4)},
		{"all time never shrinks below a year", day(2008, 1, 1), day(2026, 10, 1), year},
		{"all time with no activity is a year", day(2008, 1, 1), nil, year},
		{"all time is capped at ten years", day(2008, 1, 1), day(2010, 1, 1), to.AddDate(0, 0, -maxHeatmapDays)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := heatmapStart(tc.start, to, func() (*time.Time, error) { return tc.first, nil })
			if err != nil || !got.Equal(tc.want) {
				t.Fatalf("heatmapStart = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
	if _, err := heatmapStart(&to, to, nil); err == nil {
		t.Fatal("a start at or after the end must be rejected")
	}
}
