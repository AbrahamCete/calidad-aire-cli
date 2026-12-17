package aire

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// DefaultBaseURL is the official MITECO GeoServer WFS 2.0.0 OWS endpoint.
	DefaultBaseURL = "https://gis.miteco.gob.es/geoserver/evaluacionambiental/ows"

	defaultHTTPTimeout      = 25 * time.Second
	defaultRetryDelay       = 400 * time.Millisecond
	maxRetryAfterSecs       = 5
	maxRetryAfterDelay      = time.Duration(maxRetryAfterSecs) * time.Second
	maxRedirects            = 4
	defaultMaxResponseBytes = 16 << 20 // 16 MiB decompressed response cap
	maxExceptionBodyBytes   = 64 << 10 // 64 KiB cap when parsing XML ExceptionReport
	catalogCacheTTL         = 30 * time.Minute
	userAgent               = "calidad-aire-cli/0.1 (+https://github.com/AbrahamCete/calidad-aire-cli)"
)

type nonRetryableError struct {
	err error
}

func (e *nonRetryableError) Error() string { return e.err.Error() }
func (e *nonRetryableError) Unwrap() error { return e.err }

// ClientOption configures a Client.
type ClientOption func(*Client)

// WithBaseURL overrides the upstream WFS URL (must be validated via ValidateLoopbackBaseURL when from env).
func WithBaseURL(raw string) ClientOption {
	return func(c *Client) {
		c.baseURL = strings.TrimRight(strings.TrimSpace(raw), "/")
	}
}

// WithHTTPClient injects a custom *http.Client (tests/custom transport).
func WithHTTPClient(hc *http.Client) ClientOption {
	return func(c *Client) {
		if hc != nil {
			c.httpClient = hc
		}
	}
}

// WithRetryDelay overrides the transient retry backoff (0 disables sleep in tests).
func WithRetryDelay(d time.Duration) ClientOption {
	return func(c *Client) {
		if d >= 0 {
			c.retryDelay = d
		}
	}
}

// WithNowFunc overrides the clock for deterministic tests.
func WithNowFunc(fn func() time.Time) ClientOption {
	return func(c *Client) {
		if fn != nil {
			c.nowFunc = fn
		}
	}
}

func withMaxResponseBytes(limit int64) ClientOption {
	return func(c *Client) {
		if limit > 0 {
			c.maxResponseBytes = limit
		}
	}
}

func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

// ValidateLoopbackBaseURL strictly validates a CALIDAD_AIRE_BASE_URL override for local testing only.
// Rejects non-loopback hosts, Unicode lookalikes (e.g. localhoſt), unbracketed IPv6 authorities,
// userinfo, queries, ForceQuery, fragments, zone IDs, and empty ports.
func ValidateLoopbackBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", &ValidationError{Message: "CALIDAD_AIRE_BASE_URL must not be empty"}
	}
	if strings.Contains(trimmed, "#") {
		return "", &ValidationError{Message: "CALIDAD_AIRE_BASE_URL must not contain a fragment"}
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", &ValidationError{Message: "CALIDAD_AIRE_BASE_URL is not a valid URL"}
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", &ValidationError{Message: "CALIDAD_AIRE_BASE_URL must use http or https"}
	}
	if u.User != nil {
		return "", &ValidationError{Message: "CALIDAD_AIRE_BASE_URL must not include credentials"}
	}
	if u.RawQuery != "" || u.ForceQuery {
		return "", &ValidationError{Message: "CALIDAD_AIRE_BASE_URL must not include query parameters"}
	}
	if u.Fragment != "" {
		return "", &ValidationError{Message: "CALIDAD_AIRE_BASE_URL must not include a fragment"}
	}
	if u.Host == "" {
		return "", &ValidationError{Message: "CALIDAD_AIRE_BASE_URL must include a loopback host"}
	}
	if strings.HasSuffix(u.Host, ":") {
		return "", &ValidationError{Message: "CALIDAD_AIRE_BASE_URL must not contain an empty port"}
	}
	if strings.Count(u.Host, ":") > 1 && !strings.HasPrefix(u.Host, "[") {
		return "", &ValidationError{Message: "CALIDAD_AIRE_BASE_URL IPv6 addresses must be enclosed in brackets"}
	}
	host := u.Hostname()
	port := u.Port()
	if port != "" {
		p, err := strconv.Atoi(port)
		if err != nil || p < 1 || p > 65535 {
			return "", &ValidationError{Message: "CALIDAD_AIRE_BASE_URL has an invalid port"}
		}
	}
	if !isLoopbackHost(host) {
		return "", &ValidationError{Message: "CALIDAD_AIRE_BASE_URL is restricted to loopback hosts (localhost, 127.0.0.1, ::1)"}
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func isLoopbackHost(host string) bool {
	if equalFoldASCII(host, "localhost") {
		return true
	}
	if strings.Contains(host, "%") {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Client is a hardened read-only HTTP client for MITECO GeoServer WFS 2.0.0.
type Client struct {
	baseURL          string
	httpClient       *http.Client
	retryDelay       time.Duration
	nowFunc          func() time.Time
	maxResponseBytes int64

	cacheMu           sync.Mutex
	cachedStations    []Station
	cacheExpiry       time.Time
	cacheGen          uint64
	cacheCommittedGen uint64
}

// NewClient constructs a hardened read-only MITECO WFS client.
func NewClient(opts ...ClientOption) *Client {
	c := &Client{
		baseURL:          DefaultBaseURL,
		retryDelay:       defaultRetryDelay,
		nowFunc:          time.Now,
		maxResponseBytes: defaultMaxResponseBytes,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	if c.httpClient == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		c.httpClient = &http.Client{
			Transport:     tr,
			CheckRedirect: makeRedirectChecker(c.baseURL),
		}
	} else {
		cloned := *c.httpClient
		cloned.CheckRedirect = makeRedirectChecker(c.baseURL)
		c.httpClient = &cloned
	}
	return c
}

func canonicalPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if equalFoldASCII(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

// makeRedirectChecker enforces strict 3-tuple RFC 6454 origin parity (scheme, host, port).
func makeRedirectChecker(baseRaw string) func(req *http.Request, via []*http.Request) error {
	baseU, _ := url.Parse(baseRaw)
	return func(req *http.Request, via []*http.Request) error {
		if len(via) > maxRedirects {
			return &nonRetryableError{err: &UpstreamError{Message: "upstream exceeded redirect limit"}}
		}
		orig := baseU
		if orig == nil && len(via) > 0 {
			orig = via[0].URL
		}
		if orig == nil || req.URL == nil {
			return &nonRetryableError{err: &UpstreamError{Message: "upstream redirect target could not be verified"}}
		}
		if !equalFoldASCII(orig.Scheme, req.URL.Scheme) {
			return &nonRetryableError{err: &UpstreamError{Message: "upstream attempted cross-scheme redirect (blocked)"}}
		}
		if !equalFoldASCII(orig.Hostname(), req.URL.Hostname()) || canonicalPort(orig) != canonicalPort(req.URL) {
			return &nonRetryableError{err: &UpstreamError{Message: "upstream attempted cross-origin redirect (blocked)"}}
		}
		if req.URL.User != nil {
			return &nonRetryableError{err: &UpstreamError{Message: "upstream redirect contained credentials (blocked)"}}
		}
		return nil
	}
}

func (c *Client) buildWFSURL(q url.Values) string {
	base := c.baseURL
	if u, err := url.Parse(base); err == nil && u.Path == "" {
		base += "/"
	}
	return base + "?" + q.Encode()
}

// Pollutants returns the static list of supported MITECO WFS hourly pollutant layers.
func (c *Client) Pollutants() *PollutantsResult {
	ps := SupportedPollutants()
	return &PollutantsResult{
		Count:        len(ps),
		Pollutants:   ps,
		MetadataNote: pollutantsWFSNote,
		Source:       sourceMITECO,
	}
}

// Stations returns normalized MITECO monitoring stations filtered by opts.
func (c *Client) Stations(ctx context.Context, opts StationFilterOptions) (*StationListResult, error) {
	if err := ValidateStationFilterOptions(opts); err != nil {
		return nil, err
	}
	all, err := c.allStations(ctx)
	if err != nil {
		return nil, err
	}
	filtered := FilterStations(all, opts)
	totalMatched := len(filtered)
	if opts.Limit > 0 && len(filtered) > opts.Limit {
		filtered = filtered[:opts.Limit]
	}
	if filtered == nil {
		filtered = []Station{}
	}
	return &StationListResult{
		RetrievedAt:  c.nowFunc().UTC().Format(time.RFC3339),
		TotalMatched: totalMatched,
		Count:        len(filtered),
		Stations:     filtered,
		MetadataNote: stationsMetadata,
		Source:       sourceMITECO,
	}, nil
}

// ResolveStation resolves one station from the MITECO network by European code, national code, or name.
func (c *Client) ResolveStation(ctx context.Context, query string) (Station, error) {
	if err := ValidateStationQuery(query); err != nil {
		return Station{}, err
	}
	all, err := c.allStations(ctx)
	if err != nil {
		return Station{}, err
	}
	return ResolveStation(all, query)
}

// StationDetail resolves one station and concurrently fetches its latest available hourly reading
// across all 5 MITECO WFS hourly pollutant layers (NO2, O3, PM10, PM25, SO2).
func (c *Client) StationDetail(ctx context.Context, query string) (*StationDetailResult, error) {
	st, err := c.ResolveStation(ctx, query)
	if err != nil {
		return nil, err
	}

	cql, err := buildSingleStationCQL(st)
	if err != nil {
		return nil, err
	}

	stationByEU := map[string]Station{}
	stationByNat := map[string]Station{}
	if st.EuropeanCode != "" {
		stationByEU[st.EuropeanCode] = st
	}
	if st.NationalCode != "" {
		stationByNat[st.NationalCode] = st
	}

	pollutants := SupportedPollutants()
	type layerResult struct {
		reading *Reading
		err     error
	}
	results := make([]layerResult, len(pollutants))
	var wg sync.WaitGroup
	wg.Add(len(pollutants))
	for i, poll := range pollutants {
		go func(idx int, p PollutantInfo) {
			defer wg.Done()
			rs, _, fetchErr := c.fetchReadingsLayer(ctx, p, cql, 1, stationByEU, stationByNat)
			if fetchErr != nil {
				results[idx] = layerResult{err: fetchErr}
				return
			}
			if len(rs) > 0 {
				r := rs[0]
				results[idx] = layerResult{reading: &r}
			}
		}(i, poll)
	}
	wg.Wait()

	latest := make([]Reading, 0, len(pollutants))
	available := make([]string, 0, len(pollutants))
	for _, res := range results {
		if res.err != nil {
			return nil, res.err
		}
		if res.reading != nil {
			latest = append(latest, *res.reading)
			available = append(available, res.reading.Pollutant)
		}
	}

	return &StationDetailResult{
		Station:             st,
		RetrievedAt:         c.nowFunc().UTC().Format(time.RFC3339),
		PollutantsAvailable: available,
		LatestReadings:      latest,
		MetadataNote:        readingsMetadata,
		Source:              sourceMITECO,
	}, nil
}

// Readings fetches the latest hourly readings for one pollutant, optionally filtered by station or municipality.
func (c *Client) Readings(ctx context.Context, opts ReadingsOptions) (*ReadingsResult, error) {
	poll, err := ValidateReadingsOptions(opts)
	if err != nil {
		return nil, err
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 20
	}

	// Fetch station catalog to resolve filters and enrich readings with municipality/province/CCAA/timezone.
	allStations, err := c.allStations(ctx)
	if err != nil {
		return nil, err
	}
	stationByEU := make(map[string]Station, len(allStations))
	stationByNat := make(map[string]Station, len(allStations))
	for _, st := range allStations {
		if st.EuropeanCode != "" {
			stationByEU[st.EuropeanCode] = st
		}
		if st.NationalCode != "" {
			stationByNat[st.NationalCode] = st
		}
	}

	var (
		cqlFilter    string
		resolvedSt   *Station
		resolvedMuni string
		warnings     []string
	)
	if strings.TrimSpace(opts.Station) != "" {
		st, err := ResolveStation(allStations, opts.Station)
		if err != nil {
			return nil, err
		}
		resolvedSt = &st
		cqlFilter, err = buildSingleStationCQL(st)
		if err != nil {
			return nil, err
		}
	} else if strings.TrimSpace(opts.Municipality) != "" {
		matched := FilterStations(allStations, StationFilterOptions{Municipality: opts.Municipality})
		if len(matched) == 0 {
			return nil, &NotFoundError{Message: fmt.Sprintf("no MITECO stations found for municipality %q", strings.TrimSpace(opts.Municipality))}
		}
		resolvedMuni = strings.TrimSpace(opts.Municipality)
		codes := make([]string, 0, len(matched))
		for _, st := range matched {
			if st.EuropeanCode != "" {
				codes = append(codes, st.EuropeanCode)
			}
		}
		if len(codes) == 0 {
			return nil, &NotFoundError{Message: fmt.Sprintf("matched stations for municipality %q have no European station codes", resolvedMuni)}
		}
		if len(codes) > maxCQLInCodes {
			warnings = append(warnings, fmt.Sprintf("municipality filter matched %d stations; querying the first %d station codes in WFS CQL_FILTER", len(codes), maxCQLInCodes))
			codes = codes[:maxCQLInCodes]
		}
		cqlFilter, err = BuildStationCodeCQLFilter(codes)
		if err != nil {
			return nil, err
		}
	}

	readings, totalAvail, err := c.fetchReadingsLayer(ctx, poll, cqlFilter, limit, stationByEU, stationByNat)
	if err != nil {
		return nil, err
	}
	if readings == nil {
		readings = []Reading{}
	}

	return &ReadingsResult{
		Pollutant:      poll,
		Station:        resolvedSt,
		Municipality:   resolvedMuni,
		RetrievedAt:    c.nowFunc().UTC().Format(time.RFC3339),
		TotalAvailable: totalAvail,
		Count:          len(readings),
		Readings:       readings,
		Warnings:       warnings,
		MetadataNote:   readingsMetadata,
		Source:         sourceMITECO,
	}, nil
}

// NearestStations finds the closest MITECO monitoring stations to a WGS84 coordinate pair.
func (c *Client) NearestStations(ctx context.Context, opts NearestOptions) (*NearestStationsResult, error) {
	if err := ValidateNearestOptions(opts); err != nil {
		return nil, err
	}
	all, err := c.allStations(ctx)
	if err != nil {
		return nil, err
	}
	totalWithin, nearest := FindNearestStations(all, opts)
	return &NearestStationsResult{
		QueryLat:          opts.Lat,
		QueryLon:          opts.Lon,
		RadiusKM:          opts.RadiusKM,
		RetrievedAt:       c.nowFunc().UTC().Format(time.RFC3339),
		TotalWithinRadius: totalWithin,
		Count:             len(nearest),
		Stations:          nearest,
		MetadataNote:      nearestMetadata,
		Source:            sourceMITECO,
	}, nil
}

func buildSingleStationCQL(st Station) (string, error) {
	if st.EuropeanCode != "" {
		return BuildStationCodeCQLFilter([]string{st.EuropeanCode})
	}
	if st.NationalCode != "" {
		return BuildNationalCodeCQLFilter([]string{st.NationalCode})
	}
	return "", &UpstreamError{Message: "resolved station is missing both european_code and national_code"}
}

func (c *Client) allStations(ctx context.Context) ([]Station, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	now := c.nowFunc()
	c.cacheMu.Lock()
	if len(c.cachedStations) > 0 && now.Before(c.cacheExpiry) {
		cp := make([]Station, len(c.cachedStations))
		copy(cp, c.cachedStations)
		c.cacheMu.Unlock()
		return cp, nil
	}
	c.cacheGen++
	gen := c.cacheGen
	c.cacheMu.Unlock()

	q := url.Values{}
	q.Set("service", "WFS")
	q.Set("version", "2.0.0")
	q.Set("request", "GetFeature")
	q.Set("typeNames", LayerStations)
	q.Set("outputFormat", "application/json")
	q.Set("srsName", "EPSG:4326")

	body, err := c.getWFSJSONObject(ctx, c.buildWFSURL(q), "stations_catalog")
	if err != nil {
		return nil, err
	}
	var fc rawFeatureCollection
	if err := json.Unmarshal(body, &fc); err != nil {
		return nil, &UpstreamError{Message: "MITECO stations endpoint returned invalid GeoJSON schema"}
	}
	stations, err := normalizeStations(fc)
	if err != nil {
		return nil, err
	}

	c.cacheMu.Lock()
	if gen > c.cacheCommittedGen {
		stored := make([]Station, len(stations))
		copy(stored, stations)
		c.cachedStations = stored
		c.cacheExpiry = c.nowFunc().Add(catalogCacheTTL)
		c.cacheCommittedGen = gen
	}
	c.cacheMu.Unlock()

	out := make([]Station, len(stations))
	copy(out, stations)
	return out, nil
}

func (c *Client) fetchReadingsLayer(
	ctx context.Context,
	poll PollutantInfo,
	cqlFilter string,
	limit int,
	stationByEU map[string]Station,
	stationByNat map[string]Station,
) ([]Reading, int, error) {
	q := url.Values{}
	q.Set("service", "WFS")
	q.Set("version", "2.0.0")
	q.Set("request", "GetFeature")
	q.Set("typeNames", poll.WFSLayer)
	q.Set("outputFormat", "application/json")
	q.Set("srsName", "EPSG:4326")
	q.Set("sortBy", "fecha D")
	q.Set("count", strconv.Itoa(limit))
	if cqlFilter != "" {
		q.Set("CQL_FILTER", cqlFilter)
	}

	label := "readings_" + poll.Code
	body, err := c.getWFSJSONObject(ctx, c.buildWFSURL(q), label)
	if err != nil {
		return nil, 0, err
	}
	var fc rawFeatureCollection
	if err := json.Unmarshal(body, &fc); err != nil {
		return nil, 0, &UpstreamError{Message: fmt.Sprintf("MITECO %s endpoint returned invalid GeoJSON schema", label)}
	}
	return normalizeReadings(poll, fc, stationByEU, stationByNat)
}

func (c *Client) getWFSJSONObject(ctx context.Context, endpoint, routeLabel string) ([]byte, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultHTTPTimeout)
		defer cancel()
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		body, retryWait, err := c.doSingleGET(ctx, endpoint, routeLabel)
		if err == nil {
			return body, nil
		}
		lastErr = err

		var nr *nonRetryableError
		if errors.As(err, &nr) {
			return nil, nr.err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt == 0 {
			wait := retryWait
			if wait < 0 {
				return nil, err
			}
			if wait == 0 {
				wait = c.retryDelay
			}
			if wait > 0 {
				if dl, ok := ctx.Deadline(); ok && time.Until(dl) <= wait {
					return nil, err
				}
				timer := time.NewTimer(wait)
				select {
				case <-timer.C:
				case <-ctx.Done():
					timer.Stop()
					return nil, ctx.Err()
				}
			}
		}
	}
	return nil, lastErr
}

func (c *Client) doSingleGET(ctx context.Context, endpoint, routeLabel string) ([]byte, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, -1, &nonRetryableError{err: &UpstreamError{Message: fmt.Sprintf("failed to build request for %s", routeLabel)}}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, -1, ctx.Err()
		}
		var nr *nonRetryableError
		if errors.As(err, &nr) {
			return nil, -1, nr
		}
		if isMalformedRedirectError(err) {
			return nil, -1, &nonRetryableError{err: &UpstreamError{Message: fmt.Sprintf("upstream returned malformed redirect target on %s", routeLabel)}}
		}
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return nil, 0, context.DeadlineExceeded
		}
		return nil, 0, &UpstreamError{Message: fmt.Sprintf("network error fetching %s", routeLabel)}
	}
	defer resp.Body.Close()

	// Classify 403/429 immediately at headers without reading body or retrying.
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		ra := strings.TrimSpace(resp.Header.Get("Retry-After"))
		return nil, -1, &nonRetryableError{err: &UpstreamError{
			StatusCode: resp.StatusCode,
			Blocked:    true,
			RetryAfter: ra,
			Message:    fmt.Sprintf("MITECO WFS blocked or rate-limited %s (HTTP %d)", routeLabel, resp.StatusCode),
		}}
	}

	if resp.StatusCode == http.StatusServiceUnavailable {
		ra := strings.TrimSpace(resp.Header.Get("Retry-After"))
		wait, ok := parseBoundedRetryAfter(ra, c.nowFunc())
		if !ok {
			return nil, -1, &nonRetryableError{err: &UpstreamError{
				StatusCode: resp.StatusCode,
				RetryAfter: ra,
				Message:    fmt.Sprintf("MITECO WFS service unavailable on %s (HTTP 503)", routeLabel),
			}}
		}
		return nil, wait, &UpstreamError{
			StatusCode: resp.StatusCode,
			RetryAfter: ra,
			Message:    fmt.Sprintf("MITECO WFS service unavailable on %s (HTTP 503)", routeLabel),
		}
	}

	if resp.StatusCode == http.StatusInternalServerError || resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusGatewayTimeout {
		return nil, 0, &UpstreamError{
			StatusCode: resp.StatusCode,
			Message:    fmt.Sprintf("MITECO WFS server error on %s (HTTP %d)", routeLabel, resp.StatusCode),
		}
	}

	if resp.StatusCode != http.StatusOK {
		if msg := readBoundedOWSException(resp.Body, resp.Header.Get("Content-Type")); msg != "" {
			return nil, -1, &nonRetryableError{err: &UpstreamError{
				StatusCode: resp.StatusCode,
				Message:    fmt.Sprintf("MITECO WFS exception on %s (HTTP %d): %s", routeLabel, resp.StatusCode, msg),
			}}
		}
		return nil, -1, &nonRetryableError{err: &UpstreamError{
			StatusCode: resp.StatusCode,
			Message:    fmt.Sprintf("MITECO WFS returned unexpected HTTP %d on %s", resp.StatusCode, routeLabel),
		}}
	}

	limit := c.maxResponseBytes
	if limit <= 0 {
		limit = defaultMaxResponseBytes
	}
	limited := io.LimitReader(resp.Body, limit+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		if ctx.Err() != nil {
			return nil, -1, ctx.Err()
		}
		return nil, 0, &UpstreamError{Message: fmt.Sprintf("interrupted response reading %s", routeLabel)}
	}
	if int64(len(body)) > limit {
		return nil, -1, &nonRetryableError{err: &UpstreamError{Message: fmt.Sprintf("MITECO WFS response for %s exceeded %d-byte safety limit", routeLabel, limit)}}
	}
	if !utf8.Valid(body) {
		return nil, -1, &nonRetryableError{err: &UpstreamError{Message: fmt.Sprintf("MITECO WFS response for %s contained invalid UTF-8", routeLabel)}}
	}

	trimmed := trimJSONWhitespace(body)
	if len(trimmed) == 0 {
		return nil, -1, &nonRetryableError{err: &UpstreamError{Message: fmt.Sprintf("MITECO WFS response for %s was empty", routeLabel)}}
	}
	// GeoServer may return HTTP 200 with an XML ExceptionReport on certain WFS faults.
	if trimmed[0] == '<' {
		if msg := parseOWSExceptionXML(trimmed); msg != "" {
			return nil, -1, &nonRetryableError{err: &UpstreamError{
				StatusCode: resp.StatusCode,
				Message:    fmt.Sprintf("MITECO WFS exception on %s: %s", routeLabel, msg),
			}}
		}
		return nil, -1, &nonRetryableError{err: &UpstreamError{Message: fmt.Sprintf("MITECO WFS response for %s returned XML instead of GeoJSON", routeLabel)}}
	}
	if trimmed[0] != '{' || !json.Valid(trimmed) {
		return nil, -1, &nonRetryableError{err: &UpstreamError{Message: fmt.Sprintf("MITECO WFS response for %s was not a valid JSON object", routeLabel)}}
	}
	return trimmed, 0, nil
}

func readBoundedOWSException(r io.Reader, contentType string) string {
	ct := strings.ToLower(contentType)
	if ct != "" && !strings.Contains(ct, "xml") && !strings.Contains(ct, "text/plain") {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(r, maxExceptionBodyBytes))
	if err != nil || len(b) == 0 || !utf8.Valid(b) {
		return ""
	}
	return parseOWSExceptionXML(b)
}

func parseOWSExceptionXML(raw []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var texts []string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if se.Name.Local == "ExceptionText" || se.Name.Local == "ServiceException" {
			var text string
			if err := dec.DecodeElement(&text, &se); err == nil {
				cleaned := cleanSingleLine(text, 240)
				if cleaned != "" {
					texts = append(texts, cleaned)
				}
			}
		}
	}
	return strings.Join(texts, "; ")
}

func cleanSingleLine(s string, maxRunes int) string {
	var b strings.Builder
	count := 0
	prevSpace := false
	for _, r := range strings.TrimSpace(s) {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			r = ' '
		}
		if r == ' ' {
			if prevSpace || count == 0 {
				continue
			}
			prevSpace = true
		} else {
			prevSpace = false
		}
		if count >= maxRunes {
			break
		}
		b.WriteRune(r)
		count++
	}
	return strings.TrimSpace(b.String())
}

func trimJSONWhitespace(b []byte) []byte {
	start := 0
	for start < len(b) && (b[start] == ' ' || b[start] == '\t' || b[start] == '\r' || b[start] == '\n') {
		start++
	}
	end := len(b)
	for end > start && (b[end-1] == ' ' || b[end-1] == '\t' || b[end-1] == '\r' || b[end-1] == '\n') {
		end--
	}
	return b[start:end]
}

func isMalformedRedirectError(err error) bool {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		msg := strings.ToLower(urlErr.Err.Error())
		if strings.Contains(msg, "location") || strings.Contains(msg, "invalid url escape") || strings.Contains(msg, "missing protocol scheme") || strings.Contains(msg, "invalid port") {
			return true
		}
	}
	return false
}

// parseBoundedRetryAfter parses RFC 9110 Retry-After (unsigned delay-seconds or HTTP-date).
func parseBoundedRetryAfter(val string, now time.Time) (time.Duration, bool) {
	if val == "" {
		return 0, true
	}
	allDigits := true
	for i := 0; i < len(val); i++ {
		if val[i] < '0' || val[i] > '9' {
			allDigits = false
			break
		}
	}
	if allDigits {
		secs, err := strconv.ParseUint(val, 10, 64)
		if err != nil || secs > maxRetryAfterSecs {
			return -1, false
		}
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(val); err == nil {
		d := t.Sub(now)
		if d < 0 {
			return 0, true
		}
		if d > maxRetryAfterDelay {
			return -1, false
		}
		return d, true
	}
	return -1, false
}
