// Package comicvine provides a minimal client for the ComicVine API,
// used to look up comic volumes/issues and fetch cover images.
package comicvine

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ErrNoKey is returned by every call when the client has no API key.
var ErrNoKey = errors.New("comicvine: no API key configured")

// ErrRateLimited is returned when ComicVine refuses a request because the
// API key went over its request limit, and, for RateLimitPause afterwards,
// by every API call without contacting ComicVine. Check with errors.Is.
var ErrRateLimited = errors.New("comicvine: API rate limit reached")

// RateLimitPause is how long the client stops calling the API after
// ComicVine reports the rate limit. ComicVine counts requests per hour, so
// hammering it meanwhile only fails.
const RateLimitPause = 15 * time.Minute

// statusRateLimited is the status_code ComicVine puts in the JSON envelope
// when the key is over its limit ("Rate limit exceeded").
const statusRateLimited = 107

// defaultBaseURL is the production ComicVine API endpoint.
const defaultBaseURL = "https://comicvine.gamespot.com/api"

// maxJSONBody caps how many bytes of a JSON API response we will read.
const maxJSONBody = 10 << 20 // 10 MB

// maxImageBody caps how many bytes of a cover image we will read.
const maxImageBody = 20 << 20 // 20 MB

// userAgent is sent on every request; ComicVine rejects requests with an
// empty or default Go User-Agent.
const userAgent = "ComicNest/1.0"

// Client is a minimal ComicVine API client with built-in rate limiting.
type Client struct {
	// keyMu guards apiKey, which the admin panel can change at runtime
	// (SetAPIKey) without rebuilding the client, so the rate limit below
	// stays shared by every caller.
	keyMu      sync.RWMutex
	apiKey     string
	baseURL    string
	httpClient *http.Client

	mu          sync.Mutex
	lastRequest time.Time
	minInterval time.Duration
	// pausedUntil is set when ComicVine reports the rate limit; until then
	// API calls fail with ErrRateLimited without a request. Guarded by mu.
	pausedUntil time.Time
	now         func() time.Time // time.Now; replaceable in tests
}

// New returns a client; empty key yields a disabled client (Enabled() == false).
func New(apiKey string) *Client {
	return &Client{
		apiKey:  apiKey,
		baseURL: defaultBaseURL,
		httpClient: &http.Client{
			Timeout: 20 * time.Second,
		},
		minInterval: time.Second,
		now:         time.Now,
	}
}

// Enabled reports whether an API key is configured.
func (c *Client) Enabled() bool {
	return c.key() != ""
}

func (c *Client) key() string {
	c.keyMu.RLock()
	defer c.keyMu.RUnlock()
	return c.apiKey
}

// SetAPIKey replaces the API key; requests already in flight keep the old
// one. An empty key disables the client.
func (c *Client) SetAPIKey(apiKey string) {
	c.keyMu.Lock()
	c.apiKey = apiKey
	c.keyMu.Unlock()
	// The limit belongs to the key: a new key starts unpaused.
	c.mu.Lock()
	c.pausedUntil = time.Time{}
	c.mu.Unlock()
}

// RateLimited reports whether the client is pausing after ComicVine reported
// the rate limit, and until when.
func (c *Client) RateLimited() (bool, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now().Before(c.pausedUntil) {
		return true, c.pausedUntil
	}
	return false, time.Time{}
}

// rateLimitErr is the error for a call refused during the pause.
func rateLimitErr(until time.Time) error {
	return fmt.Errorf("%w (paused until %s)", ErrRateLimited, until.Format("15:04"))
}

// pause starts the RateLimitPause and returns the error to report.
func (c *Client) pause() error {
	c.mu.Lock()
	c.pausedUntil = c.now().Add(RateLimitPause)
	until := c.pausedUntil
	c.mu.Unlock()
	return rateLimitErr(until)
}

// throttle blocks, if necessary, until at least minInterval has elapsed
// since the previous request. The very first request is never delayed.
func (c *Client) throttle() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.lastRequest.IsZero() {
		if elapsed := time.Since(c.lastRequest); elapsed < c.minInterval {
			time.Sleep(c.minInterval - elapsed)
		}
	}
	c.lastRequest = time.Now()
}

// apiResponse is the common envelope wrapping every ComicVine API response.
type apiResponse struct {
	Error      string          `json:"error"`
	StatusCode int             `json:"status_code"`
	Results    json.RawMessage `json:"results"`
}

// imageField mirrors the "image" object ComicVine embeds in volumes/issues.
type imageField struct {
	SmallURL  string `json:"small_url"`
	MediumURL string `json:"medium_url"`
}

// publisherField mirrors the "publisher" object embedded in volumes.
type publisherField struct {
	Name string `json:"name"`
}

// volumeRaw is the wire format for a volume result.
type volumeRaw struct {
	ID            int              `json:"id"`
	Name          string           `json:"name"`
	StartYear     string           `json:"start_year"`
	Publisher     *publisherField  `json:"publisher"`
	CountOfIssues int              `json:"count_of_issues"`
	Description   string           `json:"description"`
	Image         *imageField      `json:"image"`
	Issues        []volumeIssueRaw `json:"issues"`
	SiteDetailURL string           `json:"site_detail_url"`
}

// volumeIssueRaw is the wire format for one entry of a volume's issue list.
type volumeIssueRaw struct {
	ID          int    `json:"id"`
	IssueNumber string `json:"issue_number"`
	Name        string `json:"name"`
}

// personCredit is the wire format for one entry of an issue's person_credits.
type personCredit struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

// issueRaw is the wire format for an issue result.
type issueRaw struct {
	ID            int            `json:"id"`
	Name          string         `json:"name"`
	IssueNumber   string         `json:"issue_number"`
	CoverDate     string         `json:"cover_date"`
	StoreDate     string         `json:"store_date"`
	Description   string         `json:"description"`
	Image         *imageField    `json:"image"`
	PersonCredits []personCredit `json:"person_credits"`
	SiteDetailURL string         `json:"site_detail_url"`

	CharacterCredits []Credit `json:"character_credits"`
	StoryArcCredits  []Credit `json:"story_arc_credits"`
}

// Volume is a ComicVine volume (roughly: a comic series/run).
type Volume struct {
	ID            int
	Name          string
	StartYear     string
	Publisher     string
	CountOfIssues int
	Description   string // plain text (HTML stripped)
	ImageURL      string // small cover URL, may be empty
	URL           string // comicvine.gamespot.com page for this volume
}

// VolumeIssue is one entry of a volume's issue list.
type VolumeIssue struct {
	ID          int
	IssueNumber string
	Name        string
}

// Issue is a single ComicVine issue with full metadata.
type Issue struct {
	ID          int
	Name        string
	IssueNumber string
	CoverDate   string // "2006-01-02" or ""
	StoreDate   string
	Description string // plain text (HTML stripped)
	Writers     string // comma-joined person names with a writer role
	Artists     string // comma-joined names with penciler/artist/inker role
	ImageURL    string // medium cover URL preferred, small as fallback
	URL         string // comicvine.gamespot.com page for this issue

	Characters []Credit // character_credits, deduplicated by id/name
	StoryArcs  []Credit // story_arc_credits, deduplicated by id/name
}

// volumeFromRaw converts the wire format into the public Volume type.
func volumeFromRaw(v volumeRaw) Volume {
	vol := Volume{
		ID:            v.ID,
		Name:          v.Name,
		StartYear:     v.StartYear,
		CountOfIssues: v.CountOfIssues,
		Description:   StripHTML(v.Description),
		URL:           v.SiteDetailURL,
	}
	if v.Publisher != nil {
		vol.Publisher = v.Publisher.Name
	}
	if v.Image != nil {
		vol.ImageURL = v.Image.SmallURL
	}
	return vol
}

// normalizeDate trims a ComicVine timestamp such as "2006-01-02 00:00:00"
// down to the date-only portion.
func normalizeDate(s string) string {
	if idx := strings.IndexByte(s, ' '); idx >= 0 {
		return s[:idx]
	}
	return s
}

// creditsFromPersons splits person_credits into deduplicated, order-preserving
// comma-joined lists of writers and artists.
func creditsFromPersons(people []personCredit) (writers, artists string) {
	var writerNames, artistNames []string
	seenWriter := make(map[string]bool)
	seenArtist := make(map[string]bool)

	for _, p := range people {
		role := strings.ToLower(p.Role)

		if strings.Contains(role, "writer") && !seenWriter[p.Name] {
			seenWriter[p.Name] = true
			writerNames = append(writerNames, p.Name)
		}

		isArtist := strings.Contains(role, "penciler") ||
			strings.Contains(role, "penciller") ||
			strings.Contains(role, "artist") ||
			strings.Contains(role, "inker")
		if isArtist && !seenArtist[p.Name] {
			seenArtist[p.Name] = true
			artistNames = append(artistNames, p.Name)
		}
	}

	return strings.Join(writerNames, ", "), strings.Join(artistNames, ", ")
}

// doRequest performs a rate-limited GET against the ComicVine API and
// returns the raw "results" payload once the envelope has been validated.
func (c *Client) doRequest(path string, params url.Values) (json.RawMessage, error) {
	apiKey := c.key()
	if apiKey == "" {
		return nil, ErrNoKey
	}

	if params == nil {
		params = url.Values{}
	}
	params.Set("api_key", apiKey)
	params.Set("format", "json")

	reqURL := strings.TrimRight(c.baseURL, "/") + path + "?" + params.Encode()

	if limited, until := c.RateLimited(); limited {
		return nil, rateLimitErr(until)
	}
	c.throttle()

	req, err := http.NewRequest(http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("comicvine: build request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("comicvine: request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONBody))
	if err != nil {
		return nil, fmt.Errorf("comicvine: read response: %w", err)
	}
	// ComicVine answers an over-limit key with HTTP 420 (or 429) or with
	// status_code 107 in a normal JSON envelope.
	if resp.StatusCode == 420 || resp.StatusCode == http.StatusTooManyRequests {
		return nil, c.pause()
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("comicvine: unexpected HTTP status %d", resp.StatusCode)
	}

	var envelope apiResponse
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("comicvine: decode response: %w", err)
	}
	if envelope.StatusCode == statusRateLimited {
		return nil, c.pause()
	}
	if envelope.StatusCode != 1 {
		return nil, fmt.Errorf("comicvine: api error: %s", envelope.Error)
	}

	return envelope.Results, nil
}

// TestKey performs a minimal authenticated request (the "types" resource,
// which needs no query) to check that the API key is valid — used by the
// admin panel's "Test Connection" button, before the key is saved.
func (c *Client) TestKey() error {
	if !c.Enabled() {
		return ErrNoKey
	}
	_, err := c.doRequest("/types/", nil)
	return err
}

// SearchVolumes queries volumes by name (max ~20 results).
func (c *Client) SearchVolumes(query string) ([]Volume, error) {
	if !c.Enabled() {
		return nil, ErrNoKey
	}

	params := url.Values{}
	params.Set("resources", "volume")
	params.Set("query", query)
	params.Set("limit", "20")
	params.Set("field_list", "id,name,start_year,publisher,count_of_issues,description,image,site_detail_url")

	raw, err := c.doRequest("/search/", params)
	if err != nil {
		return nil, err
	}

	var items []volumeRaw
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("comicvine: decode search results: %w", err)
	}

	volumes := make([]Volume, 0, len(items))
	for _, it := range items {
		volumes = append(volumes, volumeFromRaw(it))
	}
	return volumes, nil
}

// GetVolume fetches one volume and its issue list.
func (c *Client) GetVolume(id int) (*Volume, []VolumeIssue, error) {
	if !c.Enabled() {
		return nil, nil, ErrNoKey
	}

	params := url.Values{}
	params.Set("field_list", "id,name,start_year,publisher,count_of_issues,description,image,issues,site_detail_url")

	raw, err := c.doRequest(fmt.Sprintf("/volume/4050-%d/", id), params)
	if err != nil {
		return nil, nil, err
	}

	var item volumeRaw
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, nil, fmt.Errorf("comicvine: decode volume result: %w", err)
	}

	vol := volumeFromRaw(item)

	issues := make([]VolumeIssue, 0, len(item.Issues))
	for _, is := range item.Issues {
		issues = append(issues, VolumeIssue{
			ID:          is.ID,
			IssueNumber: is.IssueNumber,
			Name:        is.Name,
		})
	}

	return &vol, issues, nil
}

// GetIssue fetches full metadata of one issue.
func (c *Client) GetIssue(id int) (*Issue, error) {
	if !c.Enabled() {
		return nil, ErrNoKey
	}

	params := url.Values{}
	params.Set("field_list", "id,name,issue_number,cover_date,store_date,description,image,person_credits,character_credits,story_arc_credits,site_detail_url")

	raw, err := c.doRequest(fmt.Sprintf("/issue/4000-%d/", id), params)
	if err != nil {
		return nil, err
	}

	var item issueRaw
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, fmt.Errorf("comicvine: decode issue result: %w", err)
	}

	issue := &Issue{
		ID:          item.ID,
		Name:        item.Name,
		IssueNumber: item.IssueNumber,
		CoverDate:   normalizeDate(item.CoverDate),
		StoreDate:   normalizeDate(item.StoreDate),
		Description: StripHTML(item.Description),
		URL:         item.SiteDetailURL,
	}

	if item.Image != nil {
		if item.Image.MediumURL != "" {
			issue.ImageURL = item.Image.MediumURL
		} else {
			issue.ImageURL = item.Image.SmallURL
		}
	}

	issue.Writers, issue.Artists = creditsFromPersons(item.PersonCredits)
	issue.Characters = cleanCredits(item.CharacterCredits)
	issue.StoryArcs = cleanCredits(item.StoryArcCredits)

	return issue, nil
}

// ListedIssue is one entry of an /issues/ listing: an issue with its volume
// and dates, but without the credits/description GetIssue returns.
type ListedIssue struct {
	ID          int
	VolumeID    int
	IssueNumber string
	Name        string
	CoverDate   string
	StoreDate   string
	URL         string
}

// listPageSize is the /issues/ page size (ComicVine's maximum is 100).
const listPageSize = 100

// maxListPages bounds how many pages one listing may fetch.
const maxListPages = 30

// volumeBatch is how many volume ids go into one /issues/ filter.
const volumeBatch = 40

// listIssues pages through /issues/ with a raw filter expression.
func (c *Client) listIssues(filter string) ([]ListedIssue, error) {
	var out []ListedIssue
	for page := 0; page < maxListPages; page++ {
		params := url.Values{}
		params.Set("filter", filter)
		params.Set("field_list", "id,name,issue_number,cover_date,store_date,volume,site_detail_url")
		params.Set("sort", "id:asc")
		params.Set("limit", fmt.Sprint(listPageSize))
		params.Set("offset", fmt.Sprint(page*listPageSize))

		raw, err := c.doRequest("/issues/", params)
		if err != nil {
			return nil, err
		}
		var items []struct {
			ID            int    `json:"id"`
			Name          string `json:"name"`
			IssueNumber   string `json:"issue_number"`
			CoverDate     string `json:"cover_date"`
			StoreDate     string `json:"store_date"`
			SiteDetailURL string `json:"site_detail_url"`
			Volume        *struct {
				ID int `json:"id"`
			} `json:"volume"`
		}
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, fmt.Errorf("comicvine: decode issues list: %w", err)
		}
		for _, it := range items {
			li := ListedIssue{
				ID:          it.ID,
				IssueNumber: it.IssueNumber,
				Name:        it.Name,
				CoverDate:   normalizeDate(it.CoverDate),
				StoreDate:   normalizeDate(it.StoreDate),
				URL:         it.SiteDetailURL,
			}
			if it.Volume != nil {
				li.VolumeID = it.Volume.ID
			}
			out = append(out, li)
		}
		if len(items) < listPageSize {
			break
		}
	}
	return out, nil
}

// GetVolumeIssues fetches every issue of a volume with its dates (the issue
// list GetVolume embeds carries no dates). Costs one request per 100 issues.
func (c *Client) GetVolumeIssues(volumeID int) ([]ListedIssue, error) {
	if !c.Enabled() {
		return nil, ErrNoKey
	}
	issues, err := c.listIssues(fmt.Sprintf("volume:%d", volumeID))
	if err != nil {
		return nil, err
	}
	for i := range issues {
		if issues[i].VolumeID == 0 {
			issues[i].VolumeID = volumeID
		}
	}
	return issues, nil
}

// RecentIssues fetches issues of the given volumes whose store date lies in
// [from, to] ("YYYY-MM-DD"), batching many volume ids per request:
// filter=volume:ID1|ID2|…,store_date:FROM|TO.
func (c *Client) RecentIssues(volumeIDs []int, from, to string) ([]ListedIssue, error) {
	if !c.Enabled() {
		return nil, ErrNoKey
	}
	var out []ListedIssue
	for start := 0; start < len(volumeIDs); start += volumeBatch {
		end := min(start+volumeBatch, len(volumeIDs))
		ids := make([]string, 0, end-start)
		for _, id := range volumeIDs[start:end] {
			ids = append(ids, fmt.Sprint(id))
		}
		filter := fmt.Sprintf("volume:%s,store_date:%s|%s", strings.Join(ids, "|"), from, to)
		issues, err := c.listIssues(filter)
		if err != nil {
			return out, err
		}
		out = append(out, issues...)
	}
	return out, nil
}

// NewWithBaseURL is New with a custom API root and request spacing (tests of
// other packages point it at an httptest server).
func NewWithBaseURL(apiKey, baseURL string, minInterval time.Duration) *Client {
	c := New(apiKey)
	c.baseURL = baseURL
	c.minInterval = minInterval
	return c
}

// DownloadImage fetches a cover image (20 MB limit).
func (c *Client) DownloadImage(imgURL string) ([]byte, error) {
	if !c.Enabled() {
		return nil, ErrNoKey
	}

	c.throttle()

	req, err := http.NewRequest(http.MethodGet, imgURL, nil)
	if err != nil {
		return nil, fmt.Errorf("comicvine: build image request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("comicvine: image request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("comicvine: unexpected HTTP status %d for image", resp.StatusCode)
	}

	contentType := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "image/") {
		return nil, fmt.Errorf("comicvine: unexpected content type %q for image", contentType)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBody))
	if err != nil {
		return nil, fmt.Errorf("comicvine: read image: %w", err)
	}

	return data, nil
}

// reBreakTags matches HTML constructs that should become a newline instead
// of being silently dropped, so paragraphs/lines don't run together.
var reBreakTags = regexp.MustCompile(`(?i)<br\s*/?>|</p>|</li>`)

// reAnyTag matches any remaining HTML tag.
var reAnyTag = regexp.MustCompile(`(?s)<[^>]*>`)

// reExtraNewlines collapses runs of 3+ newlines down to two.
var reExtraNewlines = regexp.MustCompile(`\n{3,}`)

// StripHTML reduces an HTML fragment to readable plain text.
func StripHTML(s string) string {
	if s == "" {
		return ""
	}

	s = reBreakTags.ReplaceAllString(s, "\n")
	s = reAnyTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = reExtraNewlines.ReplaceAllString(s, "\n\n")

	return strings.TrimSpace(s)
}
