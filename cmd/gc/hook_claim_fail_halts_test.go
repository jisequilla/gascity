package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/gastownhall/gascity/internal/beadmeta"
	"github.com/gastownhall/gascity/internal/beads"
)

func TestHaltClaimedHookBeadOnlyConsultsTheSeamWithTheSwitchOn(t *testing.T) {
	calls := 0
	ops := hookClaimOps{HaltClaimed: func(context.Context, string, []string, beads.Bead, string) (string, bool, error) {
		calls++
		return "gc-upstream", true, nil
	}}
	claimed := beads.Bead{ID: "gc-step", Assignee: "worker"}

	var stderr bytes.Buffer
	if haltClaimedHookBead(context.Background(), claimed, hookClaimOptions{}, ops, "", &stderr) {
		t.Fatal("switch off: the claimed bead must not be halted")
	}
	if calls != 0 {
		t.Fatalf("switch off: HaltClaimed called %d times, want 0", calls)
	}

	if !haltClaimedHookBead(context.Background(), claimed, hookClaimOptions{FailHalts: true}, ops, "", &stderr) {
		t.Fatal("switch on: the claimed bead must be halted")
	}
	if !strings.Contains(stderr.String(), "gc-step halted: it needs gc-upstream") {
		t.Fatalf("stderr = %q, want the halt named", stderr.String())
	}
}

func TestHaltClaimedHookBeadLeavesTheClaimOnError(t *testing.T) {
	ops := hookClaimOps{HaltClaimed: func(context.Context, string, []string, beads.Bead, string) (string, bool, error) {
		return "", false, context.DeadlineExceeded
	}}
	var stderr bytes.Buffer
	if haltClaimedHookBead(context.Background(), beads.Bead{ID: "gc-step"}, hookClaimOptions{FailHalts: true}, ops, "", &stderr) {
		t.Fatal("a failed check must leave the claim standing")
	}
}

func TestHookHaltClaimedWithBdStoreIgnoresABeadOutsideAWorkflow(t *testing.T) {
	haltedBy, halted, err := hookHaltClaimedWithBdStore(context.Background(), t.TempDir(), nil, beads.Bead{ID: "gc-loose"}, "worker")
	if err != nil || halted || haltedBy != "" {
		t.Fatalf("hookHaltClaimedWithBdStore = %q %v %v, want untouched", haltedBy, halted, err)
	}
}

// haltRoutingRootID is the workflow root every step below names in
// gc.root_bead_id. The halting rule only grades a blocker in the same workflow.
const haltRoutingRootID = "gcg-r1"

// haltRoutingClassStore is a class binding that records which beads the halt
// rule read through it. It re-exports the claim CAS the route's construction
// gate demands, which embedding the beads.Store interface would hide.
type haltRoutingClassStore struct {
	beads.Store
	read []string
}

func (s *haltRoutingClassStore) Get(id string) (beads.Bead, error) {
	s.read = append(s.read, id)
	return s.Store.Get(id)
}

func (s *haltRoutingClassStore) DepList(id, direction string) ([]beads.Dep, error) {
	s.read = append(s.read, id)
	return s.Store.DepList(id, direction)
}

func (s *haltRoutingClassStore) Claim(id, assignee string) (beads.Bead, bool, error) {
	return s.Store.(interface {
		Claim(id, assignee string) (beads.Bead, bool, error)
	}).Claim(id, assignee)
}

// newHaltRoutingClassStore holds a workflow root and a failed blocker in the
// class binding, the shape a relocated graph city serves its steps from.
func newHaltRoutingClassStore(t *testing.T, blockerID string) *haltRoutingClassStore {
	t.Helper()
	class := &haltRoutingClassStore{Store: newClaimRouteClassStore(t)}
	mintClaimRouteBead(t, class.Store, haltRoutingRootID, nil)
	mintClaimRouteBead(t, class.Store, blockerID, map[string]string{
		beadmeta.RootBeadIDMetadataKey: haltRoutingRootID,
		beadmeta.OutcomeMetadataKey:    beadmeta.OutcomeFail,
	})
	if err := class.Store.Close(blockerID); err != nil {
		t.Fatalf("closing the failed blocker %s: %v", blockerID, err)
	}
	return class
}

// mintHaltRoutingStep creates open step stepID in store, needing blockerID.
func mintHaltRoutingStep(t *testing.T, store beads.Store, stepID, blockerID string) {
	t.Helper()
	mintClaimRouteBead(t, store, stepID, map[string]string{beadmeta.RootBeadIDMetadataKey: haltRoutingRootID})
	if err := store.DepAdd(stepID, blockerID, "blocks"); err != nil {
		t.Fatalf("recording that %s needs %s: %v", stepID, blockerID, err)
	}
}

// haltRoutingClaim drives one ready-assignment claim of stepID through
// claimHookWorkWithRunner and returns the decoded drain or work result.
func haltRoutingClaim(t *testing.T, stepID string, failHalts bool, ops hookClaimOps) hookClaimJSONResult {
	t.Helper()
	row := fmt.Sprintf(`[{"id":%q,"status":"open","assignee":"worker-1","metadata":{%q:%q}}]`,
		stepID, beadmeta.RootBeadIDMetadataKey, haltRoutingRootID)
	run := func(_, _ string, _ []string) (string, error) { return row, nil }
	opts := hookFanoutClaimOpts()
	opts.FailHalts = failHalts
	stores := []hookStore{{dir: "city", env: []string{"GC_STORE_SCOPE=city"}}}

	var stdout, stderr bytes.Buffer
	code := claimHookWorkWithRunner("gc ready --json", "city", stores[0].env, stores, opts, ops, run, func(string, error) {}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("claimHookWorkWithRunner = %d, want 0; stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	var result hookClaimJSONResult
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("stdout is not JSON: %v\nraw: %q", err, stdout.String())
	}
	return result
}

// haltRoutingResidentOps is the claim a split city runs for a class-resident
// step: the work store answers not-found, so the route's own claim memoises the
// step as resident, and the work store's HaltClaimed fails open as it does
// there (it reads no needs edges for a relocated step).
func haltRoutingResidentOps(t *testing.T, stepID string, route *hookClaimClassRoute) hookClaimOps {
	t.Helper()
	base := hookFanoutBaseOps(notFoundClaim(t, stepID))
	base.WorkflowStore = func(context.Context, string, []string, string, string) beads.Store { return beads.NewMemStore() }
	base.HaltClaimed = func(context.Context, string, []string, beads.Bead, string) (string, bool, error) {
		return "", false, nil
	}
	return classRoutedHookClaimOps(base, route)
}

func TestClassResidentStepIsHaltedAtClaimByAFailedBlockerInTheClassStore(t *testing.T) {
	const stepID, blockerID = "gcg-s1", "gcg-b1"
	class := newHaltRoutingClassStore(t, blockerID)
	mintHaltRoutingStep(t, class, stepID, blockerID)
	route := newClaimRouteFor(t, class)

	result := haltRoutingClaim(t, stepID, true, haltRoutingResidentOps(t, stepID, route))

	if result.Action != "drain" || result.BeadID != "" {
		t.Fatalf("claim result = %+v, want a drain serving no work: %s needs failed step %s", result, stepID, blockerID)
	}
	step, err := class.Store.Get(stepID)
	if err != nil {
		t.Fatalf("reading %s back from the class store: %v", stepID, err)
	}
	if step.Status != "closed" || step.Metadata[beadmeta.OutcomeMetadataKey] != beadmeta.OutcomeSkipped {
		t.Fatalf("%s in the class store is status=%q outcome=%q, want closed skipped", stepID, step.Status, step.Metadata[beadmeta.OutcomeMetadataKey])
	}
	if got := step.Metadata[beadmeta.HaltedByMetadataKey]; got != blockerID {
		t.Fatalf("%s gc.halted_by = %q, want %q", stepID, got, blockerID)
	}
}

func TestClassResidentStepIsServedWhenFailHaltsIsOff(t *testing.T) {
	const stepID, blockerID = "gcg-s1", "gcg-b1"
	class := newHaltRoutingClassStore(t, blockerID)
	mintHaltRoutingStep(t, class, stepID, blockerID)
	route := newClaimRouteFor(t, class)

	result := haltRoutingClaim(t, stepID, false, haltRoutingResidentOps(t, stepID, route))

	if result.Action != "work" || result.BeadID != stepID {
		t.Fatalf("claim result = %+v, want %s served: fail_halts is off", result, stepID)
	}
	step, err := class.Store.Get(stepID)
	if err != nil {
		t.Fatalf("reading %s back from the class store: %v", stepID, err)
	}
	if step.Status == "closed" {
		t.Fatalf("%s was closed with fail_halts off", stepID)
	}
	if got, set := step.Metadata[beadmeta.HaltedByMetadataKey]; set {
		t.Fatalf("%s carries gc.halted_by=%q with fail_halts off", stepID, got)
	}
}

func TestWorkResidentStepHaltCheckStaysOnTheWorkStoreSeam(t *testing.T) {
	const stepID, blockerID = "gc-step-1", "gcg-b1"
	class := newHaltRoutingClassStore(t, blockerID)
	route := newClaimRouteFor(t, class)

	claimedStep := beads.Bead{
		ID: stepID, Status: "in_progress", Assignee: "worker-1",
		Metadata: map[string]string{beadmeta.RootBeadIDMetadataKey: haltRoutingRootID},
	}
	base := hookFanoutBaseOps(func(context.Context, string, []string, string, string) (beads.Bead, bool, error) {
		return claimedStep, true, nil
	})
	base.ReadWorkMeta = func(context.Context, string, []string, string, string) (beads.Bead, error) {
		return claimedStep, nil
	}
	base.WorkflowStore = func(context.Context, string, []string, string, string) beads.Store { return beads.NewMemStore() }
	var halted []string
	base.HaltClaimed = func(_ context.Context, _ string, _ []string, bead beads.Bead, _ string) (string, bool, error) {
		halted = append(halted, bead.ID)
		return "", false, nil
	}

	result := haltRoutingClaim(t, stepID, true, classRoutedHookClaimOps(base, route))

	if result.Action != "work" || result.BeadID != stepID {
		t.Fatalf("claim result = %+v, want %s served", result, stepID)
	}
	if len(halted) != 1 || halted[0] != stepID {
		t.Fatalf("work-store HaltClaimed saw %v, want exactly [%s]", halted, stepID)
	}
	for _, id := range class.read {
		if id == stepID {
			t.Fatalf("the class store was read for work-resident step %s; its halt check belongs to the work store", stepID)
		}
	}
}
