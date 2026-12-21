package common

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"syscall"
)

// PlacementAlgorithmVersion identifies the lite weighted-rendezvous algorithm
// covered by PlacementFingerprint (#1438).
const PlacementAlgorithmVersion = "wrr-lite-v1"

// PlacementFingerprint returns a canonical deterministic hash over sorted node
// IDs/addresses, effective weight, drain flag, normalized failure domain, the
// algorithm version, and replication-agnostic tunables (currently only the
// algorithm version). Same config on every node yields the same fingerprint.
func PlacementFingerprint(m *ClusterMap) string {
	if m == nil {
		return ""
	}
	entries := make([]string, 0, len(m.Nodes))
	for _, n := range m.Nodes {
		if n == nil {
			continue
		}
		weight := n.Weight
		drain := n.Drained.Load()
		if weight <= 0 && !drain {
			weight = 1
		}
		if drain {
			weight = 0
		}
		entries = append(entries, fmt.Sprintf("%d|%s|%s|%d|%t|%s", n.ID, strings.TrimSpace(strings.ToLower(n.Addr)), normalizeDomain(n.Domain), weight, drain, normalizeDomain(n.Tier)))
	}
	sort.Strings(entries)
	h := sha256.New()
	alg := PlacementAlgorithmVersion
	if m.TreePlacement {
		alg = "crush-tree-v1"
	}
	if m.TieringEnabled {
		alg += fmt.Sprintf("|tier:%s", normalizeDomain(m.PreferredTier))
	}
	h.Write([]byte(alg + "\n" + strings.Join(entries, "\n")))
	return hex.EncodeToString(h.Sum(nil))
}

func normalizeDomain(d string) string {
	return strings.TrimSpace(strings.ToLower(d))
}

// PlacementDiffReport compares placement under two cluster maps (#1438).
type PlacementDiffReport struct {
	FingerprintA     string  `json:"fingerprint_a"`
	FingerprintB     string  `json:"fingerprint_b"`
	Samples          int     `json:"samples"`
	Replication      int     `json:"replication"`
	MovementPct      float64 `json:"movement_pct"`
	Mismatch         bool    `json:"mismatch"`
	DomainViolations int     `json:"domain_violations"`
	CapacitySkew     float64 `json:"capacity_skew"`
}

// DiffPlacements samples deterministic object hashes under two cluster maps and
// reports movement percentage, domain violations, and capacity skew. Bounded
// to samples (default 1000, capped 100000).
func DiffPlacements(a, b *ClusterMap, samples, rf int) (PlacementDiffReport, error) {
	if a == nil || b == nil {
		return PlacementDiffReport{}, fmt.Errorf("placement-diff requires two cluster maps: %w", syscall.EINVAL)
	}
	if samples <= 0 {
		samples = 1000
	}
	if samples > 100000 {
		samples = 100000
	}
	if rf <= 0 {
		rf = 1
	}
	rep := PlacementDiffReport{FingerprintA: PlacementFingerprint(a), FingerprintB: PlacementFingerprint(b), Samples: samples, Replication: rf}
	rep.Mismatch = rep.FingerprintA != rep.FingerprintB
	countsA, moved, violations, err := samplePlacementDiff(a, b, samples, rf)
	if err != nil {
		return rep, err
	}
	rep.DomainViolations = violations
	rep.MovementPct = float64(moved) * 100 / float64(samples)
	rep.CapacitySkew = capacitySkew(countsA, samples)
	return rep, nil
}

func samplePlacementDiff(a, b *ClusterMap, samples, rf int) (map[int]int, int, int, error) {
	countsA := make(map[int]int)
	moved, violations := 0, 0
	for i := 0; i < samples; i++ {
		key := fmt.Sprintf("placement-sample-%d", i)
		pa, err := a.Placement(key, rf)
		if err != nil {
			return nil, 0, 0, err
		}
		pb, err := b.Placement(key, rf)
		if err != nil {
			return nil, 0, 0, err
		}
		if len(pa) > 0 {
			countsA[pa[0].ID]++
		}
		if !sameNodeSet(pa, pb) {
			moved++
		}
		if hasDomainViolation(pb, rf) {
			violations++
		}
	}
	return countsA, moved, violations, nil
}

func sameNodeSet(a, b []*Node) bool {
	if len(a) != len(b) {
		return false
	}
	m := make(map[int]struct{}, len(a))
	for _, n := range a {
		m[n.ID] = struct{}{}
	}
	for _, n := range b {
		if _, ok := m[n.ID]; !ok {
			return false
		}
	}
	return true
}

func hasDomainViolation(placement []*Node, rf int) bool {
	if len(placement) < 2 || rf < 2 {
		return false
	}
	domains := make(map[string]struct{}, len(placement))
	for _, n := range placement {
		if n.Domain != "" {
			if _, dup := domains[normalizeDomain(n.Domain)]; dup {
				return true
			}
			domains[normalizeDomain(n.Domain)] = struct{}{}
		}
	}
	return false
}

func capacitySkew(counts map[int]int, samples int) float64 {
	if len(counts) <= 1 || samples == 0 {
		return 0
	}
	minCount, maxCount := samples, 0
	active := 0
	for _, c := range counts {
		active++
		if c < minCount {
			minCount = c
		}
		if c > maxCount {
			maxCount = c
		}
	}
	if active <= 1 || maxCount == 0 {
		return 0
	}
	return float64(maxCount-minCount) / float64(samples) * 100
}
