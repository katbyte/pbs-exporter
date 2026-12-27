package server

import (
	"net/http"
	"sync/atomic"
	"time"
)

// Certificate watches the certificate a server answers with, for when it runs out, which pbs-mcp's client does not say. It goes under the client as
// its transport, and sends each question on through the transport it was given.
type Certificate struct {
	next    http.RoundTripper
	expires atomic.Int64
}

// WatchCertificate is a transport that sends each question on through next and keeps when the server's certificate runs out.
func WatchCertificate(next http.RoundTripper) *Certificate {
	return &Certificate{next: next}
}

func (c *Certificate) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := c.next.RoundTrip(req)
	if err == nil && res.TLS != nil && len(res.TLS.PeerCertificates) > 0 {
		c.expires.Store(res.TLS.PeerCertificates[0].NotAfter.Unix())
	}

	return res, err
}

// Expires is when the certificate of the last answer runs out, and the zero time before there has been one.
func (c *Certificate) Expires() time.Time {
	if seconds := c.expires.Load(); seconds != 0 {
		return unix(seconds)
	}

	return time.Time{}
}
