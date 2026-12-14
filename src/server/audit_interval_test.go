package server

import (
	"testing"
	"time"
)

func TestAuditPruneIntervalFor(t *testing.T) {
	if got := auditPruneIntervalFor(365); got != 24*time.Hour {
		t.Fatalf("365 days = %v, want 24h cap", got)
	}
	if got := auditPruneIntervalFor(2); got != 24*time.Hour {
		t.Fatalf("2 days = %v, want 24h", got)
	}
	if got := auditPruneIntervalFor(1); got != 12*time.Hour {
		t.Fatalf("1 day = %v, want 12h", got)
	}
	if got := auditPruneIntervalFor(0); got != 10*time.Minute {
		t.Fatalf("0 days = %v, want 10m floor", got)
	}
}
