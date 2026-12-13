package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

var (
	errTunnel   = errors.New("private tunnel unavailable, reconnect this profile's verified SSH tunnel")
	errInstance = errors.New("wrong or unsupported Touchgrass installation, no credential sent")
)

func (p profile) verifiedCall(ctx context.Context, name string, args []byte) ([]byte, error) {
	if err := p.prepare(false); err != nil {
		return nil, err
	}

	current := profile{name: p.name, dir: p.dir}
	if current.load() != nil || !reflect.DeepEqual(current.pin, p.pin) {
		return nil, errors.New("profile changed, restart this MCP session")
	}

	token, err := p.credential()
	if err != nil {
		return nil, err
	}

	_, out, err := p.exchange(ctx, token, name, args)

	return out, err
}

// The operator verifies the SSH host. Never reconnect between the public
// installation check, the private identity check and the requested operation.
func (p profile) exchange(ctx context.Context, token, name string, args []byte) (model.DeveloperIdentity, []byte, error) {
	var identity model.DeveloperIdentity

	transport, err := p.transport()
	if err != nil {
		return identity, nil, err
	}
	defer transport.CloseIdleConnections()

	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	data, err := request(ctx, transport, "", "", nil)
	if err != nil {
		return identity, nil, err
	}

	var remote struct{ Installation string }
	if json.Unmarshal(data, &remote) != nil || remote.Installation != p.pin.Installation {
		return identity, nil, errInstance
	}

	data, err = request(ctx, transport, token, "identity", nil)
	if err != nil {
		return identity, nil, err
	}

	if !decodeIdentity(data, &identity) {
		return identity, nil, errPin
	}

	if name == "" {
		return identity, nil, nil
	}

	if !reflect.DeepEqual(identity, p.pin.Identity) {
		return identity, nil, errors.New("grant or scope mismatch, explicitly pair again")
	}

	data, err = request(ctx, transport, token, name, args)
	if err == nil && name == "list_services" {
		data, err = p.annotate(data)
	}

	return identity, data, err
}

func (p profile) annotate(data []byte) ([]byte, error) {
	var rows []map[string]any
	if json.Unmarshal(data, &rows) != nil {
		return nil, errPin
	}

	for _, row := range rows {
		if row == nil {
			return nil, errPin
		}

		row["profile"] = p.name
		row["installation"] = p.pin.Installation
		row["grant_id"] = p.pin.Identity.ID
		row["grant_label"] = p.pin.Identity.Label
		row["expires_utc"] = time.Unix(p.pin.Identity.Expires, 0).UTC().Format(time.RFC3339)
	}

	return json.Marshal(rows)
}

func request(ctx context.Context, transport *http.Transport, token, name string, args []byte) ([]byte, error) {
	method, url := http.MethodGet, "http://localhost/installation"
	if name != "" {
		method, url = http.MethodPost, "http://localhost/tools/"+name

		if len(args) == 0 {
			args = []byte("{}")
		}
	}

	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(args))
	if err != nil {
		return nil, errPin
	}

	if name != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := transport.RoundTrip(req)
	if err != nil {
		return nil, errTunnel
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		if name == "" {
			return nil, errInstance
		}

		return nil, fmt.Errorf("request denied (%d), check grant, expiry, scope and rate limit", res.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil || len(data) > 65536 || !json.Valid(data) {
		return nil, errors.New("invalid developer response")
	}

	return data, nil
}

func (p profile) transport() (*http.Transport, error) {
	path := filepath.Join(p.dir, socketName)
	if !owned(path, os.ModeSocket, 0o600) && !owned(path, os.ModeSocket, 0o700) {
		return nil, errTunnel
	}

	var dialed atomic.Bool

	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		if dialed.Swap(true) {
			return nil, errTunnel
		}

		var dialer net.Dialer

		return dialer.DialContext(ctx, "unix", path)
	}}

	return transport, nil
}

func decodeIdentity(data []byte, g *model.DeveloperIdentity) bool {
	return json.Unmarshal(data, g) == nil && g.Environment != "" && len(g.Services) > 0 && g.Expires > time.Now().Unix()
}
