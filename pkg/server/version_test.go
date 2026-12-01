// Copyright (c) 2026 Sidero Labs, Inc.
//
// Use of this software is governed by the Business Source License
// included in the LICENSE file.

package server //nolint:testpackage

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseVersion(t *testing.T) {
	t.Parallel()

	for v, expected := range map[string]string{
		"":                                  "unknown",
		"unknown":                           "unknown",
		"v0.13.0":                           "v0.13",
		"v0.13.0-beta.0":                    "v0.13-pre",
		"v0.14.0-alpha.0-7-gf7d9f211":       "v0.14-pre",
		"v0.14.0-alpha.0-7-gf7d9f211-dirty": "v0.14-pre",
		"v1.8.3":                            "v1.8",
		"v1.8.3-7-gf7d9f211":                "v1.8-pre",
		"v1.8.0-beta.1":                     "v1.8-pre",
		"v1.2":                              "unknown",
		"vab.xyz.0":                         "unknown",
		"v!?.@#$.1-x":                       "unknown",
		"v1.xyz.0":                          "unknown",
		"v..0":                              "unknown",
		"v1..0":                             "unknown",
		"v1.2.":                             "unknown",
		"v01.2.0":                           "unknown",
		"v1.02.0":                           "unknown",
		"v1.2.3.4":                          "unknown",
		"v1.2.foo":                          "unknown",
		"v10.1.0":                           "unknown",
		"v1.100.0":                          "unknown",
	} {
		t.Run(v, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, expected, parseVersion(v))
		})
	}
}
