// Copyright (c) 2026 Sidero Labs, Inc.
//
// Use of this software is governed by the Business Source License
// included in the LICENSE file.

package server_test

import (
	"context"
	"strings"
	"testing"

	"github.com/siderolabs/discovery-api/api/v1alpha1/server/pb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
	"google.golang.org/grpc"

	"github.com/siderolabs/discovery-service/pkg/limits"
	"github.com/siderolabs/discovery-service/pkg/server"
)

func TestUnaryRequestLoggerTruncatesLongFields(t *testing.T) {
	t.Parallel()

	core, logs := observer.New(zapcore.InfoLevel)
	logger := zap.New(core)
	interceptor := server.UnaryRequestLogger(logger)

	longClusterID := strings.Repeat("a", limits.ClusterIDMax+10)
	longClientVersion := strings.Repeat("b", limits.ClusterIDMax+10)

	_, err := interceptor(
		t.Context(),
		&pb.HelloRequest{
			ClusterId:     longClusterID,
			ClientVersion: longClientVersion,
		},
		&grpc.UnaryServerInfo{FullMethod: "/sidero.discovery.server.Cluster/Hello"},
		func(context.Context, any) (any, error) {
			return &pb.HelloResponse{}, nil
		},
	)
	require.NoError(t, err)

	entries := logs.All()
	require.Len(t, entries, 1)

	fields := entries[0].ContextMap()
	assert.Equal(t, strings.Repeat("a", limits.ClusterIDMax)+"...", fields["cluster_id"])
	assert.Equal(t, strings.Repeat("b", limits.ClusterIDMax)+"...", fields["client_version"])
}
