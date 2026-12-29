package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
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
	inventory := NewInventory(client, baseURL, owner, repo, rateLimited)
	inventory.checkOnly = true
	return inventory.Releases(ctx)
}

// Inventory shares one request budget across release and asset pages for a
// single sequential lookup. Always construct URLs locally, never from Link.
type Inventory struct {
	client      *http.Client
	endpoint    string
	rateLimited *error
	remaining   int
	last        int  // Last page advertised for the current list, if known.
	checkOnly   bool // Preserve Check pagination semantics.
}

func NewInventory(client *http.Client, baseURL, owner, repo string, rateLimited *error) *Inventory {
	endpoint := strings.TrimRight(baseURL, "/") + "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/releases"
	return &Inventory{client: client, endpoint: endpoint, rateLimited: rateLimited, remaining: githubMaxPages}
}

func (inv *Inventory) Releases(ctx context.Context) ([]Release, error) {
	var releases []Release
	for page := 1; ; page++ {
		body, links, err := inv.page(ctx, inv.endpoint, page)
		if err != nil {
			return nil, err
		}
		items, err := decodeReleasePage(body)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		releases = append(releases, items...)
		if !morePages(links, len(items)) {
			return releases, nil
		}
	}
}

// Assets reads the whole list, even after a match, to detect ambiguity.
func (inv *Inventory) Assets(ctx context.Context, id int64, requested string) ([]Asset, error) {
	endpoint := fmt.Sprintf("%s/%d/assets", inv.endpoint, id)
	var assets []Asset
	seenPage := make(map[string]int)
	for page := 1; ; page++ {
		body, links, err := inv.page(ctx, endpoint, page)
		if err != nil {
			return nil, err
		}
		var items []Asset
		if err := json.Unmarshal(body, &items); err != nil || items == nil || len(items) > githubPageSize {
			return nil, errors.New("github releases: invalid asset page")
		}
		for _, a := range items {
			if a.Name == "" || a.State == "" {
				return nil, errors.New("github releases: incomplete asset")
			}
			// A repeated name across pages can signal a shifted inventory.
			// Leave duplicate matches to the caller's ambiguity check.
			if prior := seenPage[a.Name]; prior != 0 && prior != page && a.Name != requested {
				return nil, errors.New("github releases: overlapping asset pages")
			}
			seenPage[a.Name] = page
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		assets = append(assets, items...)
		if !morePages(links, len(items)) {
			return assets, nil
		}
	}
}

func (inv *Inventory) page(ctx context.Context, path string, page int) ([]byte, string, error) {
	if inv.remaining == 0 {
		return nil, "", errors.New("github releases: pagination limit exceeded")
	}
	inv.remaining--
	endpoint := fmt.Sprintf("%s?per_page=%d&page=%d", path, githubPageSize, page)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", fmt.Errorf("github releases: invalid request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := inv.client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("github releases: request failed: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		return nil, "", fmt.Errorf("%w (HTTP %d)", *inv.rateLimited, resp.StatusCode)
	case http.StatusForbidden:
		limited := resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "" || secondaryRateLimit(resp.Body)
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		if limited {
			return nil, "", fmt.Errorf("%w (HTTP %d)", *inv.rateLimited, resp.StatusCode)
		}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("github releases: unexpected HTTP status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, githubMaxBody+1))
	if err != nil {
		return nil, "", fmt.Errorf("github releases: cannot read response: %w", err)
	}
	if len(body) > githubMaxBody {
		return nil, "", errors.New("github releases: response exceeds size limit")
	}
	links := strings.Join(resp.Header.Values("Link"), ",")
	if !inv.checkOnly && !inv.consistentLinks(links, page) {
		return nil, "", errors.New("github releases: inconclusive pagination")
	}
	return body, links, nil
}

// Accept GitHub's numbered links as evidence, never as request destinations.
// A later page cannot silently discard a previously advertised last page.
func (inv *Inventory) consistentLinks(links string, page int) bool {
	if page == 1 {
		inv.last = 0
		if links == "" {
			return true
		}
	}
	num := map[string]int{}
	for _, part := range strings.Split(links, ",") {
		raw, rel, ok := strings.Cut(strings.TrimSpace(part), `>; rel="`)
		if !ok || !strings.HasPrefix(raw, "<") || !strings.HasSuffix(rel, `"`) {
			return false
		}
		rel = strings.TrimSuffix(rel, `"`)
		switch rel {
		case "next", "prev", "first", "last":
		default:
			return false
		}
		u, err := url.Parse(raw[1:])
		if err != nil {
			return false
		}
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil || len(q["page"]) != 1 || num[rel] != 0 {
			return false
		}
		n, err := strconv.Atoi(q.Get("page"))
		if err != nil || n < 1 {
			return false
		}
		num[rel] = n
	}
	if last := num["last"]; last != 0 {
		if last <= page || inv.last != 0 && inv.last != last {
			return false
		}
		inv.last = last
	}
	if prev := num["prev"]; prev != 0 && prev != page-1 {
		return false
	}
	if first := num["first"]; first != 0 && first != 1 {
		return false
	}
	if next := num["next"]; next != 0 {
		return next == page+1 && (inv.last == 0 || next <= inv.last)
	}
	return page > 1 && num["prev"] == page-1 && num["first"] == 1 && (inv.last == 0 || page == inv.last)
}

func morePages(links string, count int) bool {
	next := strings.Contains(links, `rel="next"`)
	terminal := strings.Contains(links, `rel="prev"`) && strings.Contains(links, `rel="first"`)
	// A full page without terminal links cannot establish absence.
	return next || (count == githubPageSize && !terminal)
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
