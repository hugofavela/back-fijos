package firebaseaccess

import (
	"errors"
	"testing"
)

func TestDailyLimit(t *testing.T) {
	const today = "2026-12-13"
	c, err := (counter{Day: today, Count: 29}).next(today, 30)
	if err != nil || c.Count != 30 {
		t.Fatalf("last allowed scan: %+v, %v", c, err)
	}
	if _, err = c.next(today, 30); !errors.Is(err, errDailyLimit) {
		t.Fatal("expected limit after 30 scans")
	}
	c, err = c.next("2026-12-14", 30)
	if err != nil || c.Day != "2026-12-14" || c.Count != 1 {
		t.Fatalf("new UTC day: %+v, %v", c, err)
	}
}
