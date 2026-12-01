// Copyright (c) 2026 Sidero Labs, Inc.
//
// Use of this software is governed by the Business Source License
// included in the LICENSE file.

package server

import (
	"context"
	"time"

	"github.com/siderolabs/gen/value"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/siderolabs/discovery-service/internal/limiter"
)

const maxRateLimitWait = time.Minute

func pause(ctx context.Context, limiter *limiter.IPRateLimiter) error {
	iPAddr := PeerAddress(ctx)
	if !value.IsZero(iPAddr) {
		limit := limiter.Get(iPAddr)

		waitCtx, cancel := context.WithTimeout(ctx, maxRateLimitWait)
		defer cancel()

		err := limit.Wait(waitCtx)
		if err != nil {
			return status.Error(codes.ResourceExhausted, "rate limit exceeds request timeout")
		}
	}

	return nil
}

// RateLimitUnaryServerInterceptor limits Unary PRCs from an IPAdress.
func RateLimitUnaryServerInterceptor(limiter *limiter.IPRateLimiter) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		err = pause(ctx, limiter)
		if err != nil {
			return resp, err
		}

		return handler(ctx, req)
	}
}

// RateLimitStreamServerInterceptor limits Stream PRCs from an IPAdress.
func RateLimitStreamServerInterceptor(limiter *limiter.IPRateLimiter) grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		ctx := ss.Context()

		err := pause(ctx, limiter)
		if err != nil {
			return err
		}

		return handler(srv, ss)
	}
}
