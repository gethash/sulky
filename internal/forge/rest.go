package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// rest is the HTTP part every forge shares: one JSON request with the
// token in the forge's header, errors with the forge's own message.
type rest struct {
	name   string // for errors: github, gitlab, forgejo
	base   string // API root, e.g. https://git.example.org/api/v4
	token  func() (string, error)
	client *http.Client
	auth   func(h http.Header, token string)
}

// apiError carries the forge's error message.
type apiError struct {
	Forge   string
	Status  int
	Message string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("%s: HTTP %d: %s", e.Forge, e.Status, e.Message)
}

// IsNotFound reports whether err is the forge's 404: it does not know the
// thing asked for (yet), which is a cheap answer that may change soon.
func IsNotFound(err error) bool {
	var e *apiError
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

func (c rest) do(ctx context.Context, method, path string, body, out any) error {
	tok, err := c.token()
	if err != nil {
		return err
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.base, "/")+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	c.auth(req.Header, tok) // may replace Accept
	req.Header.Set("User-Agent", "sulky")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.client
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// Read one byte past the cap so an oversized body is named here,
	// instead of failing the JSON parse later with a truncated body.
	const maxBody = 4 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return err
	}
	if len(data) > maxBody {
		return fmt.Errorf("%s: response larger than 4 MB", path)
	}
	if resp.StatusCode >= 300 {
		return &apiError{Forge: c.name, Status: resp.StatusCode, Message: errorMessage(data, resp.Status)}
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// branchPath escapes a branch name for a URL path where the forge takes
// the rest of the path as the name (GitHub, Forgejo): a branch like
// release/1.0 keeps its slash. GitLab wants the slash escaped and uses
// url.PathEscape.
func branchPath(branch string) string {
	parts := strings.Split(branch, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// errorMessage reads what the forges put in an error body: GitHub and
// Forgejo a "message" string (GitHub details in "errors"), GitLab a
// "message" that may be a string, a list or an object of lists, or an
// "error" string.
func errorMessage(data []byte, status string) string {
	var e struct {
		Message json.RawMessage `json:"message"`
		Error   string          `json:"error"`
		Errors  []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if json.Unmarshal(data, &e) != nil {
		return status
	}
	var parts []string
	var s string
	switch {
	case len(e.Message) == 0:
	case json.Unmarshal(e.Message, &s) == nil:
		parts = append(parts, s)
	default:
		var list []string
		var obj map[string]any
		if json.Unmarshal(e.Message, &list) == nil {
			parts = append(parts, list...)
		} else if json.Unmarshal(e.Message, &obj) == nil {
			for k, v := range obj {
				parts = append(parts, fmt.Sprintf("%s %v", k, v))
			}
		}
	}
	if e.Error != "" {
		parts = append(parts, e.Error)
	}
	for _, x := range e.Errors {
		if x.Message != "" {
			parts = append(parts, x.Message)
		}
	}
	if len(parts) == 0 {
		return status
	}
	return strings.Join(parts, "; ")
}
