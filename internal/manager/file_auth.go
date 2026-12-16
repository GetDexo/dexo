package manager

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/GetDexo/dexo/internal/secretref"
)

// BasicCredential is stored only as one native vault item. It must never be
// included in a job, API response, URL, command argument, or error message.
type BasicCredential struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func EncodeBasicCredential(username, password string) ([]byte, error) {
	if err := validateBasicCredential(username, password); err != nil {
		return nil, err
	}
	return json.Marshal(BasicCredential{Username: username, Password: password})
}

func validateBasicCredential(username, password string) error {
	if username == "" || password == "" || strings.Contains(username, ":") || !utf8.ValidString(username) || !utf8.ValidString(password) {
		return errors.New("basic authentication requires a username and password without control characters")
	}
	for _, value := range []string{username, password} {
		for _, c := range value {
			if unicode.IsControl(c) {
				return errors.New("basic authentication requires a username and password without control characters")
			}
		}
	}
	if len(username)+len(password) > 2048 {
		return errors.New("credential is too long")
	}
	return nil
}

type originAuthTransport struct {
	base   http.RoundTripper
	origin *url.URL
	value  string
}

func (t originAuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !sameOrigin(req.URL, t.origin) {
		copyReq := req.Clone(req.Context())
		copyReq.Header = req.Header.Clone()
		copyReq.Header.Del("Authorization")
		return t.base.RoundTrip(copyReq)
	}
	copyReq := req.Clone(req.Context())
	copyReq.Header = req.Header.Clone()
	copyReq.Header.Set("Authorization", t.value)
	return t.base.RoundTrip(copyReq)
}

func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil || a.Scheme != b.Scheme || !strings.EqualFold(a.Hostname(), b.Hostname()) {
		return false
	}
	port := func(u *url.URL) string {
		if u.Port() != "" {
			return u.Port()
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return port(a) == port(b)
}

func (m *Manager) authenticatedFileClient(ctx context.Context, base *http.Client, rawURL, ref string) (*http.Client, func(), error) {
	secret, err := m.secrets.Get(ctx, secretref.Ref(ref))
	if err != nil {
		return nil, nil, errors.New("credential unavailable in native vault")
	}
	defer clear(secret)
	var credential BasicCredential
	if json.Unmarshal(secret, &credential) != nil {
		return nil, nil, errors.New("invalid credential in native vault")
	}
	if err := validateBasicCredential(credential.Username, credential.Password); err != nil {
		return nil, nil, errors.New("invalid credential in native vault")
	}
	origin, err := url.Parse(rawURL)
	if err != nil || origin.Scheme != "https" {
		return nil, nil, errors.New("authenticated file downloads require HTTPS")
	}
	if base == nil {
		base = &http.Client{}
	}
	copyClient := *base
	previousCheck := base.CheckRedirect
	copyClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.User != nil {
			return errors.New("authenticated download refused an insecure redirect")
		}
		if previousCheck != nil {
			if err := previousCheck(req, via); err != nil {
				return err
			}
		} else if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		req.Header.Del("Authorization")
		return nil
	}
	transport := base.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	value := "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.Username+":"+credential.Password))
	copyClient.Transport = originAuthTransport{base: transport, origin: origin, value: value}
	return &copyClient, func() { value = ""; credential.Username = ""; credential.Password = "" }, nil
}
