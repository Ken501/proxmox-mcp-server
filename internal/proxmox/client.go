// Package proxmox is a small client for the Proxmox VE API. It authenticates with an
// API token.
package proxmox

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// maxResponse is the largest API response the client reads.
const maxResponse = 32 << 20

// ErrReadOnly is returned for any request but GET on a read-only client.
var ErrReadOnly = errors.New("the server is read-only")

// Config holds what the client needs to reach the Proxmox VE API.
type Config struct {
	// URL of the API, for example https://pve.example.com:8006. A path is ignored.
	URL string
	// TokenID is the API token's ID, user@realm!token.
	TokenID string
	// TokenSecret is the API token's secret.
	TokenSecret string
	// CAFile is a PEM file of CAs to trust besides the system ones.
	CAFile string
	// InsecureSkipVerify turns off TLS certificate verification.
	InsecureSkipVerify bool
	// ReadOnly makes the client refuse everything but GET requests.
	ReadOnly bool
	// Timeout of each request. Zero means one minute.
	Timeout time.Duration
}

// Client calls the Proxmox VE API.
type Client struct {
	base     string
	auth     string
	readOnly bool
	http     *http.Client
	upload   *http.Client
}

var tokenIDPattern = regexp.MustCompile(`^[^\s@!=/]+@[A-Za-z0-9._-]+![A-Za-z][A-Za-z0-9._-]*$`)

// NewClient checks cfg and returns a client.
func NewClient(cfg Config) (*Client, error) {
	if cfg.URL == "" {
		return nil, errors.New("the Proxmox URL is required: set PROXMOX_URL")
	}
	u, err := url.Parse(cfg.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("PROXMOX_URL must look like https://pve.example.com:8006")
	}
	if !tokenIDPattern.MatchString(cfg.TokenID) {
		return nil, errors.New("PROXMOX_TOKEN_ID must look like user@realm!token")
	}
	if cfg.TokenSecret == "" {
		return nil, errors.New("the token's secret is required: set PROXMOX_TOKEN_SECRET or PROXMOX_TOKEN_SECRET_FILE")
	}

	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: cfg.InsecureSkipVerify} //nolint:gosec // opt-in, documented
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read the CA file: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("no certificates found in %s", cfg.CAFile)
		}
		tlsConfig.RootCAs = pool
	}
	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = time.Minute
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsConfig

	return &Client{
		base:     u.Scheme + "://" + u.Host + "/api2/json",
		auth:     "PVEAPIToken=" + cfg.TokenID + "=" + cfg.TokenSecret,
		readOnly: cfg.ReadOnly,
		http:     &http.Client{Transport: transport, Timeout: timeout},
		upload:   &http.Client{Transport: transport}, // large files take as long as they take
	}, nil
}

// APIError is an error response from the API.
type APIError struct {
	Method     string
	Path       string
	StatusCode int
	// Message is the reason Proxmox puts in the status line.
	Message string
	// Errors are per-parameter validation errors.
	Errors map[string]string
}

func (e *APIError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Proxmox answered %d to %s %s: %s", e.StatusCode, e.Method, e.Path, e.Message)
	params := make([]string, 0, len(e.Errors))
	for p := range e.Errors {
		params = append(params, p)
	}
	slices.Sort(params)
	for _, p := range params {
		fmt.Fprintf(&b, "; %s: %s", p, strings.TrimSpace(e.Errors[p]))
	}
	switch e.StatusCode {
	case http.StatusUnauthorized:
		b.WriteString(" (check the token's ID and secret)")
	case http.StatusForbidden:
		b.WriteString(" (the API token lacks a permission)")
	case http.StatusNotImplemented:
		b.WriteString(" (this Proxmox VE version may not have the call)")
	}
	return b.String()
}

// Get reads path into out.
func (c *Client) Get(ctx context.Context, path string, params url.Values, out any) error {
	return c.Do(ctx, http.MethodGet, path, params, out)
}

// Do calls the API and decodes the response's data into out, which may be nil. GET and
// DELETE send params in the query string, POST and PUT as a form.
func (c *Client) Do(ctx context.Context, method, path string, params url.Values, out any) error {
	target := c.base + path
	var body io.Reader
	contentType := ""
	if len(params) > 0 {
		if method == http.MethodGet || method == http.MethodDelete {
			target += "?" + params.Encode()
		} else {
			body, contentType = strings.NewReader(params.Encode()), "application/x-www-form-urlencoded"
		}
	}
	return c.send(ctx, c.http, method, path, target, body, contentType, out)
}

// Upload sends a file to a storage.
func (c *Client) Upload(ctx context.Context, path string, params url.Values, file string, out any) error {
	f, err := os.Open(file) //nolint:gosec // the caller keeps the file inside the upload directory
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	// Build the parts around the file by hand: Proxmox needs a Content-Length.
	var head strings.Builder
	w := multipart.NewWriter(&head)
	for k, vs := range params {
		for _, v := range vs {
			if err := w.WriteField(k, v); err != nil {
				return err
			}
		}
	}
	if _, err := w.CreateFormFile("filename", filepath.Base(file)); err != nil {
		return err
	}
	tail := "\r\n--" + w.Boundary() + "--\r\n"
	body := &sized{io.MultiReader(strings.NewReader(head.String()), f, strings.NewReader(tail)),
		int64(head.Len()) + info.Size() + int64(len(tail))}
	return c.send(ctx, c.upload, http.MethodPost, path, c.base+path, body, w.FormDataContentType(), out)
}

type sized struct {
	io.Reader
	size int64
}

func (c *Client) send(ctx context.Context, client *http.Client, method, path, target string, body io.Reader, contentType string, out any) error {
	if c.readOnly && method != http.MethodGet {
		return ErrReadOnly
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return err
	}
	if s, ok := body.(*sized); ok {
		req.ContentLength = s.size
	}
	req.Header.Set("Authorization", c.auth)
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL may hold parameters
		}
		return fmt.Errorf("reach Proxmox: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return fmt.Errorf("read the response to %s %s: %w", method, path, err)
	}
	if len(raw) > maxResponse {
		return fmt.Errorf("the response to %s %s is larger than %d MiB", method, path, maxResponse>>20)
	}
	var envelope struct {
		Data   json.RawMessage   `json:"data"`
		Errors map[string]string `json:"errors"`
	}
	decodeErr := json.Unmarshal(raw, &envelope)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &APIError{
			Method: method, Path: path, StatusCode: resp.StatusCode, Errors: envelope.Errors,
			Message: strings.TrimSpace(strings.TrimPrefix(resp.Status, fmt.Sprint(resp.StatusCode))),
		}
	}
	if out == nil {
		return nil
	}
	if decodeErr != nil {
		// A few calls answer with a plain file.
		if p, ok := out.(*any); ok && utf8.Valid(raw) {
			*p = string(raw)
			return nil
		}
		return fmt.Errorf("the response to %s %s is not JSON", method, path)
	}
	if len(envelope.Data) == 0 {
		return nil
	}
	if err := json.Unmarshal(envelope.Data, out); err != nil {
		return fmt.Errorf("decode the response to %s %s: %w", method, path, err)
	}
	return nil
}
