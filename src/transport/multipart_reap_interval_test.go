package transport

import (
	"testing"
	"time"
)

func TestMultipartReapIntervalFor(t *testing.T) {
	if got := multipartReapIntervalFor(24 * time.Hour); got != 10*time.Minute {
		t.Fatalf("24h ttl = %v, want 10m cap", got)
	}
	if got := multipartReapIntervalFor(5 * time.Minute); got != 150*time.Second {
		t.Fatalf("5m ttl = %v, want 2m30s", got)
	}
	if got := multipartReapIntervalFor(time.Minute); got != time.Minute {
		t.Fatalf("1m ttl = %v, want 1m floor", got)
	}
	if got := multipartReapIntervalFor(0); got != time.Minute {
		t.Fatalf("0 ttl = %v, want 1m floor", got)
	}
}
