package common

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"sync/atomic"
	"syscall"
)

// CRUSH (Controlled Replication Under Scalable Hashing) was originally conceived by Sage Weil.
// This is a simplified Go implementation specifically for the Momo Object Storage system.

// Node represents a physical storage node in the cluster.
type Node struct {
	ID     int
	Weight int
	Addr   string
	// Domain is the failure-domain label (rack/zone/DC) used by Placement to
	// spread replicas across independent failure units (R1, #929). Empty means
	// unclassified; all unclassified nodes share one default domain.
	Domain string
	// Drained excludes this node from new placements (#1450 self-drain).
	Drained atomic.Bool
	// Tier is the optional capability tag hot/warm/cold (#1453).
	Tier string
}

// ClusterMap defines the topology of the storage cluster.
type ClusterMap struct {
	Nodes []*Node
	// TreePlacement enables opt-in full CRUSH tree placement (#1454).
	TreePlacement bool
	// TieringEnabled restricts new placement to PreferredTier when any node
	// carries that tier (#1453); default false preserves behavior.
	TieringEnabled bool
	PreferredTier  string
}

// NewClusterMap builds the placement map from the configured daemons, carrying
// each node's weight and failure domain. It is the single construction site so
// the data listener, version replication, and rebuild all place identically.
func NewClusterMap(daemons []*Daemon) *ClusterMap {
	nodes := make([]*Node, len(daemons))
	for i, d := range daemons {
		weight := d.Weight
		if weight <= 0 {
			weight = 1 // zero value means "unset", not "drained"
		}
		if d.Drain {
			weight = 0
		}
		nodes[i] = &Node{ID: i, Weight: weight, Addr: d.Host, Domain: d.FailureDomain, Tier: d.Tier}
		if d.Drain {
			nodes[i].Drained.Store(true)
		}
	}
	return &ClusterMap{Nodes: nodes}
}

// hashToScoreValue folds a sha256 digest into a float64 in [0,1) using a
// 52-bit mantissa. float64 has only a 52-bit mantissa, so converting a full
// uint64 discards its low ~11 bits and distinct hashes can map to the same
// float, biasing placement (fix #647). Taking the top 32 bits plus the bottom
// 20 bits of the digest keeps every mantissa bit meaningful and spans the full
// hash, using all available entropy with no precision loss.
func hashToScoreValue(sum []byte) float64 {
	hi := binary.LittleEndian.Uint32(sum[:4])
	lo := binary.LittleEndian.Uint32(sum[28:32])
	mant := uint64(hi)<<20 | uint64(lo&(1<<20-1))
	return float64(mant) / float64(uint64(1)<<52)
}

// Placement returns an ordered list of nodes where an object should be stored, based on its hash.
// It uses a simplified version of the CRUSH algorithm (Weighted Rendezvous Hashing)
// to ensure perfect load balancing and minimal data movement when nodes are added/removed.
func (m *ClusterMap) Placement(objectHash string, replicationFactor int) (nodes []*Node, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in Placement: %v", r)
			err = fmt.Errorf("panic in Placement: %v: %w", r, syscall.EIO)
		}
	}()

	if len(m.Nodes) == 0 {
		return nil, fmt.Errorf("cluster map has no nodes: %w", syscall.EINVAL)
	}
	if replicationFactor <= 0 {
		return nil, fmt.Errorf("invalid replication factor: %d: %w", replicationFactor, syscall.EINVAL)
	}
	if objectHash == "" {
		return nil, fmt.Errorf("invalid object hash: empty: %w", syscall.EINVAL)
	}

	eligible, domainsConfigured := eligiblePlacementNodes(m)
	if len(eligible) == 0 {
		return nil, fmt.Errorf("cluster map has no nodes with positive weight: %w", syscall.EINVAL)
	}
	eligible = filterTierEligible(m, eligible)

	if replicationFactor > len(eligible) {
		log.Printf("WARNING: replication factor %d exceeds %d eligible nodes in cluster map, capping to %d",
			replicationFactor, len(eligible), len(eligible))
		replicationFactor = len(eligible)
	}
	if m.TreePlacement {
		return treePlacement(eligible, objectHash, replicationFactor), nil
	}

	scores := scorePlacementNodes(eligible, objectHash)
	// Sort nodes by score descending. SliceStable guarantees that nodes with
	// tied scores keep their declaration order, making placement deterministic
	// when node order varies between runs (fix #646).
	sort.SliceStable(scores, func(i, j int) bool {
		return scores[i].value > scores[j].value
	})
	if !domainsConfigured {
		return flatPlacement(scores, replicationFactor), nil
	}
	return domainSpreadPlacement(scores, replicationFactor), nil
}

type placementScore struct {
	node  *Node
	value float64
}

// eligiblePlacementNodes filters out zero/negative-weight or drained nodes.
func eligiblePlacementNodes(m *ClusterMap) ([]*Node, bool) {
	// Filter out zero/negative-weight nodes: a disabled or decommissioned node
	// (Weight <= 0) must never receive data, even when replicationFactor is
	// large enough that last-sorted zero-score nodes would otherwise be selected.
	eligible := make([]*Node, 0, len(m.Nodes))
	domainsConfigured := false
	for _, node := range m.Nodes {
		if node != nil && node.Weight > 0 && !node.Drained.Load() {
			eligible = append(eligible, node)
			if node.Domain != "" {
				domainsConfigured = true
			}
		}
	}
	return eligible, domainsConfigured
}

func scorePlacementNodes(eligible []*Node, objectHash string) []placementScore {
	scores := make([]placementScore, len(eligible))
	for i, node := range eligible {
		// Calculate a deterministic float score between 0 and 1 for this node/hash pair.
		h := sha256.New()
		h.Write([]byte(objectHash))

		// ⚡ Bolt: Eliminate reflection overhead and allocations by using stack-allocated buffer
		var idBuf [8]byte
		binary.LittleEndian.PutUint64(idBuf[:], uint64(node.ID))
		h.Write(idBuf[:])

		// ⚡ Bolt: Eliminate heap allocation of hash.Sum by using stack-allocated slice
		var sumBuf [sha256.Size]byte
		sum := h.Sum(sumBuf[:0])

		// ⚡ Bolt: Fold the full 32-byte hash into a 52-bit mantissa (fix #647) —
		// float64 cannot represent a full uint64 exactly, so using only the high
		// 64 bits would let distinct hashes collide on the same score.
		floatVal := hashToScoreValue(sum)

		// ⚡ Bolt: Use Weighted Rendezvous Hashing (WRH) formula: -weight / log(score).
		// This provides mathematically perfect load balancing for heterogeneous nodes.
		var finalScore float64
		if floatVal > 0 && floatVal < 1.0 && node.Weight > 0 && !node.Drained.Load() {
			finalScore = -float64(node.Weight) / math.Log(floatVal)
		}
		scores[i] = placementScore{node: node, value: finalScore}
	}
	return scores
}

func flatPlacement(scores []placementScore, replicationFactor int) []*Node {
	result := make([]*Node, 0, replicationFactor)
	for i := 0; i < replicationFactor; i++ {
		result = append(result, scores[i].node)
	}
	return result
}

// domainSpreadPlacement picks one replica per failure domain (R1, #929), then
// fills remaining slots by score in shared domains (degraded fallback).
func domainSpreadPlacement(scores []placementScore, replicationFactor int) []*Node {
	used := make(map[string]struct{}, replicationFactor)
	selected := make(map[*Node]struct{}, replicationFactor)
	result := make([]*Node, 0, replicationFactor)
	for _, s := range scores {
		if len(result) == replicationFactor {
			break
		}
		if _, dup := used[s.node.Domain]; dup {
			continue
		}
		used[s.node.Domain] = struct{}{}
		selected[s.node] = struct{}{}
		result = append(result, s.node)
	}

	// Degraded fallback (R1-C4): fewer distinct domains than replicas — fill
	// the remaining slots by score, sharing domains, and warn (consistent with
	// the existing degraded-mode replication-factor logging above).
	if len(result) < replicationFactor {
		log.Printf("WARNING: replication factor %d exceeds %d distinct failure domains; placing replicas in shared failure domains (DEGRADED)",
			replicationFactor, len(used))
		result = fillSharedDomains(result, selected, scores, replicationFactor)
	}
	return result
}

func fillSharedDomains(result []*Node, selected map[*Node]struct{}, scores []placementScore, replicationFactor int) []*Node {
	for _, s := range scores {
		if len(result) == replicationFactor {
			break
		}
		if _, ok := selected[s.node]; ok {
			continue
		}
		selected[s.node] = struct{}{}
		result = append(result, s.node)
	}
	return result
}

func filterTierEligible(m *ClusterMap, eligible []*Node) []*Node {
	if !m.TieringEnabled || m.PreferredTier == "" {
		return eligible
	}
	out := make([]*Node, 0, len(eligible))
	for _, n := range eligible {
		if n.Tier == m.PreferredTier {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return eligible
	}
	return out
}

// treePlacement is the opt-in CRUSH-tree-v1 selection (#1454): one node per
// failure domain ordered by tree hash score, then fill remaining replicas by
// descending score. Falls back to flat order when no domains are declared.
func treePlacement(eligible []*Node, objectHash string, rf int) []*Node {
	cands := treeCandidates(eligible, objectHash)
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].score > cands[j].score })
	result := make([]*Node, 0, rf)
	usedDomain := make(map[string]struct{})
	for _, c := range cands {
		if len(result) >= rf {
			break
		}
		if _, ok := usedDomain[c.domain]; ok {
			continue
		}
		usedDomain[c.domain] = struct{}{}
		result = append(result, c.node)
	}
	for _, c := range cands {
		if len(result) >= rf {
			break
		}
		if !hasNode(result, c.node.ID) {
			result = append(result, c.node)
		}
	}
	return result
}

type treeCand struct {
	node   *Node
	score  float64
	domain string
}

func treeCandidates(eligible []*Node, objectHash string) []treeCand {
	out := make([]treeCand, 0, len(eligible))
	for _, n := range eligible {
		h := sha256.Sum256([]byte(objectHash + "|" + n.Domain + "|" + strconv.Itoa(int(n.ID))))
		sv := hashToScoreValue(h[:])
		score := 0.0
		if sv > 0 && sv < 1 {
			score = -float64(n.Weight) / math.Log(sv)
		}
		out = append(out, treeCand{node: n, score: score, domain: n.Domain})
	}
	return out
}

func hasNode(nodes []*Node, id int) bool {
	for _, n := range nodes {
		if n.ID == id {
			return true
		}
	}
	return false
}
