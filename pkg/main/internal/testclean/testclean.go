// Package testclean removes what a package's tests leave in the package
// folder: the program writes ./logs (logger) and ./cache (covers, photos)
// relative to the working folder, which go test sets to the package's.
package testclean

import (
	"os"
	"testing"
)

// Folders are the folders the program creates in its working folder.
var Folders = []string{"logs", "cache"}

// Main runs the tests and then removes the folders of Folders that didn't
// exist before; use it as the package's TestMain.
func Main(m *testing.M) {
	existed := make(map[string]bool, len(Folders))

	items := Folders
	for itemIndex := range items {
		d := items[itemIndex]
		if _, err := os.Stat(d); err == nil {
			existed[d] = true
		}
	}

	code := m.Run()

	values := Folders
	for valueIndex := range values {
		d := values[valueIndex]
		if !existed[d] {
			_ = os.RemoveAll(d)
		}
	}

	os.Exit(code)
}
