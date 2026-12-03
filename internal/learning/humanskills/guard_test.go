package humanskills

import (
	"os"
	"testing"

	"github.com/spacingmind/smind/internal/testutil"
)

func TestMain(m *testing.M) {
	g := testutil.GuardHome()
	os.Exit(g.Close(m.Run()))
}
