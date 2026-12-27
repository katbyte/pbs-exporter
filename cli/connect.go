package cli

import (
	"net/http"

	"github.com/katbyte/go-kt/clog"
	"github.com/katbyte/go-kt/httpc"
	"github.com/katbyte/go-kt/version"
	"github.com/katbyte/pandorest/client"
	"github.com/katbyte/pbs-exporter/lib/poll"
	"github.com/katbyte/pbs-exporter/lib/server"
	"github.com/katbyte/pbs-mcp/sdk/pbs"
)

// connect makes what asks the server its questions: pbs-mcp's client, which sends the token with each question over https and traces each one to
// the log at its finest level, the token hidden. The transport under it watches when the server's certificate runs out.
func connect(c connection) (poll.PBS, error) {
	trust, err := httpc.Certificate{Fingerprint: c.fingerprint, CAFile: c.caFile, SkipCheck: c.skipCheck}.TLS()
	if err != nil {
		return nil, err
	}

	certificate := server.WatchCertificate(httpc.NewBaseTransport(httpc.Options{TLS: trust}))

	// the server writes who asked in its own log, and pbs-mcp's client gives its own name unless the transport puts the exporter's in its place
	base := named{agent: toolName + "/" + version.Version, next: certificate}

	api, err := pbs.Connect(c.server, c.tokenID+":"+c.secret, client.WithTransport(base), client.WithLog(clog.Log))
	if err != nil {
		return nil, err
	}

	return server.New(api, server.Options{TaskWindow: c.taskWindow, Certificate: certificate}), nil
}

// named sends each request on with the exporter as who is asking.
type named struct {
	agent string
	next  http.RoundTripper
}

func (n named) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", n.agent)

	return n.next.RoundTrip(req)
}
