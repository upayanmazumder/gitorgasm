package scores

import (
	"testing"
	"time"
)

func TestScoreGuardChargesUserAndInstallation(t *testing.T) {
	now := time.Unix(1_000, 0)
	g := NewScoreGuard(func() time.Time { return now })
	for i := range scoreRunUserLimit {
		if _, ok := g.allow(10, 7); !ok {
			t.Fatalf("call %d refused", i+1)
		}
	}
	wait, ok := g.allow(10, 7)
	if ok || wait <= 0 || wait > scoreRunWindow {
		t.Fatalf("seventh call = %v, %v; want a refusal that waits inside the window", wait, ok)
	}
	// User 7 spent 6 of the 12 installation charges; user 8 gets the other 6, then the installation refuses.
	for i := range scoreRunInstallationLimit - scoreRunUserLimit {
		if _, ok := g.allow(10, 8); !ok {
			t.Fatalf("other user call %d refused", i+1)
		}
	}
	if _, ok := g.allow(10, 9); ok {
		t.Fatal("installation allowance was not enforced across users")
	}
	if _, ok := g.allow(11, 9); !ok {
		t.Fatal("a refused installation charge kept the user's charge, or another installation was affected")
	}
	g.refund(10, 7)
	if _, ok := g.allow(10, 7); !ok {
		t.Fatal("refund did not return the charge")
	}
	now = now.Add(scoreRunWindow)
	if _, ok := g.allow(10, 7); !ok {
		t.Fatal("allowance did not slide after the window")
	}
}
