package ethereum

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	// attestationSubnetCount is ATTESTATION_SUBNET_COUNT from the consensus spec.
	attestationSubnetCount = 64
	// maxCommitteesPerSlot is MAX_COMMITTEES_PER_SLOT from the consensus spec.
	maxCommitteesPerSlot = 64
	// committeesRetryDelay stops a failing committee lookup from being retried
	// on every attestation.
	committeesRetryDelay = 10 * time.Second
	// maxCommitteesResponseBytes caps how much of a committees response is read.
	maxCommitteesResponseBytes = 32 << 20
)

// ComputeSubnetForAttestation implements compute_subnet_for_attestation from the
// consensus spec. It needs the number of committees per slot because committee
// indices only map directly to subnets when there are 64 committees per slot.
func ComputeSubnetForAttestation(committeesPerSlot, slotsPerEpoch, slot, committeeIndex uint64) uint64 {
	slotsSinceEpochStart := slot % slotsPerEpoch
	committeesSinceEpochStart := committeesPerSlot * slotsSinceEpochStart

	return (committeesSinceEpochStart + committeeIndex) % attestationSubnetCount
}

// AttestationSubnet returns the gossip subnet an attestation for the given slot
// and committee index was published on.
func (w *BeaconWrapper) AttestationSubnet(ctx context.Context, slot, committeeIndex uint64) (uint64, error) {
	spec, err := w.Node().Spec()
	if err != nil {
		return 0, err
	}

	slotsPerEpoch := uint64(spec.SlotsPerEpoch)
	if slotsPerEpoch == 0 {
		return 0, fmt.Errorf("invalid slots per epoch")
	}

	committeesPerSlot, err := w.committeesPerSlot(ctx, slot/slotsPerEpoch, slot)
	if err != nil {
		return 0, err
	}

	return ComputeSubnetForAttestation(committeesPerSlot, slotsPerEpoch, slot, committeeIndex), nil
}

// committeesPerSlot returns the number of committees per slot in the given
// epoch. The count is fixed for an epoch, so it is fetched once per epoch.
func (w *BeaconWrapper) committeesPerSlot(ctx context.Context, epoch, slot uint64) (uint64, error) {
	w.committeesMu.Lock()
	defer w.committeesMu.Unlock()

	if w.committeesCount > 0 && w.committeesEpoch == epoch {
		return w.committeesCount, nil
	}

	if time.Now().Before(w.committeesRetryAt) {
		return 0, fmt.Errorf("committee lookup for epoch %d recently failed", epoch)
	}

	count, err := fetchCommitteesPerSlot(ctx, w.config.BeaconNodeAddress, w.config.BeaconNodeHeaders, epoch, slot)
	if err != nil {
		w.committeesRetryAt = time.Now().Add(committeesRetryDelay)
		w.log.WithError(err).WithField("epoch", epoch).Warn("Failed to fetch beacon committees")

		return 0, err
	}

	w.committeesEpoch = epoch
	w.committeesCount = count

	return count, nil
}

// fetchCommitteesPerSlot counts the committees in one slot of an epoch. It first
// asks for the last possible committee, which on networks with 64 committees per
// slot answers with a tiny response, and only counts the whole slot otherwise.
func fetchCommitteesPerSlot(ctx context.Context, address string, headers map[string]string, epoch, slot uint64) (uint64, error) {
	base := fmt.Sprintf("%s/eth/v1/beacon/states/head/committees?epoch=%d&slot=%d", address, epoch, slot)

	// Clients may reject an index that does not exist, so any failure here falls
	// through to the full query.
	if n, err := countCommittees(ctx, fmt.Sprintf("%s&index=%d", base, maxCommitteesPerSlot-1), headers); err == nil && n > 0 {
		return maxCommitteesPerSlot, nil
	}

	n, err := countCommittees(ctx, base, headers)
	if err != nil {
		return 0, err
	}

	if n == 0 || n > maxCommitteesPerSlot {
		return 0, fmt.Errorf("unexpected committee count %d for slot %d", n, slot)
	}

	return n, nil
}

func countCommittees(ctx context.Context, url string, headers map[string]string) (uint64, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}

	for key, value := range headers {
		req.Header.Set(key, value)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("unexpected status code %d", resp.StatusCode)
	}

	var body struct {
		Data []json.RawMessage `json:"data"`
	}

	if err := json.NewDecoder(io.LimitReader(resp.Body, maxCommitteesResponseBytes)).Decode(&body); err != nil {
		return 0, fmt.Errorf("failed to decode committees: %w", err)
	}

	return uint64(len(body.Data)), nil
}
