package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	githubPageSize = 100
	githubMaxPages = 5
	githubMaxBody  = 2 << 20
)

type Release struct {
	ID         int64   `json:"id"`
	Tag        string  `json:"tag_name"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []Asset `json:"assets"`
}

type Asset struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// FetchReleases reads the caller's rate-limit sentinel only when handling a limited response.
func FetchReleases(ctx context.Context, client *http.Client, baseURL, owner, repo string, rateLimited *error) ([]Release, error) {
	endpoint := strings.TrimRight(baseURL, "/") + "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/releases"
	var releases []Release
	for page := 1; page <= githubMaxPages; page++ {
		// Use the original endpoint for every request; never follow Link URLs.
		items, next, err := fetchReleasePage(ctx, client, fmt.Sprintf("%s?per_page=%d&page=%d", endpoint, githubPageSize, page), rateLimited)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		releases = append(releases, items...)
		if !next {
			return releases, nil
		}
	}
	// The last allowed request did not establish completeness.
	return nil, errors.New("github releases: pagination limit exceeded")
}

func fetchReleasePage(ctx context.Context, client *http.Client, endpoint string, rateLimited *error) ([]Release, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false, fmt.Errorf("github releases: invalid request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("github releases: request failed: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		return nil, false, fmt.Errorf("%w (HTTP %d)", *rateLimited, resp.StatusCode)
	case http.StatusForbidden:
		limited := resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "" || secondaryRateLimit(resp.Body)
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if limited {
			return nil, false, fmt.Errorf("%w (HTTP %d)", *rateLimited, resp.StatusCode)
		}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("github releases: unexpected HTTP status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, githubMaxBody+1))
	if err != nil {
		return nil, false, fmt.Errorf("github releases: cannot read response: %w", err)
	}
	if len(body) > githubMaxBody {
		return nil, false, errors.New("github releases: response exceeds size limit")
	}
	items, err := decodeReleasePage(body)
	// GitHub advertises backward links but no next link on the last page.
	// Without pagination metadata a full page is inconclusive.
	links := strings.Join(resp.Header.Values("Link"), ",")
	next := strings.Contains(links, `rel="next"`)
	terminal := strings.Contains(links, `rel="prev"`) && strings.Contains(links, `rel="first"`)
	return items, next || (len(items) == githubPageSize && !terminal), err
}

// GitHub can report a secondary limit without exhausting the primary quota
// or sending Retry-After. Never expose the remote diagnostic to callers.
func secondaryRateLimit(body io.Reader) bool {
	var problem struct {
		Message string `json:"message"`
	}
	const maxDiagnostic = 16 << 10
	data, err := io.ReadAll(io.LimitReader(body, maxDiagnostic+1))
	return err == nil && len(data) <= maxDiagnostic && json.Unmarshal(data, &problem) == nil &&
		strings.Contains(strings.ToLower(problem.Message), "secondary rate limit")
}

func decodeReleasePage(body []byte) ([]Release, error) {
	// Pointer fields and a non-nil assets slice distinguish required data from
	// missing or null values without rejecting legitimate false or empty arrays.
	var items []struct {
		ID         *int64  `json:"id"`
		Tag        *string `json:"tag_name"`
		Draft      *bool   `json:"draft"`
		Prerelease *bool   `json:"prerelease"`
		Assets     []Asset `json:"assets"`
	}
	invalidResponse := errors.New("github releases: invalid response")
	if err := json.Unmarshal(body, &items); err != nil || items == nil || len(items) > githubPageSize {
		return nil, invalidResponse
	}
	result := make([]Release, 0, len(items))
	for _, item := range items {
		if item.ID == nil || *item.ID <= 0 || item.Tag == nil || *item.Tag == "" || item.Draft == nil || item.Prerelease == nil || item.Assets == nil {
			return nil, invalidResponse
		}
		for _, a := range item.Assets {
			if a.Name == "" || a.State == "" {
				return nil, invalidResponse
			}
		}
		result = append(result, Release{ID: *item.ID, Tag: *item.Tag, Draft: *item.Draft, Prerelease: *item.Prerelease, Assets: item.Assets})
	}
	return result, nil
}
