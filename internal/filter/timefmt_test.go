package filter

import (
	"testing"
	"time"
)

func TestExpandTimeFormat(t *testing.T) {
	ts := time.Date(2024, 3, 15, 14, 30, 5, 0, time.UTC)
	got, err := ExpandTimeFormat("YYYY-MM-DD", ts)
	if err != nil || got != "2024-03-15" {
		t.Fatalf("got %q err=%v", got, err)
	}
	got, err = ExpandTimeFormat("<YYYY-MM-DD>", ts)
	if err != nil || got != "2024-03-15" {
		t.Fatalf("brackets: got %q err=%v", got, err)
	}
	got, err = ExpandTimeFormat("YYYY-MM-DD_HH-mm", ts)
	if err != nil || got != "2024-03-15_14-30" {
		t.Fatalf("time: got %q err=%v", got, err)
	}
	if _, err := ExpandTimeFormat("YYYY/MM", ts); err == nil {
		t.Fatal("expected slash rejection")
	}
}

func TestParseGapDuration(t *testing.T) {
	d, err := parseGapDuration("")
	if err != nil || d != 7*24*time.Hour {
		t.Fatalf("default: %v %v", d, err)
	}
	d, err = parseGapDuration("7d")
	if err != nil || d != 7*24*time.Hour {
		t.Fatalf("7d: %v %v", d, err)
	}
	d, err = parseGapDuration("48h")
	if err != nil || d != 48*time.Hour {
		t.Fatalf("48h: %v %v", d, err)
	}
}
