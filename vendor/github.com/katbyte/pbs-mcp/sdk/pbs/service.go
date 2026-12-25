package pbs

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/katbyte/go-kt/version"
	"github.com/katbyte/pandorest/client"
)

// service is what is Proxmox Backup Server's own about being talked to. This file is written by hand, beside the generated ones.
var service = client.Service{
	Name:           "Proxmox Backup Server",
	UserAgent:      "pbs-mcp/" + version.Version,
	Example:        "https://pbs.example.net:8007",
	RedirectAdvice: "set the server address to where its API answers: https, and port 8007 unless something in front of it says otherwise",
	// what a server answers that a trace would otherwise show: a login's ticket and the token that goes with it, a new API token's secret, which is
	// sent once as value, and the one-time codes a second factor is recovered with. Passwords, secrets and tokens are hidden unasked
	SecretNames: []string{"ticket", "CSRFPreventionToken", "value", "recovery"},
	Messages:    messages,
	Note:        note,
}

// Node is the name a Proxmox Backup Server goes by in its own API, whatever its host is called: every call under nodes/ is made on it.
const Node = "localhost"

// Port is where a Proxmox Backup Server answers its API.
const Port = "8007"

// Connect returns a client for the server at address, which sends the API token. An address with no scheme is https, and one with no port is on
// 8007. The token is written as the server shows it when it is made, its ID and its secret: user@realm!name:secret.
func Connect(address, token string, opts ...client.Option) (*Client, error) {
	base, err := BaseURL(address)
	if err != nil {
		return nil, err
	}
	token, err = Token(token)
	if err != nil {
		return nil, err
	}

	return New(base, token, opts...)
}

// BaseURL is an address as the client is given it: https, and port 8007 unless the address says otherwise. Plain http is refused, so the token is
// never sent in the clear. A path is kept, for a server behind a proxy that puts it under one.
func BaseURL(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", errors.New("no server address is given: name the Proxmox Backup Server, e.g. https://pbs.example.net:8007")
	}
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}

	u, err := url.Parse(address)
	if err != nil {
		return "", fmt.Errorf("the server address %q does not read: %w", address, err)
	}
	if u.Scheme != "https" {
		return "", fmt.Errorf("the server address %q is not https, which is all a Proxmox Backup Server answers on", address)
	}
	if u.Host == "" {
		return "", fmt.Errorf("the server address %q names no server", address)
	}
	if u.Port() == "" {
		u.Host = net.JoinHostPort(u.Hostname(), Port)
	}

	return strings.TrimSuffix(u.String(), "/"), nil
}

// Token is an API token as it is sent: user@realm!name:secret, with any space around it taken off. One written another way is refused, saying how
// it is written: the ID alone, the secret alone, or a Proxmox VE token, whose secret comes after an = sign.
func Token(token string) (string, error) {
	token = strings.TrimPrefix(strings.TrimSpace(token), "PBSAPIToken=")
	id, secret, found := strings.Cut(token, ":")
	user, name, named := strings.Cut(id, "!")

	switch {
	case token == "":
		return "", errors.New("no API token is given: make one under Configuration, Access Control, API Token, and give it as user@realm!name:secret")
	case !found && strings.Contains(token, "="):
		return "", errors.New("the API token is written as Proxmox VE writes one, with = before its secret: a Proxmox Backup Server's is user@realm!name:secret")
	case !found:
		return "", errors.New("the API token has no secret: give it as user@realm!name:secret, its ID and the secret shown once when it was made")
	case !named || !strings.Contains(user, "@") || name == "" || secret == "":
		return "", errors.New("the API token does not read as user@realm!name:secret, its ID and the secret shown once when it was made")
	default:
		return token, nil
	}
}

// messages is what the server said in refusing a call. It refuses in plain text, whatever the content type says, and lists each value it would not take
// on a line of its own: "parameter verification failed:", then "- 'name': value does not match the regex pattern".
func messages(body []byte) []string {
	text := strings.TrimSpace(string(body))
	if text == "" || strings.HasPrefix(text, "<") || len(text) > 4000 || !utf8.ValidString(text) {
		return nil
	}

	var out []string
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if item, listed := strings.CutPrefix(line, "- "); listed {
			out = append(out, item)
		} else if line != "" {
			out = append(out, strings.TrimSuffix(line, ":"))
		}
	}

	return out
}

// note says what is known of a refusal: who is turned away, and why. A token sees no more than its user does, so a token given a role its user
// lacks is refused as if it had none. Running a job the token may not run is refused as a bad request, "missing permissions", not as forbidden. A
// sign-in that fails is refused as a token is, but in other words, and the token is not to blame.
func note(f client.Failure) string {
	switch {
	case f.StatusCode == http.StatusUnauthorized && f.Credentialed && bytes.HasPrefix(f.Body, []byte("authentication failed")):
		return "the API token was refused: it is wrong, has expired, was turned off or was removed, or its user was"
	case f.StatusCode == http.StatusUnauthorized && f.Credentialed:
		return "the sign-in was refused"
	case f.StatusCode == http.StatusUnauthorized:
		return "this needs an API token"
	case f.StatusCode == http.StatusForbidden, f.StatusCode == http.StatusBadRequest && bytes.HasPrefix(f.Body, []byte("missing permissions")):
		return "the API token may not do this: give it, and its user, a role on the path that allows it (a token may do no more than its user)"
	case f.StatusCode == http.StatusNotFound && bytes.HasPrefix(f.Body, []byte("Path '")):
		return "the server has no such call: it may be older than Proxmox Backup Server 4.2, which this client was made for"
	default:
		return ""
	}
}
