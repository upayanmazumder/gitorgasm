package admission

import (
	"strconv"
	"testing"
	"time"
)

func TestWindowLimiterDropsExpiredKeysWithoutScanningEachRequest(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewWindowLimiter(1, time.Minute, func() time.Time { return now })
	for i := range 1000 {
		l.Allow(strconv.Itoa(i))
	}
	now = now.Add(30 * time.Second)
	l.Allow("late")
	if len(l.events) != 1001 {
		t.Fatalf("keys = %d, want no sweep inside the window", len(l.events))
	}
	now = now.Add(time.Minute)
	if ok, _ := l.Allow("0"); !ok {
		t.Fatal("expired key still limited")
	}
	if len(l.events) != 1 {
		t.Fatalf("keys = %d after a window, want 1", len(l.events))
	}
}

func TestWindowLimiterRefundDeletesEmptyKeyAndCapsKeys(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewWindowLimiter(2, time.Minute, func() time.Time { return now })
	at, ok, _ := l.Reserve("a")
	if !ok {
		t.Fatal("reserve failed")
	}
	l.RefundAt("a", at)
	if len(l.events) != 0 {
		t.Fatalf("keys after RefundAt = %d, want 0", len(l.events))
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("allow failed")
	}
	l.Refund("b")
	if len(l.events) != 0 {
		t.Fatalf("keys after Refund = %d, want 0", len(l.events))
	}
	for i := range maxWindowKeys {
		if ok, _ := l.Allow(strconv.Itoa(i)); !ok {
			t.Fatalf("key %d rejected below cap", i)
		}
	}
	if ok, wait := l.Allow("overflow"); ok || wait != time.Minute {
		t.Fatalf("overflow = %v wait=%v, want false and window", ok, wait)
	}
}
