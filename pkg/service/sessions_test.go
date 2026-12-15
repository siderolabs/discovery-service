// Copyright (c) 2026 Sidero Labs, Inc.
//
// Use of this software is governed by the Business Source License
// included in the LICENSE file.

package service_test

import (
	"bufio"
	"context"
	"crypto/aes"
	"crypto/tls"
	"math"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"testing"
	"time"

	clientpb "github.com/siderolabs/discovery-api/api/v1alpha1/client/pb"
	"github.com/siderolabs/discovery-client/pkg/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/siderolabs/discovery-service/internal/testcert"
	"github.com/siderolabs/discovery-service/pkg/service"
)

const (
	// sessionsEndpointEnv and sessionsCountEnv turn the test binary into the client side of
	// measureWatchSessions, see TestWatchSessionsClients.
	sessionsEndpointEnv = "DISCOVERY_SESSIONS_ENDPOINT"
	sessionsCountEnv    = "DISCOVERY_SESSIONS_COUNT"

	// clusterSize is the number of nodes per simulated cluster.
	clusterSize = 10

	// what one connected Talos node may cost the service at most, see TestWatchSessionCost;
	// measured at 4 goroutines and 20.7 KiB (20.9 KiB under -race) on v1.1.4 and after.
	maxGoroutinesPerSession = 4
	maxHeapPerSession       = 24 << 10
)

// TestWatchSessionCost guards what each connected Talos node, holding a Watch stream open, costs
// the service.
func TestWatchSessionCost(t *testing.T) {
	heap, goroutines := measureWatchSessions(t, 1000)

	t.Logf("per session: %.0f B live heap, %.2f goroutines", heap, goroutines)

	// rounded: the service also runs a few goroutines for all sessions together
	assert.LessOrEqual(t, math.Round(goroutines), float64(maxGoroutinesPerSession), "goroutines per session")
	assert.LessOrEqual(t, heap, float64(maxHeapPerSession), "live heap bytes per session")
}

// BenchmarkWatchSessions reports what each connected Talos node, holding a Watch stream open,
// costs the service; ns/op is the time to bring the whole fleet up.
func BenchmarkWatchSessions(b *testing.B) {
	for _, sessions := range []int{1000, 10000, 20000} {
		b.Run("sessions="+strconv.Itoa(sessions), func(b *testing.B) {
			var heap, goroutines float64

			for b.Loop() {
				heap, goroutines = measureWatchSessions(b, sessions)
			}

			b.ReportMetric(heap, "heap-B/session")
			b.ReportMetric(goroutines, "goroutines/session")
		})
	}
}

// measureWatchSessions runs the service, connects sessions simulated Talos nodes to it, and
// returns the live heap bytes and goroutines each one costs the service.
//
// The nodes run in a child process (TestWatchSessionsClients), so that only the service is
// measured in this one. Everything is torn down before it returns.
func measureWatchSessions(tb testing.TB, sessions int) (heapPerSession, goroutinesPerSession float64) {
	tb.Helper()

	certPath, keyPath := testcert.WriteFiles(tb)
	addr := freePort(tb)

	ctx, cancel := context.WithCancel(tb.Context())
	defer cancel()

	errCh := make(chan error, 1)

	go func() {
		errCh <- service.Run(ctx, service.Options{
			ListenAddr:      addr,
			CertificatePath: certPath,
			KeyPath:         keyPath,
			GCInterval:      time.Minute,
			TrustXRealIP:    true,
		}, zap.NewNop())
	}()

	defer func() {
		cancel()
		require.NoError(tb, <-errCh)
	}()

	idleHeap, idleGoroutines := settle()

	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWatchSessionsClients$")

	cmd.Env = append(os.Environ(), sessionsEndpointEnv+"="+addr, sessionsCountEnv+"="+strconv.Itoa(sessions))
	cmd.Stderr = os.Stderr

	// the child runs until its stdin is closed, which also stops it if this process dies
	stdin, err := cmd.StdinPipe()
	require.NoError(tb, err)

	stdout, err := cmd.StdoutPipe()
	require.NoError(tb, err)

	require.NoError(tb, cmd.Start())

	// killed rather than told to stop: on failure, it may still be connecting, not reading stdin
	defer func() {
		cmd.Process.Kill() //nolint:errcheck
		stdin.Close()      //nolint:errcheck
		cmd.Wait()         //nolint:errcheck
	}()

	ready := make(chan bool, 1)

	go func() {
		for scanner := bufio.NewScanner(stdout); scanner.Scan(); {
			if scanner.Text() == "ready" {
				ready <- true

				return
			}
		}

		ready <- false
	}()

	select {
	case ok := <-ready:
		require.True(tb, ok, "clients exited before they were all connected")
	case <-time.After(2 * time.Minute):
		tb.Fatal("clients did not connect in time")
	}

	heap, goroutines := settle()

	return (heap - idleHeap) / float64(sessions), (goroutines - idleGoroutines) / float64(sessions)
}

// settle returns the live heap and the goroutine count once the latter has stopped changing.
func settle() (heap, goroutines float64) {
	prev := -1

	for range 100 {
		runtime.GC()

		var stats runtime.MemStats

		runtime.ReadMemStats(&stats)

		if n := runtime.NumGoroutine(); n != prev {
			prev = n

			time.Sleep(100 * time.Millisecond)

			continue
		}

		return float64(stats.HeapAlloc), float64(prev)
	}

	return 0, float64(prev)
}

// TestWatchSessionsClients is the client side of measureWatchSessions, and skips otherwise.
//
// It runs simulated Talos nodes in clusters of clusterSize, the way Talos runs discovery-client,
// prints "ready" once each has discovered the rest of its cluster, and keeps them connected until
// stdin is closed.
func TestWatchSessionsClients(t *testing.T) {
	endpoint := os.Getenv(sessionsEndpointEnv)
	if endpoint == "" {
		t.Skip("only runs as the client side of measureWatchSessions")
	}

	sessions, err := strconv.Atoi(os.Getenv(sessionsCountEnv))
	require.NoError(t, err)
	require.Zero(t, sessions%clusterSize, "sessions must be a multiple of the cluster size")

	ctx := t.Context()

	notify := make([]chan struct{}, sessions)
	clients := make([]*client.Client, sessions)

	for i := range sessions {
		clients[i], notify[i] = startNode(ctx, t, endpoint, i)
	}

	for i, c := range clients {
		for len(c.GetAffiliates()) < clusterSize-1 {
			select {
			case <-notify[i]:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}

	os.Stdout.WriteString("ready\n") //nolint:errcheck

	// block until the parent closes stdin
	bufio.NewReader(os.Stdin).ReadByte() //nolint:errcheck
}

// startNode runs the i-th simulated Talos node, with an IP of its own: the service rate limits per
// client IP, and trusts X-Real-IP.
func startNode(ctx context.Context, t *testing.T, endpoint string, i int) (*client.Client, chan struct{}) {
	t.Helper()

	cluster := i / clusterSize

	// every node of a cluster derives the same key, which the service never sees
	key := make([]byte, 32)
	copy(key, strconv.Itoa(cluster))

	block, err := aes.NewCipher(key)
	require.NoError(t, err)

	ip := netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)})
	md := metadata.Pairs("x-real-ip", ip.String())

	c, err := client.NewClient(client.Options{
		Cipher:        block,
		Endpoint:      endpoint,
		ClusterID:     "cluster-" + strconv.Itoa(cluster),
		AffiliateID:   "node-" + strconv.Itoa(i),
		ClientVersion: "v1.15.0",
		TTL:           5 * time.Minute,
		//nolint:gosec
		TLSConfig: func() *tls.Config { return &tls.Config{InsecureSkipVerify: true} },
		DialOptions: []grpc.DialOption{
			grpc.WithChainUnaryInterceptor(func(
				ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption,
			) error {
				return invoker(metadata.NewOutgoingContext(ctx, md), method, req, reply, cc, opts...)
			}),
			grpc.WithChainStreamInterceptor(func(
				ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption,
			) (grpc.ClientStream, error) {
				return streamer(metadata.NewOutgoingContext(ctx, md), desc, cc, method, opts...)
			}),
		},
	})
	require.NoError(t, err)

	addr := ip.AsSlice()

	require.NoError(t, c.SetLocalData(&client.Affiliate{
		Affiliate: &clientpb.Affiliate{
			NodeId:          "node-" + strconv.Itoa(i),
			Hostname:        "node-" + strconv.Itoa(i),
			MachineType:     "controlplane",
			OperatingSystem: "Talos (v1.15.0)",
			Addresses:       [][]byte{addr},
			Kubespan:        &clientpb.KubeSpan{PublicKey: "Z8ARi2rGCIlvMzzNYbH+eFhcCBVd2zIA3P0JgzaeJXc=", Address: addr},
		},
		Endpoints: []*clientpb.Endpoint{{Ip: addr, Port: 51820}},
	}, nil))

	notify := make(chan struct{}, 1)

	go c.Run(ctx, zap.NewNop(), notify) //nolint:errcheck

	return c, notify
}
