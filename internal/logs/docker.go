// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package logs

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/blairham/stack-spec/engine"
)

// DockerLabel is the owner label on the containers packs run on Docker.
const DockerLabel = "io.localcloud.managed-by"

// dockerAPI is the Docker Engine API version spoken: Docker 20.10 and later.
const dockerAPI = "/v1.41"

func dockerClient(ep engine.DockerEndpoint) (*http.Client, string, error) {
	u, err := url.Parse(ep.Host)
	if err != nil {
		return nil, "", fmt.Errorf("logs: Docker host %q: %w", ep.Host, err)
	}
	tr := &http.Transport{}
	scheme := "http"
	switch u.Scheme {
	case "unix":
		path := u.Path
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		}
		u.Host = "docker"
	case "tcp":
		if ep.TLS != nil {
			cfg, err := tlsConfig(ep.TLS)
			if err != nil {
				return nil, "", err
			}
			tr.TLSClientConfig = cfg
			scheme = "https"
		}
	default:
		return nil, "", fmt.Errorf("logs: Docker host %q: only unix:// and tcp:// hosts are reached", ep.Host)
	}
	return &http.Client{Transport: tr}, scheme + "://" + u.Host + dockerAPI, nil
}

func tlsConfig(t *engine.DockerTLS) (*tls.Config, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if len(t.CA) > 0 {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(t.CA) {
			return nil, errors.New("logs: the Docker CA holds no certificate")
		}
		cfg.RootCAs = pool
	}
	if len(t.Cert) > 0 {
		cert, err := tls.X509KeyPair(t.Cert, t.Key)
		if err != nil {
			return nil, fmt.Errorf("logs: the Docker client certificate: %w", err)
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	return cfg, nil
}

// dockerStreams opens the logs of the containers carrying the owner label.
func dockerStreams(ctx context.Context, ep engine.DockerEndpoint, o Options) ([]stream, error) {
	c, base, err := dockerClient(ep)
	if err != nil {
		return nil, err
	}
	filters, err := json.Marshal(map[string][]string{"label": {DockerLabel + "=" + o.Owner}})
	if err != nil {
		return nil, err
	}
	body, err := get(ctx, c, base+"/containers/json?filters="+url.QueryEscape(string(filters)))
	if err != nil {
		return nil, err
	}
	defer body.Close() //nolint:errcheck // read-only
	var list []struct {
		ID    string   `json:"Id"`
		Names []string `json:"Names"`
	}
	if err := json.NewDecoder(body).Decode(&list); err != nil {
		return nil, fmt.Errorf("logs: listing containers: %w", err)
	}
	tail := "all"
	if o.Tail > 0 {
		tail = strconv.Itoa(o.Tail)
	}
	var out []stream
	for _, ctr := range list {
		q := url.Values{
			"stdout": {"1"}, "stderr": {"1"}, "tail": {tail},
			"follow": {strconv.FormatBool(o.Follow)},
		}
		r, err := get(ctx, c, base+"/containers/"+ctr.ID+"/logs?"+q.Encode())
		if err != nil {
			for _, st := range out {
				_ = st.r.Close() //nolint:errcheck // giving up
			}
			return nil, err
		}
		name := ctr.ID[:min(12, len(ctr.ID))]
		if len(ctr.Names) > 0 {
			name = strings.TrimPrefix(ctr.Names[0], "/")
		}
		out = append(out, stream{name: name, r: demux(r)})
	}
	return out, nil
}

func get(ctx context.Context, c *http.Client, u string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("logs: the Docker daemon: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096)) //nolint:errcheck // best effort
		_ = resp.Body.Close()                                 //nolint:errcheck // read-only
		return nil, fmt.Errorf("logs: the Docker daemon: %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return resp.Body, nil
}

// demux turns a container's multiplexed log stream (no TTY: an 8-byte
// header before each frame, naming stdout or stderr and the frame's
// length) into its plain bytes.
func demux(rc io.ReadCloser) io.ReadCloser {
	pr, pw := io.Pipe()
	go func() {
		defer rc.Close() //nolint:errcheck // read-only
		var hdr [8]byte
		for {
			if _, err := io.ReadFull(rc, hdr[:]); err != nil {
				if errors.Is(err, io.EOF) {
					err = nil
				}
				pw.CloseWithError(err)
				return
			}
			n := int64(binary.BigEndian.Uint32(hdr[4:]))
			if _, err := io.CopyN(pw, rc, n); err != nil {
				pw.CloseWithError(err)
				return
			}
		}
	}()
	return pr
}
