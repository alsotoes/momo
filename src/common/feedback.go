package common

import (
	"fmt"
	"syscall"
)

// UploadFeedback is the trusted native-client end-to-end outcome of one
// PrimarySplay upload (#1474). It closes the server-side observability gap:
// PrimarySplay fans out from the client, so servers only see one-hop local
// writes, while the client knows cluster-wide success and latency.
type UploadFeedback struct {
	Mode      int   `json:"mode"`
	Success   bool  `json:"success"`
	LatencyNs int64 `json:"latency_ns"`
	Bytes     int64 `json:"bytes"`
	Replicas  int   `json:"replicas"`
	Acked     int   `json:"acked"`
}

// Validate rejects malformed or untrusted feedback before it can affect
// replication-order scores.
func (f UploadFeedback) Validate() error {
	if f.Mode != ReplicationPrimarySplay {
		return fmt.Errorf("upload feedback only supports PrimarySplay, got mode %d: %w", f.Mode, syscall.EINVAL)
	}
	if f.LatencyNs <= 0 {
		return fmt.Errorf("upload feedback latency must be positive: %w", syscall.EINVAL)
	}
	if f.Bytes < 0 {
		return fmt.Errorf("upload feedback bytes must be non-negative: %w", syscall.EINVAL)
	}
	if f.Replicas < 1 {
		return fmt.Errorf("upload feedback replicas must be at least 1: %w", syscall.EINVAL)
	}
	if f.Acked < 0 || f.Acked > f.Replicas {
		return fmt.Errorf("upload feedback acked %d outside [0,%d]: %w", f.Acked, f.Replicas, syscall.EINVAL)
	}
	if f.Success != (f.Acked == f.Replicas) {
		return fmt.Errorf("upload feedback success must equal acked==replicas: %w", syscall.EINVAL)
	}
	return nil
}
