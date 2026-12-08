package events

import (
	"errors"

	"github.com/prometheus/client_golang/prometheus"
)

// Metrics is the metrics for the events package.
type Metrics struct {
	decoratedEventTotal *prometheus.CounterVec
}

// NewMetrics creates a new Metrics instance.
func NewMetrics(namespace string) *Metrics {
	m := &Metrics{
		decoratedEventTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "decorated_event_total",
			Help:      "Total number of decorated events received",
		}, []string{"type", "network_id"}),
	}

	// A restarted beacon reuses its namespace, so keep counting on the collector
	// that is already registered instead of panicking.
	if err := prometheus.Register(m.decoratedEventTotal); err != nil {
		var registered prometheus.AlreadyRegisteredError
		if !errors.As(err, &registered) {
			panic(err)
		}

		existing, ok := registered.ExistingCollector.(*prometheus.CounterVec)
		if !ok {
			panic(err)
		}

		m.decoratedEventTotal = existing
	}

	return m
}

// AddDecoratedEvent adds a decorated event to the metrics.
func (m *Metrics) AddDecoratedEvent(count int, eventType, networkID string) {
	m.decoratedEventTotal.WithLabelValues(eventType, networkID).Add(float64(count))
}
