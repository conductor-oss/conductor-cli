package foundry

import (
	"net/http"
	"testing"
	"time"
)

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 10, 12, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		value string
		want  time.Time
	}{
		{"2", now.Add(2 * time.Second)}, {"0", now}, {" 2 ", now.Add(2 * time.Second)},
		{now.Add(time.Minute).Format(http.TimeFormat), now.Add(time.Minute)},
		{now.Add(-time.Minute).Format(http.TimeFormat), now},
		{"", time.Time{}}, {"invalid", time.Time{}}, {"-1", time.Time{}},
		{"1.5", time.Time{}}, {"18446744073709551615", time.Time{}},
	} {
		t.Run(tc.value, func(t *testing.T) {
			if got := parseRetryAfter(tc.value, now); !got.Equal(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
