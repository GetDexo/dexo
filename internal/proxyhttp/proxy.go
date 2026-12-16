// Package proxyhttp validates per-job proxy URLs and creates isolated HTTP clients.
package proxyhttp

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Parse accepts only unauthenticated HTTP or HTTPS proxy URLs. An empty URL
// selects the caller's usual HTTP transport and environment proxy settings.
func Parse(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.Path != "" || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("proxy must be an unauthenticated http:// or https:// URL without a path, query, or fragment")
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return nil, errors.New("invalid proxy port")
		}
	}
	return u, nil
}

// Client clones an HTTP transport so this job's proxy cannot leak to other
// jobs. The returned close function releases idle connections after the job.
func Client(base *http.Client, proxyURL string) (*http.Client, func(), error) {
	u, err := Parse(proxyURL)
	if err != nil {
		return nil, nil, err
	}
	if u == nil {
		return base, func() {}, nil
	}
	var transport *http.Transport
	if base == nil || base.Transport == nil {
		transport = http.DefaultTransport.(*http.Transport).Clone()
	} else {
		original, ok := base.Transport.(*http.Transport)
		if !ok {
			return nil, nil, fmt.Errorf("cannot apply a proxy to custom HTTP transport %T", base.Transport)
		}
		transport = original.Clone()
	}
	transport.Proxy = http.ProxyURL(u)
	if transport.ResponseHeaderTimeout == 0 {
		transport.ResponseHeaderTimeout = 30 * time.Second
	}
	client := &http.Client{}
	if base != nil {
		*client = *base
	}
	client.Transport = transport
	return client, transport.CloseIdleConnections, nil
}
