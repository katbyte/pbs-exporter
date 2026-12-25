// Package pbstest is a stand-in Proxmox Backup Server for tests. It answers the API's reads over https from saved answers, with made-up names
// throughout, and remembers what it was asked.
package pbstest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/katbyte/go-kt/httpc"
)

// saved is what the stand-in answers: one file per question, named for its path with dots between, testdata/README.md says more.
//
//go:embed testdata/*.json
var saved embed.FS

// The token the stand-in lets in. The secret is made up.
const (
	TokenID = "metrics@pbs!exporter"                 //nolint:gosec // G101: made up, for a stand-in server
	Secret  = "5f0c7c2e-8d1a-4b7e-9a3f-0e2d6c1b4a97" //nolint:gosec // G101: made up, for a stand-in server
)

// Now is when the saved answers were taken: every time in them is reckoned from it.
var Now = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

// Question is one question the stand-in was asked.
type Question struct {
	Method string
	// Path is under the API: admin/datastore say. Escaped is as it was sent, a name with a / in it as %2F.
	Path    string
	Escaped string
	Query   url.Values
	Header  http.Header
}

// Server is the stand-in, at URL.
type Server struct {
	*httptest.Server

	mu      sync.Mutex
	asked   []Question
	instead map[string]string
	failing map[string]int
}

// New is a stand-in that stops when the test ends. Each has a certificate of its own, made as a server makes one when it is installed, so no two
// have the same fingerprint.
func New(tb testing.TB) *Server {
	tb.Helper()

	s := &Server{instead: map[string]string{}, failing: map[string]int{}}
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(s.respond))
	s.TLS = &tls.Config{Certificates: []tls.Certificate{certificate(tb)}, MinVersion: tls.VersionTLS12}
	// a client that will not take the certificate is what a test means to happen, not something to log
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	tb.Cleanup(s.Close)

	return s
}

// certificate is a certificate of the stand-in's own, for the names a test reaches it by.
func certificate(tb testing.TB) tls.Certificate {
	tb.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		tb.Fatal(err)
	}

	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	if err != nil {
		tb.Fatal(err)
	}

	template := x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "pbs.example.net"}, DNSNames: []string{"pbs.example.net", "localhost"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		tb.Fatal(err)
	}

	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// Fingerprint is the stand-in's certificate's fingerprint, as a server's dashboard shows it.
func (s *Server) Fingerprint() string {
	sum := sha256.Sum256(s.Certificate().Raw)

	return httpc.Fingerprint(sum[:])
}

// Answer has the stand-in answer a path with this body in place of its saved answer.
func (s *Server) Answer(path, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.instead[path] = body
}

// Fail has the stand-in answer a path with this status.
func (s *Server) Fail(path string, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.failing[path] = status
}

// Asked is every question the stand-in was asked, in order.
func (s *Server) Asked() []Question {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.asked)
}

// Paths is the path of every question the stand-in was asked, in order.
func (s *Server) Paths() []string {
	asked := s.Asked()
	out := make([]string, 0, len(asked))
	for _, q := range asked {
		out = append(out, q.Path)
	}

	return out
}

// respond answers one question as the server would: not at all without the token, and only to a read.
func (s *Server) respond(w http.ResponseWriter, r *http.Request) {
	path, under := strings.CutPrefix(r.URL.Path, "/api2/json/")

	s.mu.Lock()
	escaped := strings.TrimPrefix(r.URL.EscapedPath(), "/api2/json/")
	s.asked = append(s.asked, Question{Method: r.Method, Path: path, Escaped: escaped, Query: r.URL.Query(), Header: r.Header.Clone()})
	body, instead := s.instead[path]
	status := s.failing[path]
	s.mu.Unlock()

	switch {
	case !under:
		refuse(w, http.StatusNotFound, "Path '"+r.URL.Path+"' not found.")
	case r.Header.Get("Authorization") != "PBSAPIToken="+TokenID+":"+Secret:
		refuse(w, http.StatusUnauthorized, "authentication failed - invalid credentials")
	case r.Method != http.MethodGet:
		refuse(w, http.StatusMethodNotAllowed, "the stand-in only answers reads")
	case status != 0:
		refuse(w, status, http.StatusText(status))
	case instead:
		write(w, http.StatusOK, body)
	default:
		if upid, logged := strings.CutPrefix(path, "nodes/localhost/tasks/"); logged && strings.HasSuffix(upid, "/log") {
			taskLog(w, strings.TrimSuffix(upid, "/log"), r.URL.Query())

			return
		}

		text, err := saved.ReadFile("testdata/" + file(path, r.URL.Query()) + ".json")
		if err != nil {
			refuse(w, http.StatusNotFound, "Path '"+r.URL.Path+"' not found.")

			return
		}
		write(w, http.StatusOK, string(text))
	}
}

// taskLog answers with the first lines of a task's log, from testdata/task-logs.json: a task's UPID cannot be part of a file's name.
func taskLog(w http.ResponseWriter, upid string, query url.Values) {
	var logs map[string][]string
	text, err := saved.ReadFile("testdata/task-logs.json")
	if err == nil {
		err = json.Unmarshal(text, &logs)
	}

	lines, found := logs[upid]
	if err != nil || !found {
		refuse(w, http.StatusBadRequest, "unable to open task log - no such task")

		return
	}

	if limit, err := strconv.Atoi(query.Get("limit")); err == nil && limit > 0 && limit < len(lines) {
		lines = lines[:limit]
	}

	type line struct {
		N    int    `json:"n"`
		Text string `json:"t"`
	}
	answer := struct {
		Data  []line `json:"data"`
		Total int    `json:"total"`
	}{Data: make([]line, 0, len(lines)), Total: len(logs[upid])}
	for i, l := range lines {
		answer.Data = append(answer.Data, line{N: i + 1, Text: l})
	}

	body, err := json.Marshal(answer)
	if err != nil {
		refuse(w, http.StatusInternalServerError, err.Error())

		return
	}
	write(w, http.StatusOK, string(body))
}

// file is the name of the saved answer to a question: its path with dots between, and the namespace after when one is named.
func file(path string, query url.Values) string {
	name := strings.ReplaceAll(path, "/", ".")
	if ns := query.Get("ns"); ns != "" {
		name += ".ns-" + strings.ReplaceAll(ns, "/", "-")
	}

	return name
}

// refuse answers with a status and the server's words for it.
func refuse(w http.ResponseWriter, status int, message string) {
	write(w, status, fmt.Sprintf(`{"data":null,"message":%q}`, message+"\n"))
}

func write(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json;charset=UTF-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body)) //nolint:gosec // G705: a test's own JSON, served as JSON
}
