// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package helpers

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// TestHelpers is the Ginkgo bootstrap for the provider helpers package.
// It also causes plain [testing.T] tests (`TestXxx` functions) in this package to run under `ginkgo -r` and
// via `make test-unit` though they are not reported in Ginkgo's spec output — only in `go test -v output`.
func TestHelpers(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Provider helpers suite")
}
