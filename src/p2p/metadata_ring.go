package p2p

import (
	"errors"
	"fmt"
	"hash/crc32"
	"sort"
	"sync"
	"syscall"
)

const (
	// MetadataShards is the number of shards in the consistent hash ring.
	// 256 shards provides good distribution for up to hundreds of nodes.
	MetadataShards = 256
	// MetadataVNodes is the number of virtual nodes per physical node.
	// 150 vnodes gives good load balancing even with small clusters.
	MetadataVNodes = 150
)

// Ring implements a consistent hash ring for metadata shard ownership.
// It uses CRC32 for fast, deterministic hashing of keys to shards.
type Ring struct {
	mu             sync.RWMutex
	shards         []int32 // shard -> node ID
	shardCount     int
	pendingShards  []int32
	pendingCount   int
	migrating      bool
	version        uint64
	vnodes         []vnodeEntry // sorted by hash
	nodeIDs        map[int32]struct{}
	nodeIDsSlice   []int32
	replicaM       int
	maxSplitShards int
}

// SplitPolicy controls dynamic metadata shard splitting (#1452).
type SplitPolicy struct {
	Threshold    int64 // minimum metadata object count; 0 disables
	MaxShards    int   // cap; 0 uses default cap 65536
	DryRun       bool
	AutoComplete bool // commit verified migration on next metadata write
}

// SplitPlan describes a shard split/dry-run result.
type SplitPlan struct {
	Version     uint64 `json:"version"`
	OldShards   int    `json:"old_shards"`
	NewShards   int    `json:"new_shards"`
	Migrating   bool   `json:"migrating"`
	DryRun      bool   `json:"dry_run"`
	Affected    int    `json:"affected_shards"`
	TriggerObjs int64  `json:"trigger_objects"`
}

type vnodeEntry struct {
	hash   uint32
	nodeID int32
}

var crc32Table = crc32.MakeTable(crc32.Castagnoli)

// crc32Key hashes a string key with the ring's Castagnoli table without the
// []byte(key) copy allocation (#1635 B3).
func crc32Key(key string) uint32 {
	crc := ^uint32(0)
	for i := 0; i < len(key); i++ {
		crc = crc32Table[byte(crc)^key[i]] ^ (crc >> 8)
	}
	return ^crc
}

// NewRing creates a new consistent hash ring from the given node IDs.
func NewRing(nodeIDs []int32, replicaM int) *Ring {
	r := &Ring{
		nodeIDs:        make(map[int32]struct{}, len(nodeIDs)),
		nodeIDsSlice:   append([]int32(nil), nodeIDs...),
		replicaM:       replicaM,
		shardCount:     MetadataShards,
		version:        1,
		maxSplitShards: 65536,
	}
	for _, id := range nodeIDs {
		r.nodeIDs[id] = struct{}{}
	}
	r.rebuild(nodeIDs)
	return r
}

// rebuild reconstructs the vnode list and shard assignments from nodeIDs.
func (r *Ring) rebuild(nodeIDs []int32) {
	r.vnodes = r.vnodes[:0]
	for _, id := range nodeIDs {
		for v := 0; v < MetadataVNodes; v++ {
			h := crc32.Checksum([]byte{byte(id >> 24), byte(id >> 16), byte(id >> 8), byte(id), byte(v >> 8), byte(v)}, crc32Table)
			r.vnodes = append(r.vnodes, vnodeEntry{hash: h, nodeID: id})
		}
	}
	sort.Slice(r.vnodes, func(i, j int) bool {
		return r.vnodes[i].hash < r.vnodes[j].hash
	})
	r.shards = r.buildShards(r.shardCount)
	if r.migrating {
		r.pendingShards = r.buildShards(r.pendingCount)
	}
}

func (r *Ring) buildShards(count int) []int32 {
	out := make([]int32, count)
	if len(r.vnodes) == 0 {
		return out
	}
	for s := 0; s < count; s++ {
		idx := sort.Search(len(r.vnodes), func(i int) bool {
			return r.vnodes[i].hash >= uint32(s)
		})
		if idx == len(r.vnodes) {
			idx = 0
		}
		out[s] = r.vnodes[idx].nodeID
	}
	return out
}

// UpdateNodes updates the ring with a new set of node IDs.
// Called when cluster membership changes (SWIM integration).
func (r *Ring) UpdateNodes(nodeIDs []int32) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nodeIDsSlice = append([]int32(nil), nodeIDs...)
	r.nodeIDs = make(map[int32]struct{}, len(nodeIDs))
	for _, id := range nodeIDs {
		r.nodeIDs[id] = struct{}{}
	}
	r.rebuild(nodeIDs)
}

// Lookup returns the node ID owning the shard for the given key.
func (r *Ring) Lookup(key string) int32 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h := crc32Key(key)
	s := int(h % uint32(len(r.shards)))
	return r.shards[s]
}

// Replicas returns M distinct node IDs holding replicas for the given key.
// The first returned node is the primary shard owner.
func (r *Ring) Replicas(key string, M int) []int32 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.replicasIn(r.shards, key, M)
}

func (r *Ring) replicasIn(shards []int32, key string, M int) []int32 {
	h := crc32Key(key)
	if len(shards) == 0 {
		return nil
	}
	owner := shards[int(h%uint32(len(shards)))]
	if M <= 1 {
		return []int32{owner}
	}
	var replicas []int32
	seen := make(map[int32]struct{}, M)
	replicas = append(replicas, owner)
	seen[owner] = struct{}{}
	vnodeHash := h
	for len(replicas) < M && len(replicas) < len(r.nodeIDs) {
		idx := sort.Search(len(r.vnodes), func(i int) bool {
			return r.vnodes[i].hash > vnodeHash
		})
		if idx == len(r.vnodes) {
			idx = 0
		}
		candidate := r.vnodes[idx].nodeID
		if _, ok := seen[candidate]; !ok {
			replicas = append(replicas, candidate)
			seen[candidate] = struct{}{}
		}
		vnodeHash = r.vnodes[idx].hash
		if vnodeHash == r.vnodes[0].hash && idx == 0 {
			break
		}
	}
	return replicas
}

// Migrating reports whether a shard split is in progress (#1452).
func (r *Ring) Migrating() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.migrating
}

// MigrationReplicas returns the union of current and pending replica sets
// while a split is in progress, so writes reach both sides and reads can pick
// the newest vector-clock record. When not migrating it equals Replicas.
func (r *Ring) MigrationReplicas(key string, M int) []int32 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.migrationReplicasLocked(key, M)
}

func (r *Ring) migrationReplicasLocked(key string, M int) []int32 {
	old := r.replicasIn(r.shards, key, M)
	if !r.migrating || len(r.pendingShards) == 0 {
		return old
	}
	cur := r.replicasIn(r.pendingShards, key, M)
	seen := make(map[int32]struct{}, len(old)+len(cur))
	out := make([]int32, 0, len(old)+len(cur))
	for _, id := range append(old, cur...) {
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out
}

// BeginSplit starts doubling the shard count (versioned ring); dryRun returns
// the plan without mutating state. A split is bounded by maxSplitShards and
// can be aborted before CompleteSplit.
func (r *Ring) BeginSplit(dryRun bool, maxShards int) (SplitPlan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.nodeIDsSlice) == 0 {
		return SplitPlan{}, fmt.Errorf("cannot split metadata ring without nodes: %w", syscall.ENOTSUP)
	}
	if r.migrating {
		return SplitPlan{}, fmt.Errorf("metadata shard split already in progress (version %d): %w", r.version, syscall.EBUSY)
	}
	maxCap := maxShards
	if maxCap <= 0 {
		maxCap = r.maxSplitShards
	}
	next := r.shardCount * 2
	if next > maxCap || next > r.maxSplitShards {
		return SplitPlan{}, fmt.Errorf("metadata shard count would exceed cap %d: %w", maxCap, syscall.EINVAL)
	}
	plan := SplitPlan{Version: r.version + 1, OldShards: r.shardCount, NewShards: next, DryRun: dryRun, Affected: next - r.shardCount}
	if dryRun {
		plan.Migrating = r.migrating
		return plan, nil
	}
	r.pendingCount = next
	r.pendingShards = r.buildShards(next)
	r.migrating = true
	r.version++
	plan.Migrating = true
	return plan, nil
}

// CompleteSplit commits the pending ring and clears migration state.
func (r *Ring) CompleteSplit() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.migrating || len(r.pendingShards) == 0 {
		return fmt.Errorf("no metadata shard split in progress: %w", syscall.ENOTSUP)
	}
	r.shards = r.pendingShards
	r.shardCount = r.pendingCount
	r.pendingShards = nil
	r.pendingCount = 0
	r.migrating = false
	r.version++
	return nil
}

// VerifySplit validates an in-progress split before commit (#1519): migration
// must be active, pending shards must match the pending count, and a bounded
// deterministic sample must produce non-empty migration replica unions.
func (r *Ring) VerifySplit() error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if !r.migrating || len(r.pendingShards) == 0 {
		return fmt.Errorf("no metadata shard split in progress: %w", syscall.ENOTSUP)
	}
	if r.pendingCount != len(r.pendingShards) || r.pendingCount <= r.shardCount {
		return fmt.Errorf("invalid pending shard count %d (current %d): %w", r.pendingCount, r.shardCount, syscall.EINVAL)
	}
	if len(r.nodeIDsSlice) == 0 {
		return fmt.Errorf("cannot verify split without nodes: %w", syscall.EINVAL)
	}
	for i := 0; i < 64; i++ {
		if len(r.migrationReplicasLocked(fmt.Sprintf("verify-%d", i), r.replicaM)) == 0 {
			return fmt.Errorf("empty migration replica union for split verification: %w", syscall.EIO)
		}
	}
	return nil
}

// CompleteIfVerified commits the pending split only after VerifySplit passes
// (#1519). Returns (completed, error).
func (r *Ring) CompleteIfVerified() (bool, error) {
	if err := r.VerifySplit(); err != nil {
		return false, err
	}
	if err := r.CompleteSplit(); err != nil {
		return false, err
	}
	return true, nil
}

// AbortSplit discards the pending ring; the old ring remains authoritative.
func (r *Ring) AbortSplit() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.migrating {
		return
	}
	r.pendingShards = nil
	r.pendingCount = 0
	r.migrating = false
}

// SplitState exposes ring version/shard counts for telemetry.
func (r *Ring) SplitState() SplitPlan {
	r.mu.RLock()
	defer r.mu.RUnlock()
	next := r.shardCount
	if r.migrating {
		next = r.pendingCount
	}
	return SplitPlan{Version: r.version, OldShards: r.shardCount, NewShards: next, Migrating: r.migrating}
}

// MaybeSplit triggers a split when metadata volume crosses the threshold and
// hysteresis (not already migrating) allows; threshold <= 0 disables.
func (r *Ring) MaybeSplit(objects int64, p SplitPolicy) (SplitPlan, bool, error) {
	if p.Threshold <= 0 || objects < p.Threshold {
		return r.SplitState(), false, nil
	}
	plan, err := r.BeginSplit(p.DryRun, p.MaxShards)
	if err != nil {
		if errors.Is(err, syscall.EBUSY) {
			return r.SplitState(), false, nil
		}
		return SplitPlan{}, false, err
	}
	plan.TriggerObjs = objects
	return plan, true, nil
}

// ShardKey returns the shard key string for a given object name.
func ShardKey(name string) string {
	h := crc32Key(name)
	return string(rune(h % MetadataShards))
}

// NodeCount returns the number of active nodes in the ring.
func (r *Ring) NodeCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.nodeIDs)
}
