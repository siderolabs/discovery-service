// Copyright (c) 2026 Sidero Labs, Inc.
//
// Use of this software is governed by the Business Source License
// included in the LICENSE file.

package server

import (
	"strings"
)

const unknownVersion = "unknown"

func parseVersion(v string) string {
	ver, suffix, _ := strings.Cut(v, "-")

	if ver == "" || ver[0] != 'v' {
		return unknownVersion
	}

	p1 := strings.IndexByte(ver, '.')
	if p1 != 2 || !isASCIIDigits(ver[1:p1]) {
		return unknownVersion
	}

	p2 := strings.IndexByte(ver[p1+1:], '.')
	if p2 < 1 || p2 > 2 || !isASCIIDigits(ver[p1+1:p1+1+p2]) {
		return unknownVersion
	}

	if !isASCIIDigits(ver[p1+p2+2:]) {
		return unknownVersion
	}

	if suffix != "" {
		return ver[:p1+p2+1] + "-pre"
	}

	return ver[:p1+p2+1]
}

func isASCIIDigits(s string) bool {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return false
	}

	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}

	return true
}
