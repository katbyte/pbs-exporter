package cli

import (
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

	// the server writes who asked in its own log: the exporter, and not the client it is built on
	api, err := pbs.Connect(c.server, c.tokenID+":"+c.secret, client.WithTransport(certificate), client.WithUserAgent(toolName+"/"+version.Version), client.WithLog(clog.Log))
	if err != nil {
		return nil, err
	}

	return server.New(api, server.Options{TaskWindow: c.taskWindow, Certificate: certificate, TokenID: c.tokenID}), nil
}
