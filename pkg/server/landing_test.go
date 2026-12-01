// Copyright (c) 2026 Sidero Labs, Inc.
//
// Use of this software is governed by the Business Source License
// included in the LICENSE file.

package server_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/siderolabs/discovery-service/internal/landing"
	"github.com/siderolabs/discovery-service/internal/state"
	"github.com/siderolabs/discovery-service/pkg/limits"
)

// TestInspectHandler tests the /inspect endpoint.
// Tests at 3001 port filled with dummy cluster/affiliate data.
func TestInspectHanlder(t *testing.T) {
	logger := zaptest.NewLogger(t)
	now := time.Now()
	stateInstance := state.NewState(logger)
	testCluster := stateInstance.GetCluster("fake1")
	ctx, cancel := context.WithCancel(t.Context())

	t.Cleanup(cancel)

	// add affiliates to the cluster "fake1"
	err := testCluster.WithAffiliate("af1", func(affiliate *state.Affiliate) error {
		affiliate.Update([]byte("data1"), now.Add(time.Minute))

		return nil
	})
	require.NoError(t, err)

	err = testCluster.WithAffiliate("af2", func(affiliate *state.Affiliate) error {
		affiliate.Update([]byte("data2"), now.Add(time.Minute))

		return nil
	})
	require.NoError(t, err)

	ts := httptest.NewServer(landing.Handler(stateInstance, logger))
	defer ts.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/inspect?clusterID=fake1", nil)
	require.NoError(t, err)

	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	inspectPage, err := io.ReadAll(res.Body)
	require.NoError(t, err)

	err = res.Body.Close()
	require.NoError(t, err)

	assert.Equal(t, 200, res.StatusCode)

	t.Log(string(inspectPage))
}

func TestInspectHandlerReadOnlyAndBounded(t *testing.T) {
	t.Parallel()

	logger := zaptest.NewLogger(t)
	stateInstance := state.NewState(logger)

	ts := httptest.NewServer(landing.Handler(stateInstance, logger))
	t.Cleanup(ts.Close)

	oversizedID := strings.Repeat("x", limits.ClusterIDMax+1)

	for _, tt := range []struct {
		name     string
		query    string
		id       string
		wantBody string
		wantCode int
	}{
		{name: "empty clusterID", query: "", id: "", wantCode: http.StatusOK},
		{name: "missing cluster", query: "?clusterID=missing", id: "missing", wantBody: "No Affiliate data found", wantCode: http.StatusOK},
		{name: "oversized clusterID", query: "?clusterID=" + oversizedID, id: oversizedID, wantCode: http.StatusBadRequest},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+"/inspect"+tt.query, nil)
			require.NoError(t, err)

			res, err := http.DefaultClient.Do(req)
			require.NoError(t, err)

			body, err := io.ReadAll(res.Body)
			require.NoError(t, err)
			require.NoError(t, res.Body.Close())

			assert.Equal(t, tt.wantCode, res.StatusCode)

			if tt.wantBody != "" {
				assert.Contains(t, string(body), tt.wantBody)
			}

			_, ok := stateInstance.LookupCluster(tt.id)
			assert.False(t, ok)
		})
	}
}
