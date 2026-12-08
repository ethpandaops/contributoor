package ethereum

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsSlotDifferenceTooLarge(t *testing.T) {
	tests := []struct {
		name           string
		slotA          uint64
		slotB          uint64
		expectTooLarge bool
	}{
		{
			name:           "identical slots",
			slotA:          100,
			slotB:          100,
			expectTooLarge: false,
		},
		{
			name:           "small difference (positive direction)",
			slotA:          100,
			slotB:          1000, // 900 slot difference
			expectTooLarge: false,
		},
		{
			name:           "small difference (negative direction)",
			slotA:          1000,
			slotB:          100, // 900 slot difference
			expectTooLarge: false,
		},
		{
			name:           "at threshold",
			slotA:          100,
			slotB:          10100, // exactly 10000 slot difference
			expectTooLarge: false,
		},
		{
			name:           "beyond threshold (positive direction)",
			slotA:          100,
			slotB:          12000, // 11900 slot difference, > MaxReasonableSlotDifference (10000)
			expectTooLarge: true,
		},
		{
			name:           "beyond threshold (negative direction)",
			slotA:          12000,
			slotB:          100, // 11900 slot difference, > MaxReasonableSlotDifference (10000)
			expectTooLarge: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isSlotDifferenceTooLarge(tt.slotA, tt.slotB)
			assert.Equal(t, tt.expectTooLarge, result)
		})
	}
}

func TestBeaconWrapper_IsActiveSubnet(t *testing.T) {
	// Test 1: Empty active subnets denies all
	t.Run("empty active subnets denies all", func(t *testing.T) {
		log := logrus.New()
		topicConfig := &TopicConfig{
			AllTopics:             GetDefaultAllTopics(),
			OptInTopics:           GetOptInTopics(),
			AttestationEnabled:    true,
			AttestationMaxSubnets: 64,
		}
		topicMgr := NewTopicManager(log, topicConfig)
		topicMgr.SetAdvertisedSubnets([]int{})

		w := &BeaconWrapper{topicManager: topicMgr}
		assert.False(t, w.IsActiveSubnet(5))
	})

	// Test 2: With advertised subnets, only one is randomly selected
	t.Run("only one subnet from advertised list is active", func(t *testing.T) {
		log := logrus.New()
		topicConfig := &TopicConfig{
			AllTopics:             GetDefaultAllTopics(),
			OptInTopics:           GetOptInTopics(),
			AttestationEnabled:    true,
			AttestationMaxSubnets: 64,
		}
		topicMgr := NewTopicManager(log, topicConfig)
		advertisedSubnets := []int{2, 5, 10}
		topicMgr.SetAdvertisedSubnets(advertisedSubnets)

		w := &BeaconWrapper{topicManager: topicMgr}

		// Count how many subnets are active
		var (
			activeCount  = 0
			activeSubnet int
		)

		for _, subnet := range advertisedSubnets {
			if w.IsActiveSubnet(uint64(subnet)) {
				activeCount++
				activeSubnet = subnet
			}
		}

		assert.Equal(t, 1, activeCount, "Exactly one subnet should be active")
		assert.Contains(t, advertisedSubnets, activeSubnet, "Active subnet should be from advertised list")

		// Non-advertised subnet should not be active
		assert.False(t, w.IsActiveSubnet(7))
	})

	// Test 3: Single subnet is always selected
	t.Run("single subnet is always selected", func(t *testing.T) {
		log := logrus.New()
		topicConfig := &TopicConfig{
			AllTopics:             GetDefaultAllTopics(),
			OptInTopics:           GetOptInTopics(),
			AttestationEnabled:    true,
			AttestationMaxSubnets: 64,
		}
		topicMgr := NewTopicManager(log, topicConfig)
		topicMgr.SetAdvertisedSubnets([]int{63})

		w := &BeaconWrapper{topicManager: topicMgr}
		assert.True(t, w.IsActiveSubnet(63))
		assert.False(t, w.IsActiveSubnet(62))
	})
}

func TestCalculateSubnetID(t *testing.T) {
	tests := []struct {
		committeeIndex uint64
		expectedSubnet uint64
	}{
		{0, 0},
		{1, 1},
		{63, 63},
		{64, 0},
		{65, 1},
		{127, 63},
		{128, 0},
	}

	for _, tt := range tests {
		t.Run("", func(t *testing.T) {
			subnetID := tt.committeeIndex % 64
			assert.Equal(t, tt.expectedSubnet, subnetID)
		})
	}
}

func TestBeaconWrapper_IsHealthyFollowsHealthChecks(t *testing.T) {
	w := &BeaconWrapper{}
	assert.False(t, w.IsHealthy())

	w.isHealthy.Store(true)
	assert.True(t, w.IsHealthy())

	// A failed health check after the node was healthy must be reported.
	w.isHealthy.Store(false)
	assert.False(t, w.IsHealthy())
}

func TestComputeSubnetForAttestation(t *testing.T) {
	// Expected values follow compute_subnet_for_attestation:
	// (committees_per_slot * (slot % SLOTS_PER_EPOCH) + committee_index) % 64.
	tests := []struct {
		name              string
		committeesPerSlot uint64
		slot              uint64
		committeeIndex    uint64
		expected          uint64
	}{
		{name: "one committee per slot uses the slot", committeesPerSlot: 1, slot: 33, committeeIndex: 0, expected: 1},
		{name: "one committee per slot, last slot of epoch", committeesPerSlot: 1, slot: 63, committeeIndex: 0, expected: 31},
		{name: "four committees per slot", committeesPerSlot: 4, slot: 10, committeeIndex: 3, expected: 43},
		{name: "wraps past 64 subnets", committeesPerSlot: 3, slot: 31, committeeIndex: 2, expected: 31},
		{name: "64 committees per slot maps index to subnet", committeesPerSlot: 64, slot: 7, committeeIndex: 5, expected: 5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, ComputeSubnetForAttestation(tt.committeesPerSlot, 32, tt.slot, tt.committeeIndex))
		})
	}
}

func TestFetchCommitteesPerSlot(t *testing.T) {
	committees := func(n int) string {
		items := make([]string, n)
		for i := range items {
			items[i] = fmt.Sprintf(`{"index":"%d","slot":"100","validators":["1"]}`, i)
		}

		return `{"data":[` + strings.Join(items, ",") + `]}`
	}

	tests := []struct {
		name      string
		lastIndex func(w http.ResponseWriter)
		slot      int
		expected  uint64
		wantErr   bool
	}{
		{
			name:      "last committee exists",
			lastIndex: func(w http.ResponseWriter) { fmt.Fprint(w, committees(1)) },
			expected:  64,
		},
		{
			name:      "last committee missing counts the slot",
			lastIndex: func(w http.ResponseWriter) { fmt.Fprint(w, committees(0)) },
			slot:      3,
			expected:  3,
		},
		{
			name:      "client rejects the index",
			lastIndex: func(w http.ResponseWriter) { w.WriteHeader(http.StatusBadRequest) },
			slot:      1,
			expected:  1,
		},
		{
			name:      "empty slot is an error",
			lastIndex: func(w http.ResponseWriter) { fmt.Fprint(w, committees(0)) },
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/eth/v1/beacon/states/head/committees", r.URL.Path)
				assert.Equal(t, "3", r.URL.Query().Get("epoch"))
				assert.Equal(t, "100", r.URL.Query().Get("slot"))
				assert.Equal(t, "secret", r.Header.Get("Authorization"))

				if r.URL.Query().Get("index") == "63" {
					tt.lastIndex(w)

					return
				}

				fmt.Fprint(w, committees(tt.slot))
			}))
			defer server.Close()

			count, err := fetchCommitteesPerSlot(context.Background(), server.URL, map[string]string{"Authorization": "secret"}, 3, 100)
			if tt.wantErr {
				assert.Error(t, err)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.expected, count)
		})
	}
}
