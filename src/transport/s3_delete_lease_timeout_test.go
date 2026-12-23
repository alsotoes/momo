package transport

import (
	"testing"
	"time"
)

// capturingLease records the timeout each acquire passed (#1636).
type capturingLease struct {
	acquired []time.Duration
	err      error
}

func (l *capturingLease) AcquireLease(_ string, timeout time.Duration) error {
	l.acquired = append(l.acquired, timeout)
	return l.err
}

func (l *capturingLease) ReleaseLease(string) error { return nil }

// TestAcquireDeleteLeaseUsesConfiguredTimeout pins #1636: the S3 delete lease
// consumes the configured duration instead of the hardcoded 10s.
func TestAcquireDeleteLeaseUsesConfiguredTimeout(t *testing.T) {
	comm := NewS3Communicator(&replayS3Conn{})
	la := &capturingLease{}
	comm.SetLeaseAcquirer(la)

	// Default when unset.
	release, err := comm.acquireDeleteLease("k")
	if err != nil || release == nil {
		t.Fatalf("default acquire: %v", err)
	}
	if got := la.acquired[0]; got != 10*time.Second {
		t.Fatalf("default duration = %v, want 10s", got)
	}

	// Configured value applies; non-positive setters keep the previous value.
	comm.SetDeleteLeaseTimeout(45 * time.Second)
	if _, err := comm.acquireDeleteLease("k"); err != nil {
		t.Fatalf("configured acquire: %v", err)
	}
	if got := la.acquired[1]; got != 45*time.Second {
		t.Fatalf("configured duration = %v, want 45s", got)
	}
	comm.SetDeleteLeaseTimeout(0)
	if _, err := comm.acquireDeleteLease("k"); err != nil {
		t.Fatalf("zero-set acquire: %v", err)
	}
	if got := la.acquired[2]; got != 45*time.Second {
		t.Fatalf("zero-set duration = %v, want previous 45s", got)
	}

	// A failing acquirer propagates the error with no release func.
	failing := &capturingLease{err: errLeaseTestLocked}
	comm.SetLeaseAcquirer(failing)
	release, err = comm.acquireDeleteLease("k")
	if err == nil || release != nil {
		t.Fatalf("failing acquire must return error, got err=%v", err)
	}

	// No acquirer wired: delete proceeds without a lease (nil release, no error).
	comm.SetLeaseAcquirer(nil)
	release, err = comm.acquireDeleteLease("k")
	if err != nil || release != nil {
		t.Fatalf("nil acquirer must be a no-op, got err=%v", err)
	}
}

var errLeaseTestLocked = &leaseTestError{}

type leaseTestError struct{}

func (*leaseTestError) Error() string { return "lease locked" }
