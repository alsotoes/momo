package adaptive

import (
	"math"
	"sync"
	"testing"
)

func TestLearnerTracksMean(t *testing.T) {
	l := NewEWMALearner(0.5)
	l.Add(10)
	l.Add(20)

	mean, samples := l.Mean()
	if samples != 2 {
		t.Fatalf("samples = %d, want 2", samples)
	}
	if math.Abs(mean-15) > 1e-9 {
		t.Fatalf("mean = %v, want 15", mean)
	}
}

func TestLearnerInvalidAlphaFallsBack(t *testing.T) {
	for _, alpha := range []float64{0, -1, 1.5} {
		l := NewEWMALearner(alpha)
		l.Add(10)
		l.Add(20)
		mean, _ := l.Mean()
		if math.Abs(mean-12) > 1e-9 {
			t.Fatalf("alpha %v: mean = %v, want 12 (0.2 smoothing)", alpha, mean)
		}
	}
}

func TestLearnerIgnoresNonFinite(t *testing.T) {
	l := NewEWMALearner(0.5)
	l.Add(math.NaN())
	l.Add(math.Inf(1))
	l.Add(math.Inf(-1))

	mean, samples := l.Mean()
	if samples != 0 || mean != 0 {
		t.Fatalf("non-finite samples accepted: mean=%v samples=%d", mean, samples)
	}
}

func TestLearnerStdDev(t *testing.T) {
	l := NewEWMALearner(0.5)
	l.Add(10)
	if sd := l.StdDev(); sd != 0 {
		t.Fatalf("single sample stddev = %v, want 0", sd)
	}
	l.Add(30)
	if sd := l.StdDev(); sd <= 0 {
		t.Fatalf("varying samples stddev = %v, want > 0", sd)
	}
}

func TestLearnerConcurrentAdds(t *testing.T) {
	l := NewEWMALearner(0.1)
	const workers = 100

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(v float64) {
			defer wg.Done()
			l.Add(v)
			_, _ = l.Mean()
			_ = l.StdDev()
		}(float64(i))
	}
	wg.Wait()

	if _, samples := l.Mean(); samples != workers {
		t.Fatalf("samples = %d, want %d", samples, workers)
	}
}
