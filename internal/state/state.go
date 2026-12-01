// Copyright (c) 2026 Sidero Labs, Inc.
//
// Use of this software is governed by the Business Source License
// included in the LICENSE file.

// Package state implements server state with clusters, affiliates, subscriptions, etc.
package state

import (
	"context"
	"time"

	prom "github.com/prometheus/client_golang/prometheus"
	"github.com/siderolabs/gen/concurrent"
	"go.uber.org/zap"
)

// State keeps the discovery service state.
type State struct {
	clusters *concurrent.HashTrieMap[string, *Cluster]
	logger   *zap.Logger

	mClustersDesc      *prom.Desc
	mAffiliatesDesc    *prom.Desc
	mEndpointsDesc     *prom.Desc
	mSubscriptionsDesc *prom.Desc
	mGCRuns            prom.Counter
	mGCClusters        prom.Counter
	mGCAffiliates      prom.Counter
}

// NewState create new instance of State.
func NewState(logger *zap.Logger) *State {
	return &State{
		clusters: concurrent.NewHashTrieMap[string, *Cluster](),
		logger:   logger,
		mClustersDesc: prom.NewDesc(
			"discovery_state_clusters",
			"The current number of clusters in the state.",
			nil, nil,
		),
		mAffiliatesDesc: prom.NewDesc(
			"discovery_state_affiliates",
			"The current number of affiliates in the state.",
			nil, nil,
		),
		mEndpointsDesc: prom.NewDesc(
			"discovery_state_endpoints",
			"The current number of endpoints in the state.",
			nil, nil,
		),
		mSubscriptionsDesc: prom.NewDesc(
			"discovery_state_subscriptions",
			"The current number of subscriptions in the state.",
			nil, nil,
		),
		mGCRuns: prom.NewCounter(prom.CounterOpts{
			Name: "discovery_state_gc_runs_total",
			Help: "The number of GC runs.",
		}),
		mGCClusters: prom.NewCounter(prom.CounterOpts{
			Name: "discovery_state_gc_clusters_total",
			Help: "The total number of GC'ed clusters.",
		}),
		mGCAffiliates: prom.NewCounter(prom.CounterOpts{
			Name: "discovery_state_gc_affiliates_total",
			Help: "The total number of GC'ed affiliates.",
		}),
	}
}

// LookupCluster returns cluster by ID without creating it.
func (state *State) LookupCluster(id string) (*Cluster, bool) {
	return state.clusters.Load(id)
}

// GetCluster returns cluster by ID, creating it if needed.
func (state *State) GetCluster(id string) *Cluster {
	if cluster, ok := state.clusters.Load(id); ok {
		return cluster
	}

	cluster, loaded := state.clusters.LoadOrStore(id, NewCluster(id))
	if !loaded {
		state.logger.Debug("cluster created", zap.String("cluster_id", id))
	}

	return cluster
}

// GarbageCollect recursively each cluster, and remove empty clusters.
func (state *State) GarbageCollect(now time.Time) (removedClusters, removedAffiliates int) {
	for key, cluster := range state.clusters.All() {
		ra, empty := cluster.GarbageCollect(now)
		removedAffiliates += ra

		if empty {
			state.clusters.CompareAndDelete(key, cluster)
			state.logger.Debug("cluster removed", zap.String("cluster_id", key))

			removedClusters++
		}
	}

	state.mGCRuns.Inc()
	state.mGCClusters.Add(float64(removedClusters))
	state.mGCAffiliates.Add(float64(removedAffiliates))

	return removedClusters, removedAffiliates
}

// RunGC runs the garbage collection on interval.
func (state *State) RunGC(ctx context.Context, logger *zap.Logger, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for ctx.Err() == nil {
		removedClusters, removedAffiliates := state.GarbageCollect(time.Now())
		clusters, affiliates, endpoints, subscriptions := state.stats()

		logFunc := logger.Debug
		if removedClusters > 0 || removedAffiliates > 0 {
			logFunc = logger.Info
		}

		logFunc(
			"garbage collection run",
			zap.Int("removed_clusters", removedClusters),
			zap.Int("removed_affiliates", removedAffiliates),
			zap.Int("current_clusters", clusters),
			zap.Int("current_affiliates", affiliates),
			zap.Int("current_endpoints", endpoints),
			zap.Int("current_subscriptions", subscriptions),
		)

		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}

// Stats is a snapshot of the current state counters.
type Stats struct {
	Affiliates int `json:"affiliates"`
}

// Stats returns a snapshot of the current state counters.
func (state *State) Stats() Stats {
	_, a, _, _ := state.stats() //nolint:dogsled // We only need affiliates count for now.

	return Stats{Affiliates: a}
}

func (state *State) stats() (clusters, affiliates, endpoints, subscriptions int) {
	for _, cluster := range state.clusters.All() {
		clusters++

		a, e, s := cluster.stats()
		affiliates += a
		endpoints += e
		subscriptions += s
	}

	return clusters, affiliates, endpoints, subscriptions
}

// Describe implements prom.Collector interface.
func (state *State) Describe(ch chan<- *prom.Desc) {
	prom.DescribeByCollect(state, ch)
}

// Collect implements prom.Collector interface.
func (state *State) Collect(ch chan<- prom.Metric) {
	clusters, affiliates, endpoints, subscriptions := state.stats()

	for _, metric := range []prom.Metric{
		prom.MustNewConstMetric(state.mClustersDesc, prom.GaugeValue, float64(clusters)),
		prom.MustNewConstMetric(state.mAffiliatesDesc, prom.GaugeValue, float64(affiliates)),
		prom.MustNewConstMetric(state.mEndpointsDesc, prom.GaugeValue, float64(endpoints)),
		prom.MustNewConstMetric(state.mSubscriptionsDesc, prom.GaugeValue, float64(subscriptions)),
		state.mGCRuns,
		state.mGCClusters,
		state.mGCAffiliates,
	} {
		ch <- metric
	}
}

// Check interfaces.
var (
	_ prom.Collector = (*State)(nil)
)
