package aire

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// DefaultBaseURL is the official MITECO GeoServer WFS 2.0.0 OWS endpoint.
	DefaultBaseURL = "https://gis.miteco.gob.es/geoserver/evaluacionambiental/ows"

	defaultHTTPTimeout       = 25 * time.Second
	defaultRetryDelay        = 400 * time.Millisecond
	maxRetryAfterSecs        = 5
	maxRetryAfterDelay       = time.Duration(maxRetryAfterSecs) * time.Second
	maxRedirects             = 4
	defaultMaxResponseBytes  = 16 << 20 // 16 MiB decompressed response cap
	maxExceptionBodyBytes    = 64 << 10 // 64 KiB cap when parsing XML ExceptionReport
	maxExceptionMessages     = 3
	maxExceptionMessageRunes = 160
	maxExceptionTotalRunes   = 320
	maxCatalogPages          = 20
	catalogCacheTTL          = 30 * time.Minute
	userAgent                = "calidad-aire-cli/0.1 (+https://github.com/AbrahamCete/calidad-aire-cli)"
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
		trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
		if u, err := url.Parse(trimmed); err == nil && isLoopbackHost(u.Hostname()) {
			c.baseURL = canonicalizeURLOrigin(u)
			c.loopbackOverride = true
		} else {
			c.baseURL = trimmed
		}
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

func canonicalizeURLOrigin(u *url.URL) string {
	cloned := *u
	cloned.Scheme = strings.ToLower(cloned.Scheme)
	host := strings.ToLower(cloned.Hostname())
	port := cloned.Port()
	if strings.Contains(host, ":") {
		if port != "" {
			cloned.Host = "[" + host + "]:" + port
		} else {
			cloned.Host = "[" + host + "]"
		}
	} else {
		if port != "" {
			cloned.Host = host + ":" + port
		} else {
			cloned.Host = host
		}
	}
	return strings.TrimRight(cloned.String(), "/")
}

// ValidateLoopbackBaseURL strictly validates a CALIDAD_AIRE_BASE_URL override for local testing only.
// Rejects non-loopback hosts, Unicode lookalikes (e.g. localhoſt), unbracketed IPv6 authorities,
// userinfo, queries, ForceQuery, fragments, zone IDs, and empty ports.
// Returns the canonicalized lowercase scheme/host URL.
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
	if !equalFoldASCII(u.Scheme, "http") && !equalFoldASCII(u.Scheme, "https") {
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
		return "", &ValidationError{Message: "CALIDAD_AIRE_BASE_URL is restricted to loopback hosts (localhost or loopback IP)"}
	}
	return canonicalizeURLOrigin(u), nil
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

// makeLoopbackDialContext resolves host and dials ONLY loopback IPs (H01).
func makeLoopbackDialContext() func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, &nonRetryableError{err: &UpstreamError{Message: "loopback override target address is invalid"}}
		}
		if !isLoopbackHost(host) {
			return nil, &nonRetryableError{err: &UpstreamError{Message: "loopback override refused non-loopback dial host"}}
		}
		if ip := net.ParseIP(host); ip != nil {
			if !ip.IsLoopback() {
				return nil, &nonRetryableError{err: &UpstreamError{Message: "loopback override refused non-loopback IP"}}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil || len(ips) == 0 {
			return nil, &UpstreamError{Message: "failed to resolve loopback override host"}
		}
		var lastErr error
		for _, ipAddr := range ips {
			if !ipAddr.IP.IsLoopback() {
				return nil, &nonRetryableError{err: &UpstreamError{Message: "loopback override resolved to non-loopback IP (blocked)"}}
			}
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, &UpstreamError{Message: "failed to connect to loopback override host"}
	}
}

// Client is a hardened read-only HTTP client for MITECO GeoServer WFS 2.0.0.
type Client struct {
	baseURL          string
	loopbackOverride bool
	httpClient       *http.Client
	retryDelay       time.Duration
	nowFunc          func() time.Time
	maxResponseBytes int64

	cacheMu           sync.Mutex
	cachedStations    []Station
	cacheFetchedAt    time.Time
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
		if c.loopbackOverride {
			// H01: Never route validated loopback overrides (direct or redirected) through HTTP(S)_PROXY
			// and require every dial destination to resolve to a loopback IP.
			tr.Proxy = nil
			tr.DialContext = makeLoopbackDialContext()
		}
		c.httpClient = &http.Client{
			Transport:     tr,
			CheckRedirect: makeRedirectChecker(c.baseURL, c.loopbackOverride),
		}
	} else {
		cloned := *c.httpClient
		cloned.CheckRedirect = makeRedirectChecker(c.baseURL, c.loopbackOverride)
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
func makeRedirectChecker(baseRaw string, loopbackOnly bool) func(req *http.Request, via []*http.Request) error {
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
		if loopbackOnly {
			// Canonicalize redirect host to lowercase so no hop carries mixed-case LOCALHOST.
			req.URL.Scheme = strings.ToLower(req.URL.Scheme)
			host := strings.ToLower(req.URL.Hostname())
			if !isLoopbackHost(host) {
				return &nonRetryableError{err: &UpstreamError{Message: "loopback override blocked non-loopback redirect"}}
			}
			port := req.URL.Port()
			if strings.Contains(host, ":") {
				if port != "" {
					req.URL.Host = "[" + host + "]:" + port
				} else {
					req.URL.Host = "[" + host + "]"
				}
			} else if port != "" {
				req.URL.Host = host + ":" + port
			} else {
				req.URL.Host = host
			}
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
	all, fetchedAt, err := c.allStations(ctx)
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
		RetrievedAt:  fetchedAt.UTC().Format(time.RFC3339),
		TotalMatched: totalMatched,
		Count:        len(filtered),
		Stations:     filtered,
		Warnings:     collectUnknownTimezoneWarnings(filtered),
		MetadataNote: stationsMetadata,
		Source:       sourceMITECO,
	}, nil
}

// ResolveStation resolves one station from the MITECO network by European code, national code, name, or unique municipality.
func (c *Client) ResolveStation(ctx context.Context, query string) (Station, error) {
	if err := ValidateStationQuery(query); err != nil {
		return Station{}, err
	}
	all, _, err := c.allStations(ctx)
	if err != nil {
		return Station{}, err
	}
	return ResolveStation(all, query)
}

// StationDetail resolves one station and concurrently fetches its latest available hourly reading
// across all 5 MITECO WFS hourly pollutant layers (NO2, O3, PM10, PM25, SO2).
func (c *Client) StationDetail(ctx context.Context, query string) (*StationDetailResult, error) {
	if err := ValidateStationQuery(query); err != nil {
		return nil, err
	}
	all, catalogFetchedAt, err := c.allStations(ctx)
	if err != nil {
		return nil, err
	}
	st, err := ResolveStation(all, query)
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
		reading  *Reading
		warnings []string
		err      error
	}
	results := make([]layerResult, len(pollutants))

	// M09: Cancel sibling requests immediately on a definite 403/429 block so throttling
	// is surfaced with priority and sibling retries stop cleanly.
	fanCtx, cancelFan := context.WithCancelCause(ctx)
	defer cancelFan(nil)

	now := c.nowFunc().UTC()

	var wg sync.WaitGroup
	wg.Add(len(pollutants))
	for i, poll := range pollutants {
		go func(idx int, p PollutantInfo) {
			defer wg.Done()
			stCopy := st
			expect := readingExpectation{
				Pollutant:     p,
				FilterActive:  true,
				SingleStation: &stCopy,
			}
			rs, _, warns, fetchErr := c.fetchReadingsLayer(fanCtx, expect, cql, 1, stationByEU, stationByNat, now)
			if fetchErr != nil {
				var upErr *UpstreamError
				if errors.As(fetchErr, &upErr) && upErr.Blocked {
					cancelFan(fetchErr)
				}
				results[idx] = layerResult{err: fetchErr}
				return
			}
			if len(rs) > 0 {
				r := rs[0]
				results[idx] = layerResult{reading: &r, warnings: warns}
			}
		}(i, poll)
	}
	wg.Wait()

	// M09: Prioritize any blocked/rate-limited error over sibling transport or cancellation errors.
	for _, res := range results {
		if res.err != nil {
			var upErr *UpstreamError
			if errors.As(res.err, &upErr) && upErr.Blocked {
				return nil, res.err
			}
		}
	}
	if cause := context.Cause(fanCtx); cause != nil {
		var upErr *UpstreamError
		if errors.As(cause, &upErr) && upErr.Blocked {
			return nil, cause
		}
	}

	latest := make([]Reading, 0, len(pollutants))
	available := make([]string, 0, len(pollutants))
	var warnings []string
	seenWarn := map[string]struct{}{}
	addWarn := func(w string) {
		if _, ok := seenWarn[w]; !ok {
			seenWarn[w] = struct{}{}
			warnings = append(warnings, w)
		}
	}
	var staleItems []string
	for _, res := range results {
		if res.err != nil {
			return nil, res.err
		}
		if res.reading != nil {
			latest = append(latest, *res.reading)
			available = append(available, res.reading.Pollutant)
			if res.reading.Stale {
				if res.reading.AgeHours != nil {
					staleItems = append(staleItems, fmt.Sprintf("%s (%.1fh old)", res.reading.PollutantLabel, *res.reading.AgeHours))
				} else {
					staleItems = append(staleItems, res.reading.PollutantLabel)
				}
			}
		}
		for _, w := range res.warnings {
			addWarn(w)
		}
	}
	if len(latest) == 0 && st.Timezone == "" {
		for _, w := range collectUnknownTimezoneWarnings([]Station{st}) {
			addWarn(w)
		}
	}
	if len(staleItems) > 0 {
		addWarn(fmt.Sprintf("latest published reading(s) are stale (>%.0fh old): %s", StaleReadingThreshold.Hours(), strings.Join(staleItems, ", ")))
	}

	return &StationDetailResult{
		Station:             st,
		RetrievedAt:         now.Format(time.RFC3339),
		CatalogRetrievedAt:  catalogFetchedAt.UTC().Format(time.RFC3339),
		PollutantsAvailable: available,
		LatestReadings:      latest,
		Warnings:            warnings,
		MetadataNote:        stationDetailMetadata,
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

	allStations, catalogFetchedAt, err := c.allStations(ctx)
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
		resolvedSt   *Station
		resolvedMuni string
		warnings     []string
		now          = c.nowFunc().UTC()
	)

	// Case 1: Filtered by --station
	if strings.TrimSpace(opts.Station) != "" {
		st, resolveErr := ResolveStation(allStations, opts.Station)
		if resolveErr == nil {
			resolvedSt = &st
			cqlFilter, cqlErr := buildSingleStationCQL(st)
			if cqlErr != nil {
				return nil, cqlErr
			}
			expect := readingExpectation{
				Pollutant:     poll,
				FilterActive:  true,
				SingleStation: resolvedSt,
			}
			readings, totalAvail, layerWarns, err := c.fetchReadingsLayer(ctx, expect, cqlFilter, limit, stationByEU, stationByNat, now)
			if err != nil {
				return nil, err
			}
			warnings = append(warnings, layerWarns...)
			if len(readings) == 0 && st.Timezone == "" {
				warnings = append(warnings, collectUnknownTimezoneWarnings([]Station{st})...)
			}
			warnings = appendStaleLatestReadingWarning(warnings, poll, readings)
			return &ReadingsResult{
				Pollutant:          poll,
				Station:            resolvedSt,
				RetrievedAt:        now.Format(time.RFC3339),
				CatalogRetrievedAt: catalogFetchedAt.UTC().Format(time.RFC3339),
				TotalAvailable:     totalAvail,
				Count:              len(readings),
				Readings:           readings,
				Warnings:           warnings,
				MetadataNote:       readingsMetadata,
				Source:             sourceMITECO,
			}, nil
		}

		// M04: On catalog NotFound for a strictly formatted exact EU or 8-digit national code,
		// fall back to a bounded direct CQL-safe WFS query on the reading layer.
		var nfErr *NotFoundError
		if errors.As(resolveErr, &nfErr) {
			if directEU, directNat, ok := parseDirectExactStationCode(opts.Station); ok {
				var (
					cqlFilter string
					cqlErr    error
					expect    = readingExpectation{Pollutant: poll, FilterActive: true}
					codeLabel string
				)
				if directEU != "" {
					codeLabel = directEU
					cqlFilter, cqlErr = BuildStationCodeCQLFilter([]string{directEU})
					expect.AllowedEUCodes = map[string]struct{}{directEU: {}}
				} else {
					codeLabel = directNat
					cqlFilter, cqlErr = BuildNationalCodeCQLFilter([]string{directNat})
					expect.AllowedNatCodes = map[string]struct{}{directNat: {}}
				}
				if cqlErr != nil {
					return nil, cqlErr
				}
				readings, totalAvail, layerWarns, err := c.fetchReadingsLayer(ctx, expect, cqlFilter, limit, stationByEU, stationByNat, now)
				if err != nil {
					return nil, err
				}
				if len(readings) == 0 {
					return nil, &NotFoundError{Message: fmt.Sprintf("station %q was not found in MITECO station catalog and has no %s hourly readings", codeLabel, poll.Code)}
				}
				warnings = append(warnings, fmt.Sprintf("station code %s is absent from ca_red_estaciones catalog; returned direct %s hourly WFS readings without catalog metadata", codeLabel, poll.Code))
				warnings = append(warnings, layerWarns...)
				warnings = appendStaleLatestReadingWarning(warnings, poll, readings)
				return &ReadingsResult{
					Pollutant:          poll,
					RetrievedAt:        now.Format(time.RFC3339),
					CatalogRetrievedAt: catalogFetchedAt.UTC().Format(time.RFC3339),
					TotalAvailable:     totalAvail,
					Count:              len(readings),
					Readings:           readings,
					Warnings:           warnings,
					MetadataNote:       readingsMetadata,
					Source:             sourceMITECO,
				}, nil
			}
		}
		return nil, resolveErr
	}

	// Case 2: Filtered by --municipio (M06: complete bounded batching for EU + national-only stations)
	if strings.TrimSpace(opts.Municipality) != "" {
		matched := FilterStations(allStations, StationFilterOptions{Municipality: opts.Municipality})
		if len(matched) == 0 {
			return nil, &NotFoundError{Message: fmt.Sprintf("no MITECO stations found for municipality %q", strings.TrimSpace(opts.Municipality))}
		}
		if len(matched) > maxMunicipalityBatchStations {
			return nil, &ValidationError{Message: fmt.Sprintf("municipality filter %q matched %d stations (maximum %d for readings); refine --municipio to a more specific municipality name", strings.TrimSpace(opts.Municipality), len(matched), maxMunicipalityBatchStations)}
		}
		resolvedMuni = strings.TrimSpace(opts.Municipality)
		readings, totalAvail, batchWarns, err := c.fetchBatchedMunicipalityReadings(ctx, poll, matched, limit, stationByEU, stationByNat, now)
		if err != nil {
			return nil, err
		}
		warnings = append(warnings, batchWarns...)
		warnings = appendStaleLatestReadingWarning(warnings, poll, readings)
		return &ReadingsResult{
			Pollutant:          poll,
			Municipality:       resolvedMuni,
			RetrievedAt:        now.Format(time.RFC3339),
			CatalogRetrievedAt: catalogFetchedAt.UTC().Format(time.RFC3339),
			TotalAvailable:     totalAvail,
			Count:              len(readings),
			Readings:           readings,
			Warnings:           warnings,
			MetadataNote:       readingsMetadata,
			Source:             sourceMITECO,
		}, nil
	}

	// Case 3: Unfiltered network-wide latest readings
	expect := readingExpectation{Pollutant: poll, FilterActive: false}
	readings, totalAvail, layerWarns, err := c.fetchReadingsLayer(ctx, expect, "", limit, stationByEU, stationByNat, now)
	if err != nil {
		return nil, err
	}
	warnings = append(warnings, layerWarns...)
	warnings = appendStaleLatestReadingWarning(warnings, poll, readings)
	return &ReadingsResult{
		Pollutant:          poll,
		RetrievedAt:        now.Format(time.RFC3339),
		CatalogRetrievedAt: catalogFetchedAt.UTC().Format(time.RFC3339),
		TotalAvailable:     totalAvail,
		Count:              len(readings),
		Readings:           readings,
		Warnings:           warnings,
		MetadataNote:       readingsMetadata,
		Source:             sourceMITECO,
	}, nil
}

func appendStaleLatestReadingWarning(warnings []string, poll PollutantInfo, readings []Reading) []string {
	if len(readings) == 0 || !readings[0].Stale {
		return warnings
	}
	latest := readings[0]
	if latest.AgeHours != nil {
		return append(warnings, fmt.Sprintf("latest returned %s reading (%s) is stale (%.1fh old; freshness threshold %.0fh)", poll.DisplayName, latest.MeasuredAtUTC, *latest.AgeHours, StaleReadingThreshold.Hours()))
	}
	return append(warnings, fmt.Sprintf("latest returned %s reading (%s) is stale (>%.0fh old)", poll.DisplayName, latest.MeasuredAtUTC, StaleReadingThreshold.Hours()))
}

func (c *Client) fetchBatchedMunicipalityReadings(
	ctx context.Context,
	poll PollutantInfo,
	matched []Station,
	limit int,
	stationByEU map[string]Station,
	stationByNat map[string]Station,
	now time.Time,
) ([]Reading, *int, []string, error) {
	var euCodes []string
	var natOnlyCodes []string
	for _, st := range matched {
		if st.EuropeanCode != "" {
			euCodes = append(euCodes, st.EuropeanCode)
		} else if st.NationalCode != "" {
			natOnlyCodes = append(natOnlyCodes, st.NationalCode)
		}
	}
	if len(euCodes) == 0 && len(natOnlyCodes) == 0 {
		return nil, nil, nil, &UpstreamError{Message: "matched stations lack both European and national codes"}
	}

	type batchSpec struct {
		cql    string
		expect readingExpectation
	}
	var batches []batchSpec
	for i := 0; i < len(euCodes); i += maxCQLInCodes {
		end := i + maxCQLInCodes
		if end > len(euCodes) {
			end = len(euCodes)
		}
		chunk := euCodes[i:end]
		cql, err := BuildStationCodeCQLFilter(chunk)
		if err != nil {
			return nil, nil, nil, &UpstreamError{Message: "catalog contained invalid station code for municipality filter"}
		}
		allowedEU := make(map[string]struct{}, len(chunk))
		for _, code := range chunk {
			allowedEU[code] = struct{}{}
		}
		batches = append(batches, batchSpec{
			cql: cql,
			expect: readingExpectation{
				Pollutant:      poll,
				FilterActive:   true,
				AllowedEUCodes: allowedEU,
			},
		})
	}
	for i := 0; i < len(natOnlyCodes); i += maxCQLInCodes {
		end := i + maxCQLInCodes
		if end > len(natOnlyCodes) {
			end = len(natOnlyCodes)
		}
		chunk := natOnlyCodes[i:end]
		cql, err := BuildNationalCodeCQLFilter(chunk)
		if err != nil {
			return nil, nil, nil, &UpstreamError{Message: "catalog contained invalid national code for municipality filter"}
		}
		allowedNat := make(map[string]struct{}, len(chunk))
		for _, code := range chunk {
			allowedNat[code] = struct{}{}
		}
		batches = append(batches, batchSpec{
			cql: cql,
			expect: readingExpectation{
				Pollutant:       poll,
				FilterActive:    true,
				AllowedNatCodes: allowedNat,
			},
		})
	}

	var (
		merged      []Reading
		allWarnings []string
		seenWarn    = map[string]struct{}{}
		seenRow     = map[string]struct{}{}
		totalSum    int
		totalKnown  = true
	)
	for _, b := range batches {
		rs, tot, warns, err := c.fetchReadingsLayer(ctx, b.expect, b.cql, limit, stationByEU, stationByNat, now)
		if err != nil {
			return nil, nil, nil, err
		}
		if tot == nil {
			totalKnown = false
		} else {
			totalSum += *tot
		}
		for _, w := range warns {
			if _, ok := seenWarn[w]; !ok {
				seenWarn[w] = struct{}{}
				allWarnings = append(allWarnings, w)
			}
		}
		for _, r := range rs {
			key := r.Pollutant + "|" + r.EuropeanCode + "|" + r.NationalCode + "|" + r.SamplingPoint + "|" + r.MeasuredAtUTC
			if _, dup := seenRow[key]; dup {
				continue
			}
			seenRow[key] = struct{}{}
			merged = append(merged, r)
		}
	}

	// Sort merged batches by timestamp descending with deterministic tie-breakers.
	sort.SliceStable(merged, func(i, j int) bool {
		ti, errI := time.Parse(time.RFC3339Nano, merged[i].MeasuredAtUTC)
		tj, errJ := time.Parse(time.RFC3339Nano, merged[j].MeasuredAtUTC)
		if errI == nil && errJ == nil && !ti.Equal(tj) {
			return ti.After(tj)
		}
		if merged[i].EuropeanCode != merged[j].EuropeanCode {
			return merged[i].EuropeanCode < merged[j].EuropeanCode
		}
		if merged[i].NationalCode != merged[j].NationalCode {
			return merged[i].NationalCode < merged[j].NationalCode
		}
		return merged[i].SamplingPoint < merged[j].SamplingPoint
	})
	if len(merged) > limit {
		merged = merged[:limit]
	}
	if merged == nil {
		merged = []Reading{}
	}
	var totalPtr *int
	if totalKnown {
		v := totalSum
		totalPtr = &v
	}
	return merged, totalPtr, allWarnings, nil
}

// NearestStations finds the closest MITECO monitoring stations to a WGS84 coordinate pair.
func (c *Client) NearestStations(ctx context.Context, opts NearestOptions) (*NearestStationsResult, error) {
	if err := ValidateNearestOptions(opts); err != nil {
		return nil, err
	}
	all, fetchedAt, err := c.allStations(ctx)
	if err != nil {
		return nil, err
	}
	totalWithin, nearest := FindNearestStations(all, opts)
	nearestStations := make([]Station, 0, len(nearest))
	for _, ns := range nearest {
		nearestStations = append(nearestStations, ns.Station)
	}
	return &NearestStationsResult{
		QueryLat:          opts.Lat,
		QueryLon:          opts.Lon,
		RadiusKM:          opts.RadiusKM,
		RetrievedAt:       fetchedAt.UTC().Format(time.RFC3339),
		TotalWithinRadius: totalWithin,
		Count:             len(nearest),
		Stations:          nearest,
		Warnings:          collectUnknownTimezoneWarnings(nearestStations),
		MetadataNote:      nearestMetadata,
		Source:            sourceMITECO,
	}, nil
}

func buildSingleStationCQL(st Station) (string, error) {
	if st.EuropeanCode != "" {
		cql, err := BuildStationCodeCQLFilter([]string{st.EuropeanCode})
		if err != nil {
			// M03: Catalog-originated code corruption is an UpstreamError, not caller usage error.
			return "", &UpstreamError{Message: fmt.Sprintf("MITECO catalog contained invalid station code %q", st.EuropeanCode)}
		}
		return cql, nil
	}
	if st.NationalCode != "" {
		cql, err := BuildNationalCodeCQLFilter([]string{st.NationalCode})
		if err != nil {
			return "", &UpstreamError{Message: fmt.Sprintf("MITECO catalog contained invalid national code %q", st.NationalCode)}
		}
		return cql, nil
	}
	return "", &UpstreamError{Message: "resolved station is missing both european_code and national_code"}
}

func (c *Client) allStations(ctx context.Context) ([]Station, time.Time, error) {
	if err := ctx.Err(); err != nil {
		return nil, time.Time{}, err
	}
	now := c.nowFunc()
	c.cacheMu.Lock()
	if len(c.cachedStations) > 0 && now.Before(c.cacheExpiry) {
		cp := make([]Station, len(c.cachedStations))
		copy(cp, c.cachedStations)
		fetched := c.cacheFetchedAt
		c.cacheMu.Unlock()
		return cp, fetched, nil
	}
	c.cacheGen++
	gen := c.cacheGen
	c.cacheMu.Unlock()

	// M02: Paginate if WFS declares numberMatched > returned page length; never cache a partial catalog.
	var collected []rawFeature
	var declaredTotal *int
	startIndex := 0
	for page := 0; page < maxCatalogPages; page++ {
		q := url.Values{}
		q.Set("service", "WFS")
		q.Set("version", "2.0.0")
		q.Set("request", "GetFeature")
		q.Set("typeNames", LayerStations)
		q.Set("outputFormat", "application/json")
		q.Set("srsName", "EPSG:4326")
		if startIndex > 0 {
			q.Set("startIndex", strconv.Itoa(startIndex))
		}

		body, err := c.getWFSJSONObject(ctx, c.buildWFSURL(q), "stations_catalog")
		if err != nil {
			return nil, time.Time{}, err
		}
		_, pageFeatures, matchedPtr, err := parseFeatureCollectionStrict(body, "stations_catalog")
		if err != nil {
			return nil, time.Time{}, err
		}
		if page == 0 {
			declaredTotal = matchedPtr
		} else if matchedPtr != nil && declaredTotal != nil && *matchedPtr != *declaredTotal {
			return nil, time.Time{}, &UpstreamError{Message: "MITECO stations catalog changed total matched count during pagination"}
		}
		if page > 0 && len(pageFeatures) == 0 {
			return nil, time.Time{}, &UpstreamError{Message: fmt.Sprintf("MITECO stations catalog pagination stalled at %d of %d stations", len(collected), *declaredTotal)}
		}
		collected = append(collected, pageFeatures...)
		if declaredTotal == nil || len(collected) >= *declaredTotal {
			break
		}
		startIndex = len(collected)
	}
	if declaredTotal != nil && len(collected) < *declaredTotal {
		return nil, time.Time{}, &UpstreamError{Message: fmt.Sprintf("MITECO stations catalog returned partial dataset (%d of %d matched)", len(collected), *declaredTotal)}
	}

	stations, err := normalizeStationFeatures(collected)
	if err != nil {
		return nil, time.Time{}, err
	}

	fetchedAt := c.nowFunc().UTC()
	c.cacheMu.Lock()
	if gen > c.cacheCommittedGen {
		stored := make([]Station, len(stations))
		copy(stored, stations)
		c.cachedStations = stored
		c.cacheFetchedAt = fetchedAt
		c.cacheExpiry = fetchedAt.Add(catalogCacheTTL)
		c.cacheCommittedGen = gen
	} else if !c.cacheFetchedAt.IsZero() {
		fetchedAt = c.cacheFetchedAt
	}
	c.cacheMu.Unlock()

	out := make([]Station, len(stations))
	copy(out, stations)
	return out, fetchedAt, nil
}

func (c *Client) fetchReadingsLayer(
	ctx context.Context,
	expect readingExpectation,
	cqlFilter string,
	limit int,
	stationByEU map[string]Station,
	stationByNat map[string]Station,
	now time.Time,
) ([]Reading, *int, []string, error) {
	poll := expect.Pollutant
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
		return nil, nil, nil, err
	}
	_, features, totalPtr, err := parseFeatureCollectionStrict(body, label)
	if err != nil {
		return nil, nil, nil, err
	}
	readings, warns, err := normalizeReadingFeatures(expect, features, stationByEU, stationByNat, now)
	if err != nil {
		return nil, nil, nil, err
	}
	// M02: Enforce caller limit locally even if upstream ignores count=.
	if limit > 0 && len(readings) > limit {
		readings = readings[:limit]
	}
	if readings == nil {
		readings = []Reading{}
	}
	return readings, totalPtr, warns, nil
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
		ra := sanitizeRetryAfterHeader(resp.Header.Get("Retry-After"))
		return nil, -1, &nonRetryableError{err: &UpstreamError{
			StatusCode: resp.StatusCode,
			Blocked:    true,
			RetryAfter: ra,
			Message:    fmt.Sprintf("MITECO WFS blocked or rate-limited %s (HTTP %d)", routeLabel, resp.StatusCode),
		}}
	}

	if resp.StatusCode == http.StatusServiceUnavailable {
		rawRA := strings.TrimSpace(resp.Header.Get("Retry-After"))
		ra := sanitizeRetryAfterHeader(rawRA)
		wait, ok := parseBoundedRetryAfter(rawRA, c.nowFunc())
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
		xmlSlice := trimmed
		if len(xmlSlice) > maxExceptionBodyBytes {
			xmlSlice = xmlSlice[:maxExceptionBodyBytes]
		}
		if msg := parseOWSExceptionXML(xmlSlice); msg != "" {
			return nil, -1, &nonRetryableError{err: &UpstreamError{
				StatusCode: resp.StatusCode,
				Message:    fmt.Sprintf("MITECO WFS exception on %s: %s", routeLabel, msg),
			}}
		}
		return nil, -1, &nonRetryableError{err: &UpstreamError{Message: fmt.Sprintf("MITECO WFS response for %s returned XML instead of GeoJSON", routeLabel)}}
	}
	if trimmed[0] != '{' || !utf8.Valid(trimmed) {
		return nil, -1, &nonRetryableError{err: &UpstreamError{Message: fmt.Sprintf("MITECO WFS response for %s was not a valid JSON object", routeLabel)}}
	}
	return trimmed, 0, nil
}

// sanitizeRetryAfterHeader keeps only bounded valid RFC 9110 Retry-After tokens (unsigned seconds <=10 digits or valid HTTP-date) (L02).
func sanitizeRetryAfterHeader(raw string) string {
	val := strings.TrimSpace(raw)
	if val == "" || len(val) > 64 {
		return ""
	}
	if len(val) <= 10 && isAllASCIIUnsignedDigits(val) {
		if _, err := strconv.ParseUint(val, 10, 64); err == nil {
			return val
		}
	}
	if t, err := http.ParseTime(val); err == nil {
		return t.UTC().Format(http.TimeFormat)
	}
	return ""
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

// parseOWSExceptionXML extracts bounded diagnostic text from GeoServer XML ExceptionReport (L02).
func parseOWSExceptionXML(raw []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var texts []string
	totalRunes := 0
	truncated := false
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
				cleaned := cleanSingleLine(text, maxExceptionMessageRunes)
				if cleaned == "" {
					continue
				}
				if len(texts) >= maxExceptionMessages {
					truncated = true
					break
				}
				rem := maxExceptionTotalRunes - totalRunes
				if rem <= 0 {
					truncated = true
					break
				}
				runes := []rune(cleaned)
				if len(runes) > rem {
					cleaned = string(runes[:rem])
					truncated = true
				}
				texts = append(texts, cleaned)
				totalRunes += len([]rune(cleaned))
			}
		}
	}
	out := strings.Join(texts, "; ")
	if truncated && out != "" {
		out += " ..."
	}
	return out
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
	if isAllASCIIUnsignedDigits(val) {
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
