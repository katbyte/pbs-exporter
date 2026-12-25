//go:build acceptance

// Package acceptance_test runs pbs-exporter against a real Proxmox Backup Server and checks that the page it writes says what that server says of
// itself: its datastores, how many backups each keeps, its jobs. The unit tests answer in a server's place with what the code expects of one; these
// are where a real one gets to answer otherwise.
//
// The suite only ever reads, as the program does, and knows nothing of what the server holds beforehand: whatever is on the page is compared with
// what the server answers when asked directly. The token should be the one the program is meant to run with, holding the Audit role on /: a
// question it may not ask fails the suite, which is the point.
//
//	export PBS_EXPORTER_TEST_SERVER=pbs.example.net
//	export PBS_EXPORTER_TEST_TOKEN_ID='metrics@pbs!exporter'
//	export PBS_EXPORTER_TEST_TOKEN_SECRET=...        # or keep the four in a .testenv.sh, which git ignores, and source it
//	export PBS_EXPORTER_TEST_FINGERPRINT=AB:CD:...   # the server's certificate's, as its dashboard shows it; left out, the system has to trust it
//	make test-live
//
// With no server named every test skips.
package acceptance_test

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) { os.Exit(m.Run()) }
