package server

import (
	"context"
	"fmt"
	"log"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/p2p"
	"github.com/alsotoes/momo/src/storage"
)

// rebalancePusher ships one local blob to a peer and confirms the peer holds
// it. The rebalance loop drops local bytes only after a nil return.
type rebalancePusher interface {
	Push(ctx context.Context, hash string, targetID int) error
}

// blobProbe reports whether a peer physically holds a blob (R11, #1260). It is
// a package-level seam like peerLoadSource: the P2P transport is bootstrapped
// after the rebalance loop starts, so the probe is installed later. Nil leaves
// failure-domain migration and the shed count guard inert.
var (
	blobProbeMu sync.RWMutex
	blobProbeFn func(context.Context, int32, string) (bool, error)
)

// setBlobProbe installs the live blob-presence probe (nil clears it).
func setBlobProbe(fn func(context.Context, int32, string) (bool, error)) {
	blobProbeMu.Lock()
	blobProbeFn = fn
	blobProbeMu.Unlock()
}

// blobProbe returns the installed probe, or nil when none is wired.
func blobProbe() func(context.Context, int32, string) (bool, error) {
	blobProbeMu.RLock()
	defer blobProbeMu.RUnlock()
	return blobProbeFn
}

// startRebalanceLoop runs the stigmergic shedding loop (R11, #1143): each tick
// it compares local disk pressure against the configured water marks and, when
// above the high mark, moves the coldest blobs to peers that already hold a
// replica of them.
func startRebalanceLoop(ctx context.Context, cs *storage.CASStore, pusher rebalancePusher, cmap *common.ClusterMap, self, rf int, rc common.ConfigurationRebalance) {
	if !rc.Enabled {
		return
	}
	if rc.MaxBandwidthMbps <= 0 {
		log.Printf("AUDIT: rebalance is enabled with unlimited bandwidth (max_bandwidth_mbps=0); set a cap so shedding cannot starve foreground traffic")
	}
	runner := newRebalanceRunner(cs, pusher, cmap, self, rf, rc)
	go runner.run(ctx, time.Duration(rc.Interval)*time.Second)
	log.Printf("R11: stigmergic rebalance enabled (interval=%ds, high=%.0f%%, low=%.0f%%)", rc.Interval, rc.DiskHighWater, rc.DiskLowWater)
}

// rebalanceRunner holds one node's shedding state.
type rebalanceRunner struct {
	// runMu serializes evaluation passes: a tick and a join migration could
	// otherwise push the same blob twice before either drop lands.
	runMu  sync.Mutex
	store  *storage.CASStore
	pusher rebalancePusher
	cmap   *common.ClusterMap
	self   int
	rf     int
	cfg    common.ConfigurationRebalance

	// Domain-pass tuning, copied from config at construction so tests can
	// shrink bounds without touching package state.
	domainScanCap    int
	domainProbe      int
	domainBudget     time.Duration
	placementScanCap int
	dryRun           bool
}

// newRebalanceRunner copies the configured domain-pass bounds into the runner.
func newRebalanceRunner(store *storage.CASStore, pusher rebalancePusher, cmap *common.ClusterMap, self, rf int, rc common.ConfigurationRebalance) *rebalanceRunner {
	return &rebalanceRunner{
		store: store, pusher: pusher, cmap: cmap, self: self, rf: rf, cfg: rc,
		domainScanCap:    rc.DomainProbeScanCap,
		domainProbe:      rc.DomainProbeConcurrency,
		domainBudget:     time.Duration(rc.DomainCycleBudgetSeconds) * time.Second,
		placementScanCap: rc.PlacementScanCap,
		dryRun:           rc.DryRun,
	}
}

// run is the ticker loop, separated so tests can use a short period.
func (r *rebalanceRunner) run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if c, ok := r.pusher.(interface{ IncRebalanceCycles() }); ok {
				c.IncRebalanceCycles()
			}
			r.runPass(ctx, "shed", func() (int, error) {
				return rebalanceCycle(ctx, r.store, r.pusher, r.cmap, r.self, r.rf, r.cfg)
			})
			r.runPass(ctx, "placement", func() (int, error) {
				return r.placementRebalanceCycle(ctx)
			})
			r.runPass(ctx, "domain", func() (int, error) {
				return r.domainSpreadCycle(ctx)
			})
		}
	}
}

// runPass applies the shared RecoveryQoS budget/pause to one background pass
// (#1513), keeping rebalance's existing push bandwidth limiter unchanged.
func (r *rebalanceRunner) runPass(ctx context.Context, name string, pass func() (int, error)) {
	if q := r.store.RecoveryQoS(); q != nil {
		if err := q.Wait(ctx, storage.RecoveryRebalance, 1, 0); err != nil {
			return
		}
		release, err := q.Acquire(ctx)
		if err != nil {
			return
		}
		defer release()
	}
	r.runMu.Lock()
	moved, err := pass()
	r.runMu.Unlock()
	if err != nil {
		log.Printf("AUDIT: %s rebalance cycle failed: %v", name, err)
	} else if moved > 0 {
		log.Printf("REBALANCE: %s migrated %d blob(s)", name, moved)
	}
}

// rebalanceCycle performs one evaluation. It returns how many blobs moved.
func rebalanceCycle(ctx context.Context, cs *storage.CASStore, pusher rebalancePusher, cmap *common.ClusterMap, self, rf int, rc common.ConfigurationRebalance) (moved int, err error) {
	defer common.RecoverErr("rebalanceCycle", &err)
	usedPct, err := diskUsedPercent(cs)
	if err != nil {
		return 0, err
	}
	if usedPct < rc.DiskHighWater {
		return 0, nil
	}
	blobs, err := cs.ListBlobs()
	if err != nil {
		return 0, err
	}
	if rc.AccessHeatEnabled && cs.AccessHeatEnabled() {
		cs.DecayAccessHeat()
	}
	// Coldness: with access heat enabled prefer the least-accessed blobs
	// (bucket sketch, #1442), tying on oldest write; otherwise keep the
	// historical oldest-write proxy.
	sortBlobsForShedding(blobs, cs, rc)
	return shedBlobsForCycle(rebalanceShedState{ctx: ctx, cs: cs, pusher: pusher, cmap: cmap, self: self, rf: rf, rc: rc}, blobs, usedPct), nil
}

type rebalanceShedState struct {
	ctx    context.Context
	cs     *storage.CASStore
	pusher rebalancePusher
	cmap   *common.ClusterMap
	self   int
	rf     int
	rc     common.ConfigurationRebalance
}

func shedBlobsForCycle(state rebalanceShedState, blobs []storage.BlobInfo, usedPct float64) int {
	moved := 0
	for _, blob := range blobs {
		if moved >= state.rc.MaxShedPerCycle || usedPct <= state.rc.DiskLowWater {
			break
		}
		target, ok := pickShedTarget(state.cmap, blob.Hash, state.self, state.rf, state.rc)
		if !ok {
			continue
		}
		if !shedTargetDoesNotHaveBlob(state.ctx, target, blob.Hash) {
			continue
		}
		if !shedOneBlob(state.ctx, state.cs, state.pusher, blob.Hash, target) {
			continue
		}
		moved++
		if pct, perr := diskUsedPercent(state.cs); perr == nil {
			usedPct = pct
		}
	}
	return moved
}

// Count guard (#1260): Push is a no-op when the target already holds the
// blob, so dropping the local copy would reduce the replica count. Only
// shed to a peer that does not already have it. Without a probe the
// legacy behavior is preserved.
func shedTargetDoesNotHaveBlob(ctx context.Context, target int, hash string) bool {
	probe := blobProbe()
	if probe == nil {
		return true
	}
	present, perr := probe(ctx, int32(target), hash)
	return perr == nil && !present
}

func shedOneBlob(ctx context.Context, cs *storage.CASStore, pusher rebalancePusher, hash string, target int) bool {
	if err := pusher.Push(ctx, hash, target); err != nil {
		log.Printf("AUDIT: rebalance push of %s to node %d failed: %v", common.SanitizeLog(hash), target, err)
		return false
	}
	if err := cs.DropBlob(hash); err != nil {
		log.Printf("AUDIT: rebalance drop of %s failed: %v", common.SanitizeLog(hash), err)
		return false
	}
	return true
}

// sortBlobsForShedding orders local blobs cold-first. Access heat is a
// placement hint only: when disabled or unknown it falls back to oldest write.
func sortBlobsForShedding(blobs []storage.BlobInfo, cs *storage.CASStore, rc common.ConfigurationRebalance) {
	if rc.AccessHeatEnabled && cs != nil && cs.AccessHeatEnabled() {
		sort.Slice(blobs, func(i, j int) bool {
			hi, hj := cs.AccessHeat(blobs[i].Hash), cs.AccessHeat(blobs[j].Hash)
			if hi != hj {
				return hi < hj
			}
			return blobs[i].ModTime < blobs[j].ModTime
		})
		return
	}
	sort.Slice(blobs, func(i, j int) bool { return blobs[i].ModTime < blobs[j].ModTime })
}

// onPeerJoin migrates blobs whose placement moved to the joining peer: the
// cluster config is static, so a "join" is a configured peer becoming
// reachable, and the blobs it should hold were previously stored locally.
func (r *rebalanceRunner) onPeerJoin(ctx context.Context, peerID int) (err error) {
	defer common.RecoverErr("rebalance peer join", &err)
	r.runMu.Lock()
	defer r.runMu.Unlock()
	moved, merr := r.migrateToPeer(ctx, peerID)
	if merr != nil {
		log.Printf("AUDIT: rebalance on join of node %d failed: %v", peerID, merr)
		return merr
	}
	if moved > 0 {
		log.Printf("REBALANCE: moved %d blob(s) to joining node %d", moved, peerID)
	}
	return nil
}

// migrateToPeer pushes local blobs that the peer now owns and that this node no
// longer owns, then drops the local bytes after the peer's ack. It never
// deletes when placement still includes this node, so it cannot reduce the
// replica count.
func (r *rebalanceRunner) migrateToPeer(ctx context.Context, peerID int) (int, error) {
	blobs, err := r.store.ListBlobs()
	if err != nil {
		return 0, err
	}
	sortBlobsForShedding(blobs, r.store, r.cfg)
	moved := 0
	for _, blob := range blobs {
		if moved >= r.cfg.MaxShedPerCycle || ctx.Err() != nil {
			break
		}
		if r.migrateBlob(ctx, blob.Hash, peerID) {
			moved++
		}
	}
	return moved, nil
}

// migrateBlob moves one blob when the peer owns it and this node does not.
func (r *rebalanceRunner) migrateBlob(ctx context.Context, hash string, peerID int) bool {
	peerOwns, selfOwns, err := placementOwnership(r.cmap, hash, r.rf, r.self, peerID)
	if err != nil || !peerOwns || selfOwns {
		return false
	}
	if err := r.pusher.Push(ctx, hash, peerID); err != nil {
		log.Printf("AUDIT: rebalance migration of %s to node %d failed: %v", common.SanitizeLog(hash), peerID, err)
		return false
	}
	if err := r.store.DropBlob(hash); err != nil {
		log.Printf("AUDIT: rebalance migration drop of %s failed: %v", common.SanitizeLog(hash), err)
		return false
	}
	return true
}

// placementOwnership reports whether the peer and this node own a blob.
func placementOwnership(cmap *common.ClusterMap, hash string, rf, self, peerID int) (peerOwns, selfOwns bool, err error) {
	placement, err := cmap.Placement(hash, rf)
	if err != nil {
		return false, false, err
	}
	for _, node := range placement {
		peerOwns = peerOwns || node.ID == peerID
		selfOwns = selfOwns || node.ID == self
	}
	return peerOwns, selfOwns, nil
}

var (
	peerLoadMu     sync.RWMutex
	peerLoadSource func(int32) (p2p.PeerLoad, bool)
)

// setPeerLoadSource wires the gossip load reader so shedding can avoid pushing
// bytes onto a peer that is already saturated (R11 request redirection, #1261).
// nil disables load awareness.
func setPeerLoadSource(fn func(int32) (p2p.PeerLoad, bool)) {
	peerLoadMu.Lock()
	peerLoadSource = fn
	peerLoadMu.Unlock()
}

// currentPeerLoad reads one peer's last reported load, if any.
func currentPeerLoad(id int32) (p2p.PeerLoad, bool) {
	peerLoadMu.RLock()
	fn := peerLoadSource
	peerLoadMu.RUnlock()
	if fn == nil {
		return p2p.PeerLoad{}, false
	}
	return fn(id)
}

// load tiers: a healthy known peer is preferred, an unknown peer is acceptable,
// and a saturated peer is only used when nothing else is available.
const (
	loadTierHealthy = iota
	loadTierUnknown
	loadTierSaturated
)

// peerLoadTier classifies a peer for target selection.
func peerLoadTier(id int32, rc common.ConfigurationRebalance) (tier int, disk uint8, inflight uint32) {
	load, ok := currentPeerLoad(id)
	if !ok {
		return loadTierUnknown, 255, 0
	}
	if float64(load.DiskUsedPercent) >= rc.PeerDiskSaturatedPercent || int(load.InflightRequests) >= rc.PeerInflightSaturated {
		return loadTierSaturated, load.DiskUsedPercent, load.InflightRequests
	}
	return loadTierHealthy, load.DiskUsedPercent, load.InflightRequests
}

// pickShedTarget returns the least-loaded peer in the blob's placement that is
// not this node. Load awareness is best-effort: with no reports, the first
// eligible peer is used as before.
func pickShedTarget(cmap *common.ClusterMap, hash string, self, rf int, rc common.ConfigurationRebalance) (int, bool) {
	placement, err := cmap.Placement(hash, rf)
	if err != nil {
		return 0, false
	}
	bestID := 0
	bestTier, bestDisk, bestInflight := loadTierSaturated+1, uint8(255), ^uint32(0)
	found := false
	for _, node := range placement {
		if node.ID == self {
			continue
		}
		tier, disk, inflight := peerLoadTier(int32(node.ID), rc)
		if !found || tier < bestTier ||
			(tier == bestTier && disk < bestDisk) ||
			(tier == bestTier && disk == bestDisk && inflight < bestInflight) {
			bestID, bestTier, bestDisk, bestInflight = node.ID, tier, disk, inflight
			found = true
		}
	}
	return bestID, found
}

// domainSpreadCycle migrates local replicas that share a failure domain with
// another live replica of the same blob (#1260). It only moves this node's own
// copy onto an empty peer in a different domain, so the replica count never
// drops. No-op when the cluster declares no domains, rf <= 1, or no probe is
// wired.
func (r *rebalanceRunner) domainSpreadCycle(ctx context.Context) (int, error) {
	if r.rf <= 1 || !domainsConfigured(r.cmap) || blobProbe() == nil {
		return 0, nil
	}
	blobs, err := r.store.ListBlobsLimited(r.domainScanCap)
	if err != nil {
		return 0, err
	}
	// One deadline for the whole pass: when it expires the remaining probes
	// fail fast and the pass stops instead of stalling the rebalance lock.
	ctx, cancel := context.WithTimeout(ctx, r.domainBudget)
	defer cancel()
	moved := 0
	for _, blob := range blobs {
		if moved >= r.cfg.MaxShedPerCycle || ctx.Err() != nil {
			break
		}
		if r.migrateDuplicateDomain(ctx, blob.Hash) {
			moved++
		}
	}
	return moved, nil
}

// migrateDuplicateDomain moves hash off this node when this copy shares a
// domain with another live replica. It probes the live replica set, pushes to
// an empty peer in a different domain, then drops local bytes; a failed probe
// or push leaves the blob in place so the replica count never decreases.
func (r *rebalanceRunner) migrateDuplicateDomain(ctx context.Context, hash string) bool {
	selfDomain, ok := nodeDomain(r.cmap, r.self)
	if !ok || selfDomain == "" {
		return false
	}
	holders, err := r.liveHolders(ctx, hash)
	if err != nil {
		// Unknown live set: acting could reduce the replica count.
		return false
	}
	if !holders[r.self] {
		return false
	}
	sameDomain := 0
	for _, n := range r.cmap.Nodes {
		if n != nil && holders[n.ID] && n.Domain == selfDomain {
			sameDomain++
		}
	}
	if sameDomain < 2 {
		return false
	}
	target, targetDomain, ok := pickDifferentDomainTarget(r.cmap, holders, selfDomain, r.cfg)
	if !ok {
		return false
	}
	if perr := r.pusher.Push(ctx, hash, target); perr != nil {
		log.Printf("AUDIT: rebalance domain migration of %s to node %d failed: %v", common.SanitizeLog(hash), target, perr)
		return false
	}
	if derr := r.store.DropBlob(hash); derr != nil {
		log.Printf("AUDIT: rebalance domain migration drop of %s failed: %v", common.SanitizeLog(hash), derr)
		return false
	}
	log.Printf("REBALANCE: migrated %s from domain %q to node %d (domain %q)", common.SanitizeLog(hash), selfDomain, target, targetDomain)
	return true
}

// liveHolders probes every eligible peer and returns the live replica set,
// including this node. It probes all nodes (not just the current placement set)
// because repairs and sheds can put a replica on a node the current CRUSH
// placement no longer names. A probe error means the live set is unknown, so it
// returns an error instead of guessing.
func (r *rebalanceRunner) liveHolders(ctx context.Context, hash string) (map[int]bool, error) {
	probe := blobProbe()
	holders := make(map[int]bool, len(r.cmap.Nodes))
	holders[r.self] = true

	var mu sync.Mutex
	var wg sync.WaitGroup
	var failed atomic.Bool
	sem := make(chan struct{}, r.domainProbe)

	for _, n := range r.cmap.Nodes {
		if n == nil || n.Weight <= 0 || n.Drained.Load() || n.ID == r.self {
			continue
		}
		id := n.ID
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("AUDIT: blob presence probe panic: %v", rec)
					failed.Store(true)
				}
			}()
			present, err := probe(ctx, int32(id), hash)
			if err != nil {
				failed.Store(true)
				return
			}
			if present {
				mu.Lock()
				holders[id] = true
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if failed.Load() {
		// Unknown live set: acting could reduce the replica count.
		return nil, fmt.Errorf("blob presence probe incomplete: %w", syscall.ETIMEDOUT)
	}
	return holders, nil
}

// placementRebalanceCycle migrates locally held blobs that the weighted
// placement no longer assigns to this node. It is how a weight change or a
// drain (weight 0) converges: bytes move to a placement holder and the local
// copy is dropped only after the push succeeds.
func (r *rebalanceRunner) placementRebalanceCycle(ctx context.Context) (int, error) {
	if r.rf <= 1 || r.pusher == nil {
		return 0, nil
	}
	blobs, err := r.store.ListBlobsLimited(r.placementScanCap)
	if err != nil {
		return 0, err
	}
	moved := 0
	for _, blob := range blobs {
		if moved >= r.cfg.MaxShedPerCycle || ctx.Err() != nil {
			break
		}
		if r.migrateMisplaced(ctx, blob.Hash) {
			moved++
		}
	}
	return moved, nil
}

// migrateMisplaced moves one blob this node no longer owns to a placement
// holder, returning whether a move happened (or would in dry-run).
func (r *rebalanceRunner) migrateMisplaced(ctx context.Context, hash string) bool {
	placement, err := r.cmap.Placement(hash, r.rf)
	if err != nil {
		return false
	}
	for _, n := range placement {
		if n.ID == r.self {
			return false // still owned: nothing to do
		}
	}
	target, ok := pickShedTarget(r.cmap, hash, r.self, r.rf, r.cfg)
	if !ok {
		return false
	}
	if r.dryRun {
		log.Printf("DRY-RUN: would migrate %s to node %d", common.SanitizeLog(hash), target)
		return true
	}
	if err := r.pusher.Push(ctx, hash, target); err != nil {
		log.Printf("AUDIT: placement migration of %s to node %d failed: %v", common.SanitizeLog(hash), target, err)
		return false
	}
	if err := r.store.DropBlob(hash); err != nil {
		log.Printf("AUDIT: placement migration drop of %s failed: %v", common.SanitizeLog(hash), err)
		return false
	}
	return true
}

// pickDifferentDomainTarget returns a node in a domain other than concentrated
// that does not already hold the blob, preferring a healthy peer.
func pickDifferentDomainTarget(cmap *common.ClusterMap, holders map[int]bool, concentrated string, rc common.ConfigurationRebalance) (int, string, bool) {
	bestID, bestDomain := 0, ""
	bestTier, bestDisk, bestInflight := loadTierSaturated+1, uint8(255), ^uint32(0)
	found := false
	for _, n := range cmap.Nodes {
		if n == nil || n.Weight <= 0 || n.Drained.Load() || n.Domain == concentrated || holders[n.ID] {
			continue
		}
		tier, disk, inflight := peerLoadTier(int32(n.ID), rc)
		if !found || tier < bestTier ||
			(tier == bestTier && disk < bestDisk) ||
			(tier == bestTier && disk == bestDisk && inflight < bestInflight) {
			bestID, bestDomain, bestTier, bestDisk, bestInflight = n.ID, n.Domain, tier, disk, inflight
			found = true
		}
	}
	return bestID, bestDomain, found
}

// nodeDomain returns the failure domain of node id in cmap.
func nodeDomain(cmap *common.ClusterMap, id int) (string, bool) {
	for _, n := range cmap.Nodes {
		if n != nil && n.ID == id {
			return n.Domain, true
		}
	}
	return "", false
}

// domainsConfigured reports whether any node declares a failure domain. When
// none do, every node shares the default (empty) domain and concentration is
// meaningless, so the spread pass is a no-op.
func domainsConfigured(cmap *common.ClusterMap) bool {
	if cmap == nil {
		return false
	}
	for _, n := range cmap.Nodes {
		if n != nil && n.Domain != "" {
			return true
		}
	}
	return false
}

// diskUsedPercent reports the local filesystem's used percentage.
func diskUsedPercent(cs *storage.CASStore) (pct float64, err error) {
	defer common.RecoverErr("diskUsedPercent", &err)
	used, free, err := cs.GetDiskUsage()
	if err != nil {
		return 0, err
	}
	total := used + free
	if total == 0 {
		return 0, syscall.EIO
	}
	return float64(used) * 100 / float64(total), nil
}
