// Copyright (c) 2026 Sidero Labs, Inc.
//
// Use of this software is governed by the Business Source License
// included in the LICENSE file.

package server_test

import (
	"context"
	"net"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/siderolabs/discovery-service/internal/limiter"
	"github.com/siderolabs/discovery-service/pkg/server"
)

type dummyServerStream struct {
	grpc.ServerStream

	ctx context.Context //nolint:containedctx
}

func (s dummyServerStream) Context() context.Context {
	return s.ctx
}

func TestRateLimitBoundedWait(t *testing.T) {
	t.Parallel()

	ctx := peer.NewContext(t.Context(), &peer.Peer{
		Addr: &net.TCPAddr{
			IP:   net.ParseIP("192.0.2.1"),
			Port: 12345,
		},
	})

	unaryLimiter := limiter.NewIPRateLimiter(rate.Limit(1.0/120.0), 1)
	unaryInterceptor := server.RateLimitUnaryServerInterceptor(unaryLimiter)

	_, err := unaryInterceptor(ctx, nil, &grpc.UnaryServerInfo{}, func(context.Context, any) (any, error) {
		return struct{}{}, nil
	})
	require.NoError(t, err)

	_, err = unaryInterceptor(ctx, nil, &grpc.UnaryServerInfo{}, func(context.Context, any) (any, error) {
		return struct{}{}, nil
	})
	require.Equal(t, codes.ResourceExhausted, status.Code(err))

	streamLimiter := limiter.NewIPRateLimiter(rate.Limit(1.0/120.0), 1)
	streamInterceptor := server.RateLimitStreamServerInterceptor(streamLimiter)
	ss := dummyServerStream{ctx: ctx}

	err = streamInterceptor(nil, ss, &grpc.StreamServerInfo{}, func(any, grpc.ServerStream) error {
		return nil
	})
	require.NoError(t, err)

	err = streamInterceptor(nil, ss, &grpc.StreamServerInfo{}, func(any, grpc.ServerStream) error {
		return nil
	})
	require.Equal(t, codes.ResourceExhausted, status.Code(err))
}
