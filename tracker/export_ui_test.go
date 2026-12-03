package main

import (
	"testing"
	"time"
)

func TestFormatExportSize(t *testing.T) {
	for bytes, want := range map[int]string{
		384: "384 B", 32_000: "32kb", 32_149: "32.1kb", 999_999: "1mb", 5_280_000: "5.3mb",
	} {
		if got := formatExportSize(bytes); got != want {
			t.Errorf("formatExportSize(%d) = %q; want %q", bytes, got, want)
		}
	}
}

func TestPreviewTimeLabel(t *testing.T) {
	for _, tt := range []struct {
		position, duration time.Duration
		want               string
	}{
		{0, 0, "Preview: 0:00 / —"},
		{12 * time.Second, 90 * time.Second, "Preview: 0:12 / 1:30"},
		{200 * time.Millisecond, 600 * time.Millisecond, "Preview: 0:00.2 / 0:00.6"},
	} {
		if got := previewTimeLabel(tt.position, tt.duration); got != tt.want {
			t.Errorf("previewTimeLabel(%v, %v) = %q; want %q", tt.position, tt.duration, got, tt.want)
		}
	}
}
