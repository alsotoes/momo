package common

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestCoordinationModeStoreRoundTrip(t *testing.T) {
	store := NewCoordinationModeStore(t.TempDir())
	if store == nil {
		t.Fatal("expected a store")
	}
	if _, ok, err := store.LoadMode(); err != nil || ok {
		t.Fatalf("empty store: ok=%v err=%v", ok, err)
	}
	if err := store.SaveMode(3); err != nil {
		t.Fatalf("SaveMode: %v", err)
	}
	mode, ok, err := store.LoadMode()
	if err != nil || !ok || mode != 3 {
		t.Fatalf("LoadMode = %d,%v,%v", mode, ok, err)
	}
	// Overwrite wins.
	if err := store.SaveMode(1); err != nil {
		t.Fatalf("SaveMode overwrite: %v", err)
	}
	if mode, _, _ := store.LoadMode(); mode != 1 {
		t.Fatalf("expected overwritten mode 1, got %d", mode)
	}
}

func TestCoordinationModeStoreRejectsGarbage(t *testing.T) {
	dir := t.TempDir()
	store := NewCoordinationModeStore(dir)
	if err := os.MkdirAll(filepath.Join(dir, "coordination"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path(), []byte("not-a-number"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.LoadMode(); err == nil {
		t.Fatal("garbage must be reported as an error")
	}
}

// TestCoordinationModeStoreConcurrentAccess hammers save/load from many
// goroutines. The atomic rename must never expose a torn value: a read either
// sees a fully written mode or the previous one, never a partial file.
func TestCoordinationModeStoreConcurrentAccess(t *testing.T) {
	store := NewCoordinationModeStore(t.TempDir())
	if store == nil {
		t.Fatal("expected a store")
	}
	const seed = 1
	if err := store.SaveMode(seed); err != nil {
		t.Fatalf("seed: %v", err)
	}

	modes := []int{1, 2, 3, 4}
	const goroutines = 8
	const iterations = 100

	var wg sync.WaitGroup
	errs := make(chan error, goroutines)
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			if err := concurrentSaveLoadWorker(store, g, iterations, modes); err != nil {
				errs <- err
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	final, ok, err := store.LoadMode()
	if err != nil || !ok {
		t.Fatalf("final LoadMode: ok=%v err=%v", ok, err)
	}
	if final < 1 || final > 4 {
		t.Fatalf("final mode %d is not one of the written values", final)
	}
}

// concurrentSaveLoadWorker interleaves save and load; a torn value would show
// up as an out-of-range mode or a parse error.
func concurrentSaveLoadWorker(store *CoordinationModeStore, g, iterations int, modes []int) error {
	for i := 0; i < iterations; i++ {
		if err := store.SaveMode(modes[(g+i)%len(modes)]); err != nil {
			return fmt.Errorf("SaveMode: %w", err)
		}
		got, ok, err := store.LoadMode()
		if err != nil {
			return fmt.Errorf("LoadMode: %w", err)
		}
		if !ok {
			return errors.New("LoadMode found no value after SaveMode")
		}
		if got < modes[0] || got > modes[len(modes)-1] {
			return fmt.Errorf("LoadMode returned torn/unexpected mode %d", got)
		}
	}
	return nil
}

func TestCoordinationModeStoreDisabled(t *testing.T) {
	var store *CoordinationModeStore
	if mode, ok, err := store.LoadMode(); mode != 0 || ok || err != nil {
		t.Fatalf("nil store must be a no-op, got %d,%v,%v", mode, ok, err)
	}
	if err := store.SaveMode(2); err != nil {
		t.Fatalf("nil SaveMode: %v", err)
	}
	if store.Path() != "" {
		t.Fatalf("nil store has no path, got %q", store.Path())
	}
	if NewCoordinationModeStore("  ") != nil {
		t.Fatal("blank data dir must yield a nil store")
	}
}
