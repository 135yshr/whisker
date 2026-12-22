package leandiff

import (
	"os"
	"testing"

	"github.com/135yshr/whisker/internal/leantest"
)

// Every file export lean writes imports Whisker's Lean library: the tests
// that evaluate one find it on Lean's path.
func TestMain(m *testing.M) {
	os.Exit(leantest.Main(m))
}
