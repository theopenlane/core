package gala

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/samber/lo"
	"github.com/theopenlane/logx"
)

const (
	// metricLabelTopic is the metrics label carrying the topic name
	metricLabelTopic = "topic"
	// metricLabelListener is the metrics label carrying the listener definition name
	metricLabelListener = "listener"
	// metricLabelOperation is the metrics label carrying the payload operation
	metricLabelOperation = "operation"
	// metricLabelQueue is the metrics label carrying the river queue name
	metricLabelQueue = "queue"
)

const (
	// queueWaitBucketStart is the smallest queue wait bucket in seconds
	queueWaitBucketStart = 0.05
	// queueWaitBucketFactor is the growth factor between queue wait buckets
	queueWaitBucketFactor = 2
	// queueWaitBucketCount puts the largest queue wait bucket near 27 minutes, past the default job timeout
	queueWaitBucketCount = 16
	// queueBacklogTimeout bounds the backlog count query run on each metrics scrape
	queueBacklogTimeout = 5 * time.Second
	// queueBacklogQuery counts jobs ready to run that no worker has picked up, per queue
	queueBacklogQuery = `SELECT queue, count(*) FROM river_job WHERE state = 'available' AND queue = ANY($1) GROUP BY queue`
)

// listenerMetricLabels are the labels applied to every gala listener collector
var listenerMetricLabels = []string{metricLabelTopic, metricLabelListener, metricLabelOperation}

// listener delivery collectors, registered automatically by promauto
var (
	listenerDeliveries = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "gala_listener_deliveries_total",
			Help: "Number of gala listener deliveries",
		},
		listenerMetricLabels,
	)
	listenerFailures = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "gala_listener_failures_total",
			Help: "Number of failed gala listener deliveries",
		},
		listenerMetricLabels,
	)
	listenerDuration = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name: "gala_listener_duration_seconds",
			Help: "Time in seconds per gala listener delivery",
		},
		listenerMetricLabels,
	)
)

// durable job collectors, registered automatically by promauto
var (
	jobQueueWait = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "gala_job_queue_wait_seconds",
			Help:    "Time in seconds a durable gala job waited past its scheduled time before a worker started it",
			Buckets: prometheus.ExponentialBuckets(queueWaitBucketStart, queueWaitBucketFactor, queueWaitBucketCount),
		},
		[]string{metricLabelQueue},
	)
	jobsInFlight = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "gala_jobs_in_flight",
			Help: "Number of durable gala jobs executing in this process",
		},
		[]string{metricLabelQueue},
	)
)

// queueBacklog is one row of the backlog count query
type queueBacklog struct {
	Queue     string
	Available int64
}

// queueBacklogCollector implements prometheus.Collector to expose the durable queue backlog at scrape time;
// the count is database-wide, so every process sharing the queues reports the same value
type queueBacklogCollector struct {
	pool      *pgxpool.Pool
	queues    []string
	available *prometheus.Desc
}

// newQueueBacklogCollector creates a collector that counts available jobs for the given queues on each scrape
func newQueueBacklogCollector(pool *pgxpool.Pool, queues []string) *queueBacklogCollector {
	return &queueBacklogCollector{
		pool:      pool,
		queues:    queues,
		available: prometheus.NewDesc("gala_queue_available_jobs", "Number of durable gala jobs ready to run and not yet picked up by a worker", []string{metricLabelQueue}, nil),
	}
}

// Describe sends descriptor metadata to the channel
func (c *queueBacklogCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.available
}

// Collect counts available jobs per queue and sends metrics to the channel; a failed count emits nothing
func (c *queueBacklogCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), queueBacklogTimeout)
	defer cancel()

	rows, err := c.pool.Query(ctx, queueBacklogQuery, c.queues)
	if err != nil {
		logx.FromContext(ctx).Warn().Err(err).Msg("failed to query gala queue backlog")

		return
	}

	backlog, err := pgx.CollectRows(rows, pgx.RowToStructByPos[queueBacklog])
	if err != nil {
		logx.FromContext(ctx).Warn().Err(err).Msg("failed to read gala queue backlog")

		return
	}

	available := lo.SliceToMap(backlog, func(row queueBacklog) (string, int64) {
		return row.Queue, row.Available
	})

	for _, queue := range c.queues {
		ch <- prometheus.MustNewConstMetric(c.available, prometheus.GaugeValue, float64(available[queue]), queue)
	}
}
