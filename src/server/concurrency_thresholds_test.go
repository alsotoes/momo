package server

import "testing"

func TestHomeostasisThresholdsDefaults(t *testing.T) {
	if DefaultHomeostasisThresholds() != (HomeostasisThresholds{ModerateWater: 80, CriticalWater: 90, ModerateLimit: 50, CriticalLimit: 25}) {
		t.Fatalf("defaults = %+v", DefaultHomeostasisThresholds())
	}
}

func TestHomeostasisThresholdsCustom(t *testing.T) {
	ctrl := NewAdaptiveConcurrencyControllerWithCapacity(100, HomeostasisThresholds{
		ModerateWater: 60, CriticalWater: 70, ModerateLimit: 70, CriticalLimit: 40,
	})

	ctrl.UpdateMetrics(59, 0)
	if got := ctrl.CurrentLimit(); got != 100 {
		t.Fatalf("below moderate = %d, want 100", got)
	}
	ctrl.UpdateMetrics(61, 0)
	if got := ctrl.CurrentLimit(); got != 70 {
		t.Fatalf("above moderate = %d, want 70", got)
	}
	ctrl.UpdateMetrics(0, 71)
	if got := ctrl.CurrentLimit(); got != 40 {
		t.Fatalf("above critical = %d, want 40", got)
	}
	ctrl.UpdateMetrics(0, 30)
	if got := ctrl.CurrentLimit(); got != 100 {
		t.Fatalf("recovered = %d, want 100", got)
	}
}

func TestHomeostasisThresholdsInvalidFallsBackToDefaults(t *testing.T) {
	ctrl := NewAdaptiveConcurrencyControllerWithCapacity(100, HomeostasisThresholds{
		ModerateWater: 95, CriticalWater: 90, ModerateLimit: 10, CriticalLimit: 50,
	})
	ctrl.UpdateMetrics(85, 0)
	if got := ctrl.CurrentLimit(); got != 50 {
		t.Fatalf("invalid thresholds should use defaults, got %d", got)
	}
}
