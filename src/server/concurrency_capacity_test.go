package server

import (
	"testing"

	"github.com/alsotoes/momo/src/common"
	"go.uber.org/goleak"
)

func TestDerivedPerConnRAMBytes(t *testing.T) {
	got := derivedPerConnRAMBytes()
	want := int64(64+64+128+32+128) * 1024 * 4
	if got != want {
		t.Fatalf("derived estimate = %d, want %d", got, want)
	}
	if got < MinDerivedPerConnRAMBytes || got > MaxDerivedPerConnRAMBytes {
		t.Fatalf("derived estimate %d outside bounds [%d, %d]", got, MinDerivedPerConnRAMBytes, MaxDerivedPerConnRAMBytes)
	}
}

func TestSizeConnectionCapacityFixedMatchesHistorical(t *testing.T) {
	info := sizeConnectionCapacity("fixed", capacityHostInputs{FDLimit: 4096, UsableRAMBytes: 8 << 30}, 1000)
	if info.FDCeiling != 1024 || info.RAMCeiling != 2048 || info.Capacity != 1024 {
		t.Fatalf("fixed capacity = %+v, want fd=1024 ram=2048 cap=1024", info)
	}
	if info.BindingConstraint != "fd" || info.EstimatedPerConnRAMBytes != EstimatedPerConnRAMBytes {
		t.Fatalf("fixed basis = %+v", info)
	}
	if info.MinClamp != MinConcurrentConnections || info.MaxClamp != MaxConcurrentConnections {
		t.Fatalf("clamps = %d/%d", info.MinClamp, info.MaxClamp)
	}
	if info.ReplicationLimit != 1000 {
		t.Fatalf("replication limit = %d, want 1000", info.ReplicationLimit)
	}
	// Legacy formula equality for an arbitrary input.
	fd, ram := 65536, int64(1<<30)
	want := fd / 4
	if r := int(ram / EstimatedPerConnRAMBytes); r < want {
		want = r
	}
	if want > MaxConcurrentConnections {
		want = MaxConcurrentConnections
	}
	if infoHigh := sizeConnectionCapacity("fixed", capacityHostInputs{FDLimit: fd, UsableRAMBytes: ram}, 1000); infoHigh.Capacity != want {
		t.Fatalf("fixed capacity = %d, want historical %d", infoHigh.Capacity, want)
	}
}

func TestSizeConnectionCapacityClamps(t *testing.T) {
	high := sizeConnectionCapacity("fixed", capacityHostInputs{FDLimit: 1 << 20, UsableRAMBytes: 1 << 40}, 1000)
	if high.Capacity != MaxConcurrentConnections || high.BindingConstraint != "max_clamp" {
		t.Fatalf("max clamp = %+v", high)
	}
	low := sizeConnectionCapacity("fixed", capacityHostInputs{FDLimit: 1, UsableRAMBytes: 1}, 1000)
	if low.Capacity != MinConcurrentConnections || low.BindingConstraint != "min_clamp" {
		t.Fatalf("min clamp = %+v", low)
	}
}

func TestSizeConnectionCapacityDerivedUsesBuffersAndRAM(t *testing.T) {
	inputs := capacityHostInputs{FDLimit: 65536, UsableRAMBytes: 8 << 30}
	derived := sizeConnectionCapacity("derived", inputs, 1000)
	fixed := sizeConnectionCapacity("fixed", inputs, 1000)
	if derived.EstimatedPerConnRAMBytes != derivedPerConnRAMBytes() {
		t.Fatalf("derived estimate = %d", derived.EstimatedPerConnRAMBytes)
	}
	if derived.RAMCeiling <= fixed.RAMCeiling {
		t.Fatalf("derived ram ceiling %d should exceed fixed %d", derived.RAMCeiling, fixed.RAMCeiling)
	}
	if derived.Capacity > MaxConcurrentConnections {
		t.Fatalf("capacity above max clamp: %d", derived.Capacity)
	}
	// FD ceiling is 16384 but the derived RAM ceiling binds first.
	if derived.BindingConstraint != "ram" {
		t.Fatalf("binding constraint = %q, want ram", derived.BindingConstraint)
	}
	// Large RAM and FD push both ceilings above the 10k upper clamp.
	huge := sizeConnectionCapacity("derived", capacityHostInputs{FDLimit: 1 << 20, UsableRAMBytes: 64 << 30}, 1000)
	if huge.BindingConstraint != "max_clamp" || huge.Capacity != MaxConcurrentConnections {
		t.Fatalf("derived max clamp = %+v", huge)
	}

	// With a small FD limit, FD binds.
	smallFD := sizeConnectionCapacity("derived", capacityHostInputs{FDLimit: 4096, UsableRAMBytes: 8 << 30}, 1000)
	if smallFD.BindingConstraint != "fd" || smallFD.Capacity != 1024 {
		t.Fatalf("fd-bound derived = %+v", smallFD)
	}
	// With tiny RAM, RAM binds.
	smallRAM := sizeConnectionCapacity("derived", capacityHostInputs{FDLimit: 65536, UsableRAMBytes: 100 << 20}, 1000)
	if smallRAM.BindingConstraint != "ram" || smallRAM.RAMCeiling >= smallRAM.FDCeiling {
		t.Fatalf("ram-bound derived = %+v", smallRAM)
	}
}

func TestControllerCapacitySnapshotLive(t *testing.T) {
	defer goleak.VerifyNone(t)
	ctrl := newControllerWithCapacityInfo(sizeConnectionCapacity("fixed", capacityHostInputs{FDLimit: 4096, UsableRAMBytes: 8 << 30}, 1000))
	if !ctrl.AcquireSlot(t.Context()) {
		t.Fatal("acquire failed")
	}
	snap := ctrl.CapacitySnapshot()
	if snap.Active != 1 || snap.CurrentLimit != snap.Capacity || snap.Capacity != 1024 {
		t.Fatalf("snapshot = %+v", snap)
	}
	ctrl.UpdateMetrics(95, 95)
	snap = ctrl.CapacitySnapshot()
	wantLimit := snap.Capacity * DefaultHomeostasisThresholds().CriticalLimit / 100
	if wantLimit < MinConcurrentConnections {
		wantLimit = MinConcurrentConnections
	}
	if snap.CurrentLimit != wantLimit {
		t.Fatalf("shed limit = %d, want %d", snap.CurrentLimit, wantLimit)
	}
	ctrl.ReleaseSlot()
}

func TestNewAdaptiveConcurrencyControllerFromConfig(t *testing.T) {
	cfg := common.Configuration{Server: common.ConfigurationServer{
		ConnectionCapacityModel:  "derived",
		MaxConcurrentConnections: 777,
	}}
	ctrl := NewAdaptiveConcurrencyControllerFromConfig(cfg)
	reporter, ok := ctrl.(interface{ CapacitySnapshot() ConnectionCapacityInfo })
	if !ok {
		t.Fatal("controller must expose CapacitySnapshot")
	}
	snap := reporter.CapacitySnapshot()
	if snap.Model != "derived" || snap.ReplicationLimit != 777 {
		t.Fatalf("snapshot = %+v", snap)
	}
	if snap.Capacity < MinConcurrentConnections || snap.Capacity > MaxConcurrentConnections {
		t.Fatalf("capacity out of bounds: %d", snap.Capacity)
	}
}
