package format

import (
	"strings"
	"testing"
	"time"

	"github.com/vinialx/vloggo-go/v3/internal/record"
)

func TestDatesUseTheTimezoneAndISODateIsUTC(t *testing.T) {
	service := New("api", "Pacific/Auckland")
	date := time.Date(2026, time.January, 1, 12, 0, 0, 123000000, time.UTC)
	if service.Day(date) != "2026-01-02" || service.Date(date) != "02/01/2026 01:00:00.123" {
		t.Fatalf("time zone format: day=%s date=%s", service.Day(date), service.Date(date))
	}
	if ISODate(date) != "2026-01-01T12:00:00.123Z" {
		t.Fatalf("ISO date is not UTC milliseconds: %s", ISODate(date))
	}
	if got := service.SegmentFilename("txt", date, 2); got != "log-2026-01-02.002.txt" {
		t.Fatalf("segment name = %s", got)
	}
}

func TestLineEscapesControlCharacters(t *testing.T) {
	line := New("api", "UTC").Line(record.Entry{
		EventID: "0123456789abcdef", Client: "api]", Level: record.LevelInfo, Timestamp: "2026-01-01T00:00:00.000Z",
		Code: "CODE", Message: "first\nsecond", Data: map[string]any{"note": "a\rb"},
	})
	if strings.Count(line, "\n") != 1 || !strings.HasPrefix(line, `[api\]] [01/01/2026 00:00:00.000] [evt-01234567] [INFO ] [CODE] : first\nsecond > note=a\rb`) {
		t.Fatalf("unsafe line: %q", line)
	}
}
