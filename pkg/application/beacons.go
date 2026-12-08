package application

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/ethpandaops/contributoor/internal/events"
	"github.com/ethpandaops/contributoor/internal/sinks"
	"github.com/ethpandaops/contributoor/pkg/ethereum"
	"github.com/pkg/errors"
	"github.com/sirupsen/logrus"
)

// beaconComponents holds all the components needed for a beacon instance.
type beaconComponents struct {
	cache   *events.DuplicateCache
	metrics *events.Metrics
	summary *events.Summary
	sinks   []sinks.ContributoorSink
}

// initBeacons initializes all beacon node instances from the configuration.
func (a *Application) initBeacons(ctx context.Context) error {
	addresses := strings.Split(a.config.BeaconNodeAddress, ",")

	traceIDs, err := generateBeaconTraceIDs(addresses)
	if err != nil {
		return fmt.Errorf("failed to generate trace IDs: %w", err)
	}

	a.beaconNodes = make(map[string]*BeaconNodeInstance)

	a.log.WithFields(logrus.Fields{
		"count":     len(addresses),
		"trace_ids": traceIDs,
		"addresses": addresses,
	}).Info("Initializing beacons")

	for i, address := range addresses {
		address = strings.TrimSpace(address)
		traceID := traceIDs[i]

		logCtx := a.log.WithField("trace_id", traceID)

		instance, err := a.createBeaconInstance(ctx, logCtx, address, traceID, nil)
		if err != nil {
			return fmt.Errorf("failed to create beacon instance: %w", err)
		}

		a.beaconNodes[traceID] = instance
	}

	return nil
}

// createBeaconInstance creates a single beacon node instance with all its components.
func (a *Application) createBeaconInstance(
	ctx context.Context,
	log logrus.FieldLogger,
	address, traceID string,
	excludedTopics []string,
) (*BeaconNodeInstance, error) {
	// Create components.,
	components, err := a.createBeaconComponents(ctx, log, traceID)
	if err != nil {
		return nil, err
	}

	// Create beacon configuration.
	config := a.createBeaconConfig(address)

	// Create and configure topic manager.
	topicManager, err := a.createTopicManager(ctx, log, config)
	if err != nil {
		return nil, err
	}

	// Ensure beacon factory exists
	if a.beaconFactory == nil {
		a.beaconFactory = ethereum.NewBeaconFactory(log, a.clockDrift)
	}

	// Create beacon using factory
	beaconOpts := &ethereum.BeaconOptions{
		TraceID:       traceID,
		Config:        config,
		Sinks:         components.sinks,
		Cache:         components.cache,
		Summary:       components.summary,
		Metrics:       components.metrics,
		TopicManager:  topicManager,
		ExcludeTopics: excludedTopics,
	}

	node, err := a.beaconFactory.CreateBeacon(ctx, beaconOpts)
	if err != nil {
		return nil, fmt.Errorf("failed to create beacon: %w", err)
	}

	return &BeaconNodeInstance{
		Node:          node,
		Cache:         components.cache,
		Sinks:         components.sinks,
		Metrics:       components.metrics,
		Summary:       components.summary,
		Address:       address,
		TopicManager:  topicManager,
		log:           log,
		traceID:       traceID,
		app:           a,
		stopMonitor:   make(chan struct{}),
		summaryCancel: nil, // Will be set when the summary starts.
	}, nil
}

// createBeaconComponents creates all the necessary parts for a beacon instance.
func (a *Application) createBeaconComponents(ctx context.Context, log logrus.FieldLogger, traceID string) (*beaconComponents, error) {
	cache, err := a.initCache()
	if err != nil {
		return nil, fmt.Errorf("failed to init cache: %w", err)
	}

	metrics, err := a.initMetrics(traceID)
	if err != nil {
		return nil, fmt.Errorf("failed to init metrics: %w", err)
	}

	summary, err := a.initSummary(log, traceID)
	if err != nil {
		return nil, fmt.Errorf("failed to init summary: %w", err)
	}

	allSinks, err := a.initSinks(ctx, log, traceID)
	if err != nil {
		return nil, fmt.Errorf("failed to init sinks: %w", err)
	}

	return &beaconComponents{
		cache:   cache,
		metrics: metrics,
		summary: summary,
		sinks:   allSinks,
	}, nil
}

// createBeaconConfig creates the configuration for a beacon node.
func (a *Application) createBeaconConfig(address string) *ethereum.Config {
	config := ethereum.NewDefaultConfig()
	config.BeaconNodeAddress = address

	if a.config.NetworkName != "" {
		config.NetworkOverride = a.config.NetworkName
	}

	// Apply attestation subnet configuration if present.
	if a.config.AttestationSubnetCheck != nil {
		config.AttestationSubnetConfig.Enabled = a.config.AttestationSubnetCheck.Enabled
		config.AttestationSubnetConfig.MaxSubnets = 2

		if int(a.config.AttestationSubnetCheck.MaxSubnets) != 0 {
			config.AttestationSubnetConfig.MaxSubnets = int(a.config.AttestationSubnetCheck.MaxSubnets)
		}

		// Apply mismatch detection settings if provided
		if a.config.AttestationSubnetCheck.MismatchDetectionWindow != 0 {
			config.AttestationSubnetConfig.MismatchDetectionWindow = int(a.config.AttestationSubnetCheck.MismatchDetectionWindow)
		}

		if a.config.AttestationSubnetCheck.MismatchThreshold != 0 {
			config.AttestationSubnetConfig.MismatchThreshold = int(a.config.AttestationSubnetCheck.MismatchThreshold)
		}

		if a.config.AttestationSubnetCheck.MismatchCooldownSeconds != 0 {
			config.AttestationSubnetConfig.MismatchCooldownSeconds = int(a.config.AttestationSubnetCheck.MismatchCooldownSeconds)
		}

		if a.config.AttestationSubnetCheck.SubnetHighWaterMark != 0 {
			config.AttestationSubnetConfig.SubnetHighWaterMark = int(a.config.AttestationSubnetCheck.SubnetHighWaterMark)
		}
	}

	return config
}

// createTopicManager creates and configures a topic manager for the beacon node.
func (a *Application) createTopicManager(ctx context.Context, log logrus.FieldLogger, config *ethereum.Config) (ethereum.TopicManager, error) {
	// Log attestation subnet configuration
	if config.AttestationSubnetConfig.Enabled {
		log.WithFields(logrus.Fields{
			"max_subnets":               config.AttestationSubnetConfig.MaxSubnets,
			"mismatch_detection_window": config.AttestationSubnetConfig.MismatchDetectionWindow,
			"mismatch_threshold":        config.AttestationSubnetConfig.MismatchThreshold,
			"mismatch_cooldown_seconds": config.AttestationSubnetConfig.MismatchCooldownSeconds,
			"subnet_high_water_mark":    config.AttestationSubnetConfig.SubnetHighWaterMark,
		}).Info("Attestation subnet checking enabled")
	} else {
		log.Info("Attestation subnet checking disabled")
	}

	topicManager := ethereum.NewTopicManager(log, &ethereum.TopicConfig{
		AllTopics:               ethereum.GetDefaultAllTopics(),
		OptInTopics:             ethereum.GetOptInTopics(),
		AttestationEnabled:      config.AttestationSubnetConfig.Enabled,
		AttestationMaxSubnets:   config.AttestationSubnetConfig.MaxSubnets,
		MismatchDetectionWindow: config.AttestationSubnetConfig.MismatchDetectionWindow,
		MismatchThreshold:       config.AttestationSubnetConfig.MismatchThreshold,
		MismatchCooldown:        time.Duration(config.AttestationSubnetConfig.MismatchCooldownSeconds) * time.Second,
		SubnetHighWaterMark:     config.AttestationSubnetConfig.SubnetHighWaterMark,
	})

	// Check for attestation subnet participation if enabled
	if config.AttestationSubnetConfig.Enabled {
		identity := ethereum.NewNodeIdentity(log, config.BeaconNodeAddress, config.BeaconNodeHeaders)
		// Without known subnets single_attestation stays unsubscribed. The subnet
		// refresh resubscribes once it learns them.
		if err := identity.Start(ctx); err != nil {
			log.WithError(err).Warn("Failed to fetch node identity")
		} else if activeSubnets := identity.GetAttnets(); activeSubnets == nil {
			log.Warn("Node identity has unreadable attestation subnets")
		} else {
			topicManager.RegisterCondition(
				ethereum.TopicSingleAttestation,
				ethereum.CreateAttestationSubnetCondition(len(activeSubnets), config.AttestationSubnetConfig.MaxSubnets),
			)
			topicManager.SetAdvertisedSubnets(activeSubnets)
		}
	}

	return topicManager, nil
}

// initCache creates a new duplicate event cache.
func (a *Application) initCache() (*events.DuplicateCache, error) {
	return events.NewDuplicateCache(), nil
}

// initMetrics creates a new metrics instance for a beacon node.
func (a *Application) initMetrics(traceID string) (*events.Metrics, error) {
	return events.NewMetrics(
		strings.ReplaceAll(fmt.Sprintf("contributoor_%s", traceID), "-", "_"),
	), nil
}

// initSummary creates a new summary logger for a beacon node.
func (a *Application) initSummary(log logrus.FieldLogger, traceID string) (*events.Summary, error) {
	return events.NewSummary(log, traceID, 10*time.Second), nil
}

// RestartWithoutSingleAttestation restarts the beacon node without the single_attestation topic.
// It is used when the node reports attestations from subnets it does not advertise.
// Restarts within the topic manager's cooldown period are skipped.
func (b *BeaconNodeInstance) RestartWithoutSingleAttestation(ctx context.Context) error {
	_, err := b.restartWithoutSingleAttestation(ctx)

	return err
}

func (b *BeaconNodeInstance) restartWithoutSingleAttestation(ctx context.Context) (bool, error) {
	b.reconnectMutex.Lock()
	defer b.reconnectMutex.Unlock()

	// Check cooldown period from TopicManager configuration
	cooldownPeriod := 5 * time.Minute // default fallback
	if tm := b.topicManager(); tm != nil {
		cooldownPeriod = tm.GetCooldownPeriod()
	}

	if time.Since(b.lastReconnect) < cooldownPeriod {
		b.log.Debug("Skipping reconnection due to cooldown period")

		return false, nil
	}

	// Use a modified traceID so the restarted node is distinguishable.
	newTraceID := fmt.Sprintf("%s-nosub", b.traceID)

	restarted, err := b.restartLocked(ctx, newTraceID, []string{ethereum.TopicSingleAttestation})
	if restarted {
		b.lastReconnect = time.Now()
	}

	return restarted, err
}

// resubscribe restarts the beacon node so its topics are chosen again from the
// node's current attestation subnets.
func (b *BeaconNodeInstance) resubscribe(ctx context.Context) (bool, error) {
	b.reconnectMutex.Lock()
	defer b.reconnectMutex.Unlock()

	return b.restartLocked(ctx, b.traceID, nil)
}

// restartLocked replaces the beacon node with a new one subscribed to the
// topics left after excludedTopics. It must be called with reconnectMutex held.
//
// The replacement is built before the current node is touched, so when that
// fails the current node keeps running and restarted is false. Once the old
// node is stopped, the instance always points at the replacement, even when
// starting it fails, so the instance never holds a nil node. When restarted is
// true, a new monitoring goroutine has been started for the replacement.
func (b *BeaconNodeInstance) restartLocked(
	ctx context.Context,
	traceID string,
	excludedTopics []string,
) (restarted bool, err error) {
	log := b.log.WithField("trace_id", traceID)

	newInstance, err := b.app.createBeaconInstance(ctx, log, b.Address, traceID, excludedTopics)
	if err != nil {
		return false, fmt.Errorf("failed to create new beacon instance: %w", err)
	}

	log.Warn("Restarting beacon")

	// Stop the summary and monitoring goroutines of the old node.
	if b.summaryCancel != nil {
		b.summaryCancel()
	}

	close(b.stopMonitor)

	// Stopping the old node also stops its sinks, which flushes queued events.
	oldNode, _, oldCache := b.components()
	if err := oldNode.Stop(ctx); err != nil {
		log.WithError(err).Error("Failed to stop beacon node")
	}

	oldCache.Stop()
	newInstance.Cache.Start()

	b.mu.Lock()
	b.Node = newInstance.Node
	b.Metrics = newInstance.Metrics
	b.Summary = newInstance.Summary
	b.TopicManager = newInstance.TopicManager
	b.Sinks = newInstance.Sinks
	b.Cache = newInstance.Cache
	b.mu.Unlock()

	b.log = log
	b.traceID = traceID
	b.stopMonitor = make(chan struct{})
	b.summaryCancel = nil // Set when the summary starts.

	go b.app.monitorBeaconInstance(ctx, b)

	if err := newInstance.Node.Start(ctx); err != nil {
		return true, fmt.Errorf("failed to start new beacon node: %w", err)
	}

	log.Info("Restarted beacon node successfully")

	return true, nil
}

// generateBeaconTraceIDs generates unique trace IDs for beacon nodes based on their addresses.
func generateBeaconTraceIDs(addresses []string) ([]string, error) {
	if len(addresses) == 0 {
		return nil, errors.New("no addresses provided")
	}

	traceIDs := make([]string, len(addresses))
	uniqueIDs := make(map[string]bool)

	for i, address := range addresses {
		// Generate a hash of the address
		hash := sha256.Sum256([]byte(address))
		baseID := base64.URLEncoding.EncodeToString(hash[:])[:8]

		// Ensure uniqueness
		id := baseID
		counter := 1

		for uniqueIDs[id] {
			id = fmt.Sprintf("%s-%d", baseID, counter)
			counter++
		}

		uniqueIDs[id] = true
		traceIDs[i] = id
	}

	return traceIDs, nil
}
