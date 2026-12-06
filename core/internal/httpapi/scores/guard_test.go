package scores

import (
	"testing"
	"time"
)

func TestScoreGuardChargesUserAndInstallation(t *testing.T) {
	now := time.Unix(1_000, 0)
	g := NewScoreGuard(func() time.Time { return now })
	var first *scoreCharge
	for i := range scoreRunUserLimit {
		c, _, ok := g.allow(10, 7)
		if !ok {
			t.Fatalf("call %d refused", i+1)
		}
		if i == 0 {
			first = c
		}
	}
	_, wait, ok := g.allow(10, 7)
	if ok || wait <= 0 || wait > scoreRunWindow {
		t.Fatalf("seventh call = %v, %v; want a refusal that waits inside the window", wait, ok)
	}
	// User 7 spent 6 of the 12 installation charges; user 8 gets the other 6, then the installation refuses.
	for i := range scoreRunInstallationLimit - scoreRunUserLimit {
		if _, _, ok := g.allow(10, 8); !ok {
			t.Fatalf("other user call %d refused", i+1)
		}
	}
	if _, _, ok := g.allow(10, 9); ok {
		t.Fatal("installation allowance was not enforced across users")
	}
	if _, _, ok := g.allow(11, 9); !ok {
		t.Fatal("a refused installation charge kept the user's charge, or another installation was affected")
	}
	g.refund(first)
	if _, _, ok := g.allow(10, 7); !ok {
		t.Fatal("refund did not return the charge")
	}
	now = now.Add(scoreRunWindow)
	if _, _, ok := g.allow(10, 7); !ok {
		t.Fatal("allowance did not slide after the window")
	}
}

// An early request that fails after later requests started must return its own charge.
// Returning the newest charge instead would let seven calculations run inside one window.
func TestScoreGuardRefundsTheExactReservation(t *testing.T) {
	now := time.Unix(1_000, 0)
	g := NewScoreGuard(func() time.Time { return now })
	early, _, ok := g.allow(10, 7)
	if !ok {
		t.Fatal("first call refused")
	}
	for i := 1; i < scoreRunUserLimit; i++ {
		now = now.Add(time.Second)
		if _, _, ok := g.allow(10, 7); !ok {
			t.Fatalf("call %d refused", i+1)
		}
	}
	g.refund(early)
	// At the early timestamp's expiry, the five later calculations are still inside the window.
	// Only one more may start. Returning the newest charge instead would admit two.
	now = now.Add(scoreRunWindow - 5*time.Second)
	if _, _, ok := g.allow(10, 7); !ok {
		t.Fatal("the refunded slot was not free")
	}
	if _, _, ok := g.allow(10, 7); ok {
		t.Fatal("seven calculations started inside one window: a later charge was refunded instead of the early one")
	}
}
