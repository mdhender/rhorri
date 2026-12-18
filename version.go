// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package rhorri

import (
	"github.com/maloquacious/semver"
)

var (
	version = semver.Version{
		Major:      0,
		Minor:      14,
		Patch:      4,
		PreRelease: "alpha",
	}
)

func Version() semver.Version {
	return version
}
