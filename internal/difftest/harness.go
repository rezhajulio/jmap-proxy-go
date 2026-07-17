package difftest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Client is a minimal JMAP HTTP client sufficient for the differential
// harness: resolve the session, then POST raw request bodies to the API
// URL with Basic auth.
type Client struct {
	BaseURL    string
	Username   string
	Password   string
	HTTPClient *http.Client

	apiURL string
}

func NewClient(baseURL, username, password string) *Client {
	return &Client{
		BaseURL:    baseURL,
		Username:   username,
		Password:   password,
		HTTPClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// ResolveSession fetches /.well-known/jmap (following redirects) and caches
// the account's apiUrl for subsequent calls.
func (c *Client) ResolveSession() error {
	req, err := http.NewRequest(http.MethodGet, c.BaseURL+"/.well-known/jmap", nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.Username, c.Password)
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("resolve session: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("resolve session: %s: %s", resp.Status, body)
	}

	var session struct {
		APIURL string `json:"apiUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&session); err != nil {
		return fmt.Errorf("decode session: %w", err)
	}
	if session.APIURL == "" {
		return fmt.Errorf("session object has no apiUrl")
	}
	c.apiURL = session.APIURL
	return nil
}

// Call POSTs a raw JMAP request body and returns the decoded response.
func (c *Client) Call(requestBody []byte) (any, error) {
	if c.apiURL == "" {
		if err := c.ResolveSession(); err != nil {
			return nil, err
		}
	}

	req, err := http.NewRequest(http.MethodPost, c.apiURL, bytes.NewReader(requestBody))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.Username, c.Password)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("call: %s: %s", resp.Status, body)
	}

	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, fmt.Errorf("decode response (%s): %w", body, err)
	}
	return v, nil
}

// Case is one loaded case file: a raw JMAP request body plus its source
// path (used in reported diffs).
type Case struct {
	Path string
	Body []byte
}

// RunResult is the outcome of firing one Case at both servers.
type RunResult struct {
	Case        Case
	Differences []Difference
	RefErr      error
	CandErr     error
}

// Passed reports whether the case produced no differences and no transport
// errors.
func (r RunResult) Passed() bool {
	return r.RefErr == nil && r.CandErr == nil && len(r.Differences) == 0
}

// Run fires c.Body at both reference and candidate, then structurally
// diffs the two responses per README.md's Layer 2 rules.
func Run(reference, candidate *Client, c Case) RunResult {
	result := RunResult{Case: c}

	refResp, err := reference.Call(c.Body)
	if err != nil {
		result.RefErr = fmt.Errorf("reference: %w", err)
		return result
	}
	candResp, err := candidate.Call(c.Body)
	if err != nil {
		result.CandErr = fmt.Errorf("candidate: %w", err)
		return result
	}

	result.Differences = Diff(c.Path, refResp, candResp)
	return result
}
