package application

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/pprof"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// startMetricsServer starts the Prometheus metrics server if configured.
func (a *Application) startMetricsServer() error {
	if a.config.MetricsAddress == "" {
		a.log.Info("Metrics server disabled")

		return nil
	}

	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())

	server, err := a.startServer("metrics", a.config.MetricsAddress, mux)
	if err != nil {
		return err
	}

	a.servers.metricsServer = server

	return nil
}

// startPProfServer starts the pprof debug server if configured.
func (a *Application) startPProfServer() error {
	if a.config.PprofAddress == "" {
		a.log.Info("PProf server disabled")

		return nil
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	server, err := a.startServer("pprof", a.config.PprofAddress, mux)
	if err != nil {
		return err
	}

	a.servers.pprofServer = server

	return nil
}

// startHealthCheckServer starts the health check server if configured.
func (a *Application) startHealthCheckServer() error {
	if a.config.HealthCheckAddress == "" {
		a.log.Info("Health check server disabled")

		return nil
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", a.handleHealthCheck)

	server, err := a.startServer("health check", a.config.HealthCheckAddress, mux)
	if err != nil {
		return err
	}

	a.servers.healthCheckServer = server

	return nil
}

// startServer binds the address before returning, so a port that is already
// in use fails Start instead of only being logged, then serves in the background.
func (a *Application) startServer(name, address string, handler http.Handler) (*http.Server, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, fmt.Errorf("failed to listen on %s for %s server: %w", address, name, err)
	}

	// No write timeout: pprof profiles stream for 30 seconds by default.
	server := &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	a.log.WithField("address", address).Infof("Starting %s server", name)

	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			a.log.WithError(err).Errorf("%s server stopped", name)
		}
	}()

	return server, nil
}

// stopServers gracefully shuts down all HTTP servers.
func (a *Application) stopServers(ctx context.Context) {
	// Shutdown metrics server
	if a.servers.metricsServer != nil {
		a.log.Debug("Shutting down metrics server")

		if err := a.servers.metricsServer.Shutdown(ctx); err != nil {
			a.log.WithError(err).Error("Failed to gracefully shutdown metrics server")
		}
	}

	// Shutdown pprof server
	if a.servers.pprofServer != nil {
		a.log.Debug("Shutting down pprof server")

		if err := a.servers.pprofServer.Shutdown(ctx); err != nil {
			a.log.WithError(err).Error("Failed to gracefully shutdown pprof server")
		}
	}

	// Shutdown health check server
	if a.servers.healthCheckServer != nil {
		a.log.Debug("Shutting down health check server")

		if err := a.servers.healthCheckServer.Shutdown(ctx); err != nil {
			a.log.WithError(err).Error("Failed to gracefully shutdown health check server")
		}
	}
}

// Servers returns the server manager for testing purposes.
func (a *Application) Servers() *ServerManager {
	return a.servers
}
