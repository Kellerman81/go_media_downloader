// Package livetest gates tests that talk to real outside sites and
// services: they run only with GMD_LIVE_PROVIDER_TESTS=1, because public
// sites change, go down or answer CI runners with 403 or 422.
package livetest

import (
	"os"
	"testing"
)

// Env is the variable that enables the live tests.
const Env = "GMD_LIVE_PROVIDER_TESTS"

// Skip skips the test unless Env is "1"; also in short mode.
func Skip(t *testing.T) {
	t.Helper()

	if testing.Short() || os.Getenv(Env) != "1" {
		t.Skip("live test: set " + Env + "=1 without -short")
	}
}
