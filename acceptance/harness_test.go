//go:build acceptance

package acceptance_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/katbyte/go-kt/httpc"
	"github.com/katbyte/pandorest/client"
	"github.com/katbyte/pbs-exporter/cli"
	"github.com/katbyte/pbs-mcp/sdk/pbs"
)

// The server under test and how to log in to it, from the environment.
var (
	address     = os.Getenv("PBS_EXPORTER_TEST_SERVER")
	tokenID     = os.Getenv("PBS_EXPORTER_TEST_TOKEN_ID")
	secret      = os.Getenv("PBS_EXPORTER_TEST_TOKEN_SECRET")
	fingerprint = os.Getenv("PBS_EXPORTER_TEST_FINGERPRINT")
)

// furnished is whether the server under test is the throwaway one make testacc fills with made-up backups, jobs and tasks, under the names
// testpbs/furnish.sh gives them. make testacc sets it.
var furnished = os.Getenv("PBS_EXPORTER_TEST_FURNISHED") == "1"

// patience is how long the page is given to show what a poll of the server brought back.
const patience = 30 * time.Second

// live skips a test when no server is named.
func live(t *testing.T) {
	t.Helper()

	if address == "" || tokenID == "" || secret == "" {
		t.Skip("no backup server to test against: set PBS_EXPORTER_TEST_SERVER, PBS_EXPORTER_TEST_TOKEN_ID and PBS_EXPORTER_TEST_TOKEN_SECRET")
	}
}

// deployed gives the program the server under test the way a deployment does, in its environment, where no settings file or variable of the
// developer's own can reach it.
func deployed(t *testing.T) {
	t.Helper()

	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	t.Setenv("PBS_EXPORTER_CONFIG", "")
	for _, unset := range []string{"CA_FILE", "SKIP_CERTIFICATE_CHECK", "LISTEN", "LABELS", "METRICS", "SKIP", "INTERVALS", "TASK_WINDOW"} {
		t.Setenv("PBS_EXPORTER_"+unset, "")
	}

	t.Setenv("PBS_EXPORTER_SERVER", address)
	t.Setenv("PBS_EXPORTER_TOKEN_ID", tokenID)
	t.Setenv("PBS_EXPORTER_TOKEN_SECRET", secret)
	t.Setenv("PBS_EXPORTER_FINGERPRINT", fingerprint)
}

// printed runs the program's print as it is shipped against the server under test, and gives back the page and how it ended.
func printed(t *testing.T) (string, error) {
	t.Helper()

	deployed(t)

	cmd, err := cli.Make()
	if err != nil {
		t.Fatalf("making the command: %v", err)
	}

	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"print"})

	err = cmd.ExecuteContext(t.Context())

	return out.String(), err
}

// serving starts the program serving on a port of its own, asking about the parts of the server as often as intervals says, and gives back where it
// is. It is told to stop when the test ends, and the test fails if it does not stop cleanly.
func serving(t *testing.T, intervals string) string {
	t.Helper()

	deployed(t)

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	at := listener.Addr().String()
	_ = listener.Close()

	cmd, err := cli.Make()
	if err != nil {
		t.Fatalf("making the command: %v", err)
	}

	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"serve", "--listen", at, "--intervals", intervals})

	ctx, stop := context.WithCancel(context.WithoutCancel(t.Context()))
	stopped := make(chan error, 1)
	go func() { stopped <- cmd.ExecuteContext(ctx) }()

	t.Cleanup(func() {
		stop()

		select {
		case err := <-stopped:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("serve stopped with %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("serve did not stop when told to")
		}
	})

	return "http://" + at
}

// asking is a client of the suite's own for the server under test, for asking it directly what the page should say. The program never uses it: it
// makes its own.
func asking(t *testing.T) *pbs.Client {
	t.Helper()

	trust, err := httpc.Certificate{Fingerprint: fingerprint}.TLS()
	if err != nil {
		t.Fatalf("the fingerprint of the server under test: %v", err)
	}

	c, err := pbs.Connect(address, tokenID+":"+secret, client.WithTLS(trust))
	if err != nil {
		t.Fatalf("a client of the server under test: %v", err)
	}

	return c
}
