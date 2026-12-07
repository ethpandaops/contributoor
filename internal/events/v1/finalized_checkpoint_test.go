package v1

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/ethpandaops/contributoor/internal/events/mock"
	"github.com/ethpandaops/ethwallclock"
	eth2v1 "github.com/ethpandaops/go-eth2-client/api/v1"
	"github.com/ethpandaops/go-eth2-client/spec/phase0"
	"github.com/ethpandaops/xatu/v2/pkg/proto/xatu"
	"github.com/jellydator/ttlcache/v3"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestFinalizedCheckpointEvent_Decorated(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	var (
		now        = time.Now()
		epoch      = uint64(3)
		mockBeacon = mock.NewMockBeaconDataProvider(ctrl)
		mockEpoch  = ethwallclock.NewEpoch(epoch, now.Add(-5*time.Minute), now)
		block      = phase0.Root{0x1}                  // Simple root for testing
		state      = phase0.Root{0x2}                  // Simple root for testing
		cache      = ttlcache.New[string, time.Time]() // Create a new cache for testing
	)

	mockBeacon.EXPECT().GetEpoch(epoch).Return(mockEpoch)

	event := NewFinalizedCheckpointEvent(
		logrus.New(),
		mockBeacon,
		cache,
		&xatu.Meta{
			Client: &xatu.ClientMeta{},
		},
		&eth2v1.FinalizedCheckpointEvent{
			Epoch: phase0.Epoch(epoch),
			Block: block,
			State: state,
		},
		now,
	)

	var (
		decorated      = event.Decorated()
		metaData       = decorated.Meta.Client.GetEthV1EventsFinalizedCheckpointV2()
		additionalData = decorated.GetEthV1EventsFinalizedCheckpointV2()
	)

	// Assert event.
	require.NotNil(t, decorated)
	require.Equal(t, xatu.Event_BEACON_API_ETH_V1_EVENTS_FINALIZED_CHECKPOINT_V2.String(), event.Type())

	// Assert additional data.
	require.NotNil(t, additionalData)
	require.Equal(t, epoch, additionalData.Epoch.Value)
	require.Equal(t, block.String(), additionalData.Block)
	require.Equal(t, state.String(), additionalData.State)

	// Assert metadata.
	require.NotNil(t, metaData)
	require.Equal(t, epoch, metaData.Epoch.Number.Value)
}

func TestFinalizedCheckpointEvent_Ignore(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	var (
		now        = time.Now()
		epoch      = uint64(123)
		epochSlot  = epoch * 32 // Convert epoch to slot for validation
		mockBeacon = mock.NewMockBeaconDataProvider(ctrl)
		blockRoot  = phase0.Root{0x1}
		cache      = ttlcache.New[string, time.Time]()
		wallclock  = ethwallclock.NewEthereumBeaconChain(now, 12*time.Second, 32)
	)

	defer wallclock.Stop()

	mockBeacon.EXPECT().GetWallclock().Return(wallclock).AnyTimes()

	checkpoint := &eth2v1.FinalizedCheckpointEvent{
		Block: blockRoot,
		Epoch: phase0.Epoch(epoch),
	}

	t.Run("cache miss", func(t *testing.T) {
		mockBeacon.EXPECT().Synced(gomock.Any()).Return(fmt.Errorf("not synced"))
		event := NewFinalizedCheckpointEvent(
			logrus.New(),
			mockBeacon,
			cache,
			&xatu.Meta{Client: &xatu.ClientMeta{}},
			checkpoint,
			now,
		)

		ignore, err := event.Ignore(context.Background())
		require.Error(t, err)
		require.True(t, ignore)
	})

	t.Run("unexpected network", func(t *testing.T) {
		mockBeacon.EXPECT().Synced(gomock.Any()).Return(nil)
		mockBeacon.EXPECT().IsSlotFromUnexpectedNetwork(epochSlot).Return(true)

		event := NewFinalizedCheckpointEvent(
			logrus.New(),
			mockBeacon,
			cache,
			&xatu.Meta{Client: &xatu.ClientMeta{}},
			checkpoint,
			now,
		)

		ignore, err := event.Ignore(context.Background())
		require.NoError(t, err)
		require.True(t, ignore)
	})

	t.Run("cache hit", func(t *testing.T) {
		mockBeacon.EXPECT().Synced(gomock.Any()).Return(nil).Times(2)
		mockBeacon.EXPECT().IsSlotFromUnexpectedNetwork(epochSlot).Return(false).Times(2)

		event := NewFinalizedCheckpointEvent(
			logrus.New(),
			mockBeacon,
			cache,
			&xatu.Meta{Client: &xatu.ClientMeta{}},
			checkpoint,
			now,
		)

		// First call should not be ignored
		ignore, err := event.Ignore(context.Background())
		require.NoError(t, err)
		require.False(t, ignore)

		// Second call with same data should be ignored
		ignore, err = event.Ignore(context.Background())
		require.NoError(t, err)
		require.True(t, ignore)
	})
}

func TestFinalizedCheckpointEvent_IgnoreUsesNetworkSlotsPerEpoch(t *testing.T) {
	for _, slotsPerEpoch := range []uint64{8, 16, 32} {
		t.Run(fmt.Sprintf("%d slots per epoch", slotsPerEpoch), func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			var (
				epoch      = uint64(123)
				mockBeacon = mock.NewMockBeaconDataProvider(ctrl)
				wallclock  = ethwallclock.NewEthereumBeaconChain(time.Now(), 5*time.Second, slotsPerEpoch)
			)

			defer wallclock.Stop()

			mockBeacon.EXPECT().Synced(gomock.Any()).Return(nil)
			mockBeacon.EXPECT().GetWallclock().Return(wallclock).AnyTimes()
			mockBeacon.EXPECT().IsSlotFromUnexpectedNetwork(epoch * slotsPerEpoch).Return(false)

			event := NewFinalizedCheckpointEvent(
				logrus.New(),
				mockBeacon,
				ttlcache.New[string, time.Time](),
				&xatu.Meta{Client: &xatu.ClientMeta{}},
				&eth2v1.FinalizedCheckpointEvent{Epoch: phase0.Epoch(epoch), Block: phase0.Root{0x1}},
				time.Now(),
			)

			ignore, err := event.Ignore(context.Background())
			require.NoError(t, err)
			require.False(t, ignore)
		})
	}
}

func TestFinalizedCheckpointEvent_DecoratedDateTimeIsReceiveTime(t *testing.T) {
	// The receive time is the clock drift corrected time, which can differ
	// from the local clock.
	recvTime := time.Now().Add(3 * time.Second)

	event := NewFinalizedCheckpointEvent(
		logrus.New(),
		nil,
		ttlcache.New[string, time.Time](),
		&xatu.Meta{Client: &xatu.ClientMeta{}},
		&eth2v1.FinalizedCheckpointEvent{Epoch: 2, Block: phase0.Root{0x1}},
		recvTime,
	)

	require.True(t, recvTime.Equal(event.Decorated().GetEvent().GetDateTime().AsTime()))
}
