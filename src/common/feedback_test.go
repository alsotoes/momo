package common

import (
	"errors"
	"syscall"
	"testing"
)

func TestUploadFeedbackValidate(t *testing.T) {
	valid := UploadFeedback{Mode: ReplicationPrimarySplay, Success: true, LatencyNs: 1000, Bytes: 64, Replicas: 3, Acked: 3}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid feedback rejected: %v", err)
	}
	partial := UploadFeedback{Mode: ReplicationPrimarySplay, Success: false, LatencyNs: 1000, Bytes: 64, Replicas: 3, Acked: 2}
	if err := partial.Validate(); err != nil {
		t.Fatalf("partial failure should validate: %v", err)
	}
	cases := []UploadFeedback{
		{Mode: ReplicationChain, Success: true, LatencyNs: 1, Replicas: 1, Acked: 1},
		{Mode: ReplicationPrimarySplay, Success: true, LatencyNs: 0, Replicas: 1, Acked: 1},
		{Mode: ReplicationPrimarySplay, Success: true, LatencyNs: 1, Bytes: -1, Replicas: 1, Acked: 1},
		{Mode: ReplicationPrimarySplay, Success: true, LatencyNs: 1, Replicas: 0, Acked: 0},
		{Mode: ReplicationPrimarySplay, Success: true, LatencyNs: 1, Replicas: 2, Acked: 3},
		{Mode: ReplicationPrimarySplay, Success: true, LatencyNs: 1, Replicas: 2, Acked: 1},
		{Mode: ReplicationPrimarySplay, Success: false, LatencyNs: 1, Replicas: 2, Acked: 2},
	}
	for i, fb := range cases {
		if err := fb.Validate(); !errors.Is(err, syscall.EINVAL) {
			t.Fatalf("case %d expected EINVAL, got %v", i, err)
		}
	}
}
