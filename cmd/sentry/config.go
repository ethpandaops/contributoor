package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"strconv"

	"github.com/ethpandaops/contributoor/pkg/config/v1"
	"github.com/pkg/errors"
	"github.com/urfave/cli/v2"
)

// applyConfigOverridesFromFlags applies CLI flags to the config if they are set.
func applyConfigOverridesFromFlags(cfg *config.Config, c *cli.Context) error {
	// Apply network configuration
	if err := applyNetworkConfig(cfg, c); err != nil {
		return err
	}

	// Apply service addresses
	applyServiceAddresses(cfg, c)

	// Apply logging configuration
	applyLoggingConfig(cfg, c)

	// Apply output server configuration
	if err := applyOutputServerConfig(cfg, c); err != nil {
		return err
	}

	// Apply contributoor directory
	applyContributoorDirectory(cfg, c)

	// Apply attestation subnet configuration
	if err := applyAttestationSubnetConfig(cfg, c); err != nil {
		return err
	}

	return nil
}

// applyNetworkConfig applies network configuration from env and CLI.
func applyNetworkConfig(cfg *config.Config, c *cli.Context) error {
	if network := os.Getenv("CONTRIBUTOOR_NETWORK"); network != "" {
		log.Infof("Setting network from env to %s", network)

		if err := cfg.SetNetwork(network); err != nil {
			return errors.Wrap(err, "failed to set network from env")
		}
	}

	if c.String(flagNetwork) != "" {
		log.Infof("Overriding network from CLI to %s", c.String(flagNetwork))

		if err := cfg.SetNetwork(c.String(flagNetwork)); err != nil {
			return errors.Wrap(err, "failed to set network from cli")
		}
	}

	return nil
}

// applyServiceAddresses applies service address configurations.
func applyServiceAddresses(cfg *config.Config, c *cli.Context) {
	// Beacon node address
	if addr := os.Getenv("CONTRIBUTOOR_BEACON_NODE_ADDRESS"); addr != "" {
		log.Infof("Setting beacon node address from env")
		cfg.SetBeaconNodeAddress(addr)
	}

	if c.String(flagBeaconNodeAddress) != "" {
		log.Infof("Overriding beacon node address from CLI")
		cfg.SetBeaconNodeAddress(c.String(flagBeaconNodeAddress))
	}

	// Metrics address
	if addr := os.Getenv("CONTRIBUTOOR_METRICS_ADDRESS"); addr != "" {
		log.Infof("Setting metrics address from env to %s", addr)
		cfg.SetMetricsAddress(addr)
	}

	if c.String(flagMetricsAddress) != "" {
		log.Infof("Overriding metrics address from CLI to %s", c.String(flagMetricsAddress))
		cfg.SetMetricsAddress(c.String(flagMetricsAddress))
	}

	// Health check address
	if addr := os.Getenv("CONTRIBUTOOR_HEALTH_CHECK_ADDRESS"); addr != "" {
		log.Infof("Setting health check address from env to %s", addr)
		cfg.SetHealthCheckAddress(addr)
	}

	if c.String(flagHealthCheckAddress) != "" {
		log.Infof("Overriding health check address from CLI to %s", c.String(flagHealthCheckAddress))
		cfg.SetHealthCheckAddress(c.String(flagHealthCheckAddress))
	}
}

// applyLoggingConfig applies logging configuration.
func applyLoggingConfig(cfg *config.Config, c *cli.Context) {
	if level := os.Getenv("CONTRIBUTOOR_LOG_LEVEL"); level != "" {
		log.Infof("Setting log level from env to %s", level)
		cfg.SetLogLevel(level)
	}

	if c.String(flagLogLevel) != "" {
		log.Infof("Overriding log level from CLI to %s", c.String(flagLogLevel))
		cfg.SetLogLevel(c.String(flagLogLevel))
	}
}

// applyOutputServerConfig applies output server configuration.
func applyOutputServerConfig(cfg *config.Config, c *cli.Context) error {
	// Address
	if addr := os.Getenv("CONTRIBUTOOR_OUTPUT_SERVER_ADDRESS"); addr != "" {
		log.Infof("Setting output server address from env")
		cfg.SetOutputServerAddress(addr)
	}

	if c.String(flagOutputServerAddress) != "" {
		log.Infof("Overriding output server address from CLI")
		cfg.SetOutputServerAddress(c.String(flagOutputServerAddress))
	}

	// Credentials
	if err := applyOutputServerCredentials(cfg, c); err != nil {
		return err
	}

	// TLS
	return applyOutputServerTLS(cfg, c)
}

// applyOutputServerCredentials applies output server credentials.
func applyOutputServerCredentials(cfg *config.Config, c *cli.Context) error {
	var (
		username = os.Getenv("CONTRIBUTOOR_USERNAME")
		password = os.Getenv("CONTRIBUTOOR_PASSWORD")
	)

	if username != "" || password != "" {
		log.Infof("Setting output server credentials from env")
		cfg.SetOutputServerCredentials(
			base64.StdEncoding.EncodeToString(
				fmt.Appendf(nil, "%s:%s", username, password),
			),
		)
	}

	// CLI flags override env vars for credentials
	if c.String(flagUsername) != "" || c.String(flagPassword) != "" {
		log.Infof("Overriding output server credentials from CLI")

		if c.String(flagPassword) != "" {
			log.Warn("The --password flag is visible to other local users in the process list; prefer CONTRIBUTOOR_PASSWORD")
		}

		cfg.SetOutputServerCredentials(
			base64.StdEncoding.EncodeToString(
				fmt.Appendf(nil, "%s:%s", c.String(flagUsername), c.String(flagPassword)),
			),
		)
	}

	return nil
}

// applyOutputServerTLS applies output server TLS configuration.
func applyOutputServerTLS(cfg *config.Config, c *cli.Context) error {
	if tls := os.Getenv("CONTRIBUTOOR_OUTPUT_SERVER_TLS"); tls != "" {
		log.Infof("Setting output server tls from env to %s", tls)

		tlsBool, err := strconv.ParseBool(tls)
		if err != nil {
			return errors.Wrap(err, "failed to parse output server tls env var")
		}

		cfg.SetOutputServerTLS(tlsBool)
	}

	if c.String(flagOutputServerTLS) != "" {
		log.Infof("Overriding output server tls from CLI to %s", c.String(flagOutputServerTLS))

		tls, err := strconv.ParseBool(c.String(flagOutputServerTLS))
		if err != nil {
			return errors.Wrap(err, "failed to parse output server tls flag")
		}

		cfg.SetOutputServerTLS(tls)
	}

	return nil
}

// applyContributoorDirectory applies contributoor directory configuration.
func applyContributoorDirectory(cfg *config.Config, c *cli.Context) {
	if dir := os.Getenv("CONTRIBUTOOR_DIRECTORY"); dir != "" {
		log.Infof("Setting contributoor directory from env to %s", dir)
		cfg.ContributoorDirectory = dir
	}

	if c.String(flagContributoorDirectory) != "" {
		log.Infof("Overriding contributoor directory from CLI to %s", c.String(flagContributoorDirectory))
		cfg.ContributoorDirectory = c.String(flagContributoorDirectory)
	}
}

// applyAttestationSubnetConfig applies attestation subnet configuration.
func applyAttestationSubnetConfig(cfg *config.Config, c *cli.Context) error {
	// Handle enabled flag from env
	if enabled := os.Getenv("CONTRIBUTOOR_ATTESTATION_SUBNET_CHECK_ENABLED"); enabled != "" {
		log.Infof("Setting attestation subnet check enabled from env to %s", enabled)

		enabledBool, err := strconv.ParseBool(enabled)
		if err != nil {
			return errors.Wrap(err, "failed to parse attestation subnet check enabled env var")
		}

		if cfg.AttestationSubnetCheck == nil {
			cfg.AttestationSubnetCheck = &config.AttestationSubnetCheck{}
		}

		cfg.AttestationSubnetCheck.Enabled = enabledBool
		cfg.AttestationSubnetCheck.MaxSubnets = 2
	}

	// Handle max subnets from env
	if maxSubnets := os.Getenv("CONTRIBUTOOR_ATTESTATION_SUBNET_MAX_SUBNETS"); maxSubnets != "" {
		log.Infof("Setting attestation subnet max subnets from env to %s", maxSubnets)

		maxSubnetsInt, err := strconv.ParseUint(maxSubnets, 10, 32)
		if err != nil {
			return errors.Wrap(err, "failed to parse attestation subnet max subnets env var")
		}

		if cfg.AttestationSubnetCheck == nil {
			cfg.AttestationSubnetCheck = &config.AttestationSubnetCheck{}
		}

		cfg.AttestationSubnetCheck.MaxSubnets = uint32(maxSubnetsInt)
	}

	// CLI flag overrides env var for enabled
	if c.Bool(flagAttestationSubnetCheckEnabled) {
		log.Infof("Setting attestation subnet check enabled from CLI to true")

		if cfg.AttestationSubnetCheck == nil {
			cfg.AttestationSubnetCheck = &config.AttestationSubnetCheck{}
		}

		cfg.AttestationSubnetCheck.Enabled = true
	}

	// CLI flag overrides env var for max subnets
	if c.Int(flagAttestationSubnetMaxSubnets) >= 0 { // -1 means not set
		log.Infof("Setting attestation subnet max subnets from CLI to %d", c.Int(flagAttestationSubnetMaxSubnets))

		if cfg.AttestationSubnetCheck == nil {
			cfg.AttestationSubnetCheck = &config.AttestationSubnetCheck{}
		}

		cfg.AttestationSubnetCheck.MaxSubnets = uint32(c.Int(flagAttestationSubnetMaxSubnets)) //nolint:gosec // conversion fine.
	}

	// Handle mismatch detection window
	if err := applyMismatchDetectionWindow(cfg, c); err != nil {
		return err
	}

	// Handle mismatch threshold
	if err := applyMismatchThreshold(cfg, c); err != nil {
		return err
	}

	// Handle mismatch cooldown
	if err := applyMismatchCooldown(cfg, c); err != nil {
		return err
	}

	// Handle subnet high water mark
	if err := applySubnetHighWaterMark(cfg, c); err != nil {
		return err
	}

	return nil
}

// applyMismatchDetectionWindow applies mismatch detection window configuration.
func applyMismatchDetectionWindow(cfg *config.Config, c *cli.Context) error {
	// Handle env var
	if window := os.Getenv("CONTRIBUTOOR_ATTESTATION_SUBNET_MISMATCH_DETECTION_WINDOW"); window != "" {
		log.Infof("Setting attestation subnet mismatch detection window from env to %s", window)

		windowInt, err := strconv.ParseUint(window, 10, 32)
		if err != nil {
			return errors.Wrap(err, "failed to parse attestation subnet mismatch detection window env var")
		}

		if cfg.AttestationSubnetCheck == nil {
			cfg.AttestationSubnetCheck = &config.AttestationSubnetCheck{}
		}

		cfg.AttestationSubnetCheck.MismatchDetectionWindow = uint32(windowInt)
	}

	// CLI flag overrides env var
	if c.Int(flagAttestationSubnetMismatchDetectionWin) >= 0 { // -1 means not set
		log.Infof("Setting attestation subnet mismatch detection window from CLI to %d", c.Int(flagAttestationSubnetMismatchDetectionWin))

		if cfg.AttestationSubnetCheck == nil {
			cfg.AttestationSubnetCheck = &config.AttestationSubnetCheck{}
		}

		cfg.AttestationSubnetCheck.MismatchDetectionWindow = uint32(c.Int(flagAttestationSubnetMismatchDetectionWin)) //nolint:gosec // conversion fine.
	}

	return nil
}

// applyMismatchThreshold applies mismatch threshold configuration.
func applyMismatchThreshold(cfg *config.Config, c *cli.Context) error {
	// Handle env var
	if threshold := os.Getenv("CONTRIBUTOOR_ATTESTATION_SUBNET_MISMATCH_THRESHOLD"); threshold != "" {
		log.Infof("Setting attestation subnet mismatch threshold from env to %s", threshold)

		thresholdInt, err := strconv.ParseUint(threshold, 10, 32)
		if err != nil {
			return errors.Wrap(err, "failed to parse attestation subnet mismatch threshold env var")
		}

		if cfg.AttestationSubnetCheck == nil {
			cfg.AttestationSubnetCheck = &config.AttestationSubnetCheck{}
		}

		cfg.AttestationSubnetCheck.MismatchThreshold = uint32(thresholdInt)
	}

	// CLI flag overrides env var
	if c.Int(flagAttestationSubnetMismatchThreshold) >= 0 { // -1 means not set
		log.Infof("Setting attestation subnet mismatch threshold from CLI to %d", c.Int(flagAttestationSubnetMismatchThreshold))

		if cfg.AttestationSubnetCheck == nil {
			cfg.AttestationSubnetCheck = &config.AttestationSubnetCheck{}
		}

		cfg.AttestationSubnetCheck.MismatchThreshold = uint32(c.Int(flagAttestationSubnetMismatchThreshold)) //nolint:gosec // conversion fine.
	}

	return nil
}

// applyMismatchCooldown applies mismatch cooldown configuration.
func applyMismatchCooldown(cfg *config.Config, c *cli.Context) error {
	// Handle env var
	if cooldown := os.Getenv("CONTRIBUTOOR_ATTESTATION_SUBNET_MISMATCH_COOLDOWN_SECONDS"); cooldown != "" {
		log.Infof("Setting attestation subnet mismatch cooldown from env to %s seconds", cooldown)

		cooldownInt, err := strconv.ParseUint(cooldown, 10, 32)
		if err != nil {
			return errors.Wrap(err, "failed to parse attestation subnet mismatch cooldown env var")
		}

		if cfg.AttestationSubnetCheck == nil {
			cfg.AttestationSubnetCheck = &config.AttestationSubnetCheck{}
		}

		cfg.AttestationSubnetCheck.MismatchCooldownSeconds = uint32(cooldownInt)
	}

	// CLI flag overrides env var
	if c.Int(flagAttestationSubnetMismatchCooldownSecs) >= 0 { // -1 means not set
		log.Infof("Setting attestation subnet mismatch cooldown from CLI to %d seconds", c.Int(flagAttestationSubnetMismatchCooldownSecs))

		if cfg.AttestationSubnetCheck == nil {
			cfg.AttestationSubnetCheck = &config.AttestationSubnetCheck{}
		}

		cfg.AttestationSubnetCheck.MismatchCooldownSeconds = uint32(c.Int(flagAttestationSubnetMismatchCooldownSecs)) //nolint:gosec // conversion fine.
	}

	return nil
}

// applySubnetHighWaterMark applies subnet high water mark configuration.
func applySubnetHighWaterMark(cfg *config.Config, c *cli.Context) error {
	// Handle env var
	if watermark := os.Getenv("CONTRIBUTOOR_ATTESTATION_SUBNET_HIGH_WATER_MARK"); watermark != "" {
		log.Infof("Setting attestation subnet high water mark from env to %s", watermark)

		watermarkInt, err := strconv.ParseUint(watermark, 10, 32)
		if err != nil {
			return errors.Wrap(err, "failed to parse attestation subnet high water mark env var")
		}

		if cfg.AttestationSubnetCheck == nil {
			cfg.AttestationSubnetCheck = &config.AttestationSubnetCheck{}
		}

		cfg.AttestationSubnetCheck.SubnetHighWaterMark = uint32(watermarkInt)
	}

	// CLI flag overrides env var
	if c.Int(flagAttestationSubnetHighWaterMark) >= 0 { // -1 means not set
		log.Infof("Setting attestation subnet high water mark from CLI to %d", c.Int(flagAttestationSubnetHighWaterMark))

		if cfg.AttestationSubnetCheck == nil {
			cfg.AttestationSubnetCheck = &config.AttestationSubnetCheck{}
		}

		cfg.AttestationSubnetCheck.SubnetHighWaterMark = uint32(c.Int(flagAttestationSubnetHighWaterMark)) //nolint:gosec // conversion fine.
	}

	return nil
}
