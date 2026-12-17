package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/AbrahamCete/calidad-aire-cli/internal/aire"
)

// sanitizeText removes ANSI escape sequences (7-bit ESC CSI/OSC and 8-bit C1 CSI/OSC),
// ASCII/C1 control chars, Unicode BiDi overrides/isolates/marks, and Unicode line/paragraph separators.
func sanitizeText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		// 7-bit ESC sequences
		if r == 0x1b {
			if i+1 < len(runes) {
				next := runes[i+1]
				if next == '[' {
					i += 2
					for i < len(runes) && (runes[i] < 0x40 || runes[i] > 0x7e) {
						i++
					}
					continue
				}
				if next == ']' {
					i += 2
					for i < len(runes) {
						if runes[i] == 0x07 || runes[i] == 0x9c {
							break
						}
						if runes[i] == 0x1b && i+1 < len(runes) && runes[i+1] == '\\' {
							i++
							break
						}
						i++
					}
					continue
				}
				i++
			}
			continue
		}
		// 8-bit C1 CSI (U+009B) payload consumption through final byte 0x40..0x7E (L04).
		if r == 0x9b {
			i++
			for i < len(runes) && (runes[i] < 0x40 || runes[i] > 0x7e) {
				i++
			}
			continue
		}
		// 8-bit C1 OSC (U+009D) payload consumption through ST (U+009C), BEL (0x07), or ESC \ (L04).
		if r == 0x9d {
			i++
			for i < len(runes) {
				if runes[i] == 0x9c || runes[i] == 0x07 {
					break
				}
				if runes[i] == 0x1b && i+1 < len(runes) && runes[i+1] == '\\' {
					i++
					break
				}
				i++
			}
			continue
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			if r == '\t' || r == '\n' || r == '\r' {
				b.WriteByte(' ')
			}
			continue
		}
		if r == 0x061c || r == 0x200e || r == 0x200f ||
			(r >= 0x202a && r <= 0x202e) ||
			(r >= 0x2066 && r <= 0x2069) ||
			r == 0x2028 || r == 0x2029 {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func writeJSON(w io.Writer, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	// L04: Escape DEL, C1, BiDi, and Unicode line/paragraph controls on successful stdout JSON
	// identically to stderr JSON while keeping decoded JSON strings byte-for-byte identical.
	_, err := w.Write(escapeJSONDisplayControls(buf.Bytes()))
	return err
}

func fallbackDash(s string) string {
	c := sanitizeText(strings.TrimSpace(s))
	if c == "" {
		return "-"
	}
	return c
}

func formatReadingValue(v *float64) string {
	if v == nil {
		return "-"
	}
	return fmt.Sprintf("%.2f", *v)
}

func formatSituationCode(v *int) string {
	if v == nil {
		return "-"
	}
	return fmt.Sprintf("%d", *v)
}

func formatCoordsShort(lat, lon *float64) string {
	if lat == nil || lon == nil {
		return "-"
	}
	return fmt.Sprintf("%.4f,%.4f", *lat, *lon)
}

func formatCoordsDetail(lat, lon *float64) string {
	if lat == nil || lon == nil {
		return "unavailable"
	}
	return fmt.Sprintf("%.6f, %.6f (WGS84 / EPSG:4326)", *lat, *lon)
}

func formatMeasuredTimestamp(local, utc string) string {
	if s := sanitizeText(strings.TrimSpace(local)); s != "" {
		return s
	}
	return fallbackDash(utc)
}

func formatTotalAvailable(v *int) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprintf("%d", *v)
}

func renderPollutantsHuman(w io.Writer, res *aire.PollutantsResult) error {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "MITECO Hourly Air Quality Pollutants (%d)\n", res.Count)
	fmt.Fprintf(&buf, "%-6s  %-7s  %-7s  %-30s  %s\n", "CODE", "LABEL", "UNIT", "NAME", "WFS LAYER")
	for _, p := range res.Pollutants {
		fmt.Fprintf(&buf, "%-6s  %-7s  %-7s  %-30s  %s\n",
			sanitizeText(p.Code),
			sanitizeText(p.DisplayName),
			sanitizeText(p.Unit),
			truncate(sanitizeText(p.Name), 30),
			sanitizeText(p.WFSLayer),
		)
	}
	_, err := w.Write(buf.Bytes())
	return err
}

func renderStationsHuman(w io.Writer, res *aire.StationListResult) error {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "MITECO Air Quality Stations — showing %d of %d matched\n", res.Count, res.TotalMatched)
	for _, warn := range res.Warnings {
		fmt.Fprintf(&buf, "Warning: %s\n", sanitizeText(warn))
	}
	if len(res.Stations) == 0 {
		fmt.Fprintln(&buf, "No stations match the current filters.")
		_, err := w.Write(buf.Bytes())
		return err
	}
	fmt.Fprintf(&buf, "%-8s  %-8s  %-26s  %-20s  %-22s  %-15s  %s\n",
		"CODE", "NATIONAL", "NAME", "MUNICIPALITY", "CCAA", "TIMEZONE", "COORDS")
	for _, st := range res.Stations {
		fmt.Fprintf(&buf, "%-8s  %-8s  %-26s  %-20s  %-22s  %-15s  %s\n",
			fallbackDash(st.EuropeanCode),
			fallbackDash(st.NationalCode),
			truncate(fallbackDash(st.Name), 26),
			truncate(fallbackDash(st.Municipality), 20),
			truncate(fallbackDash(st.CCAA), 22),
			fallbackDash(st.Timezone),
			formatCoordsShort(st.Latitude, st.Longitude),
		)
	}
	_, err := w.Write(buf.Bytes())
	return err
}

func renderStationDetailHuman(w io.Writer, res *aire.StationDetailResult) error {
	var buf bytes.Buffer
	st := res.Station
	fmt.Fprintf(&buf, "Station:      %s (%s / %s)\n", sanitizeText(st.Name), fallbackDash(st.EuropeanCode), fallbackDash(st.NationalCode))
	fmt.Fprintf(&buf, "Location:     %s | Province: %s | CCAA: %s\n", fallbackDash(st.Municipality), fallbackDash(st.Province), fallbackDash(st.CCAA))
	fmt.Fprintf(&buf, "Coordinates:  %s | Timezone: %s\n", formatCoordsDetail(st.Latitude, st.Longitude), fallbackDash(st.Timezone))
	fmt.Fprintf(&buf, "Retrieved:    %s\n", sanitizeText(res.RetrievedAt))
	for _, warn := range res.Warnings {
		fmt.Fprintf(&buf, "Warning:      %s\n", sanitizeText(warn))
	}
	if len(res.LatestReadings) == 0 {
		fmt.Fprintln(&buf, "\nNo hourly readings currently available for this station across NO2/O3/PM10/PM2.5/SO2.")
		_, err := w.Write(buf.Bytes())
		return err
	}
	fmt.Fprintf(&buf, "\nLatest Published Hourly Readings (%d pollutants):\n", len(res.LatestReadings))
	fmt.Fprintf(&buf, "%-6s  %8s  %-6s  %-25s  %-15s  %s\n", "POLL", "VALUE", "UNIT", "MEASURED (LOCAL/UTC)", "WFS LEGEND", "WFS SIT.")
	for _, r := range res.LatestReadings {
		fmt.Fprintf(&buf, "%-6s  %8s  %-6s  %-25s  %-15s  %s\n",
			sanitizeText(r.PollutantLabel),
			formatReadingValue(r.Value),
			sanitizeText(r.Unit),
			formatMeasuredTimestamp(r.MeasuredAtLocal, r.MeasuredAtUTC),
			truncate(fallbackDash(r.WFSLegend), 15),
			formatSituationCode(r.WFSSituationCode),
		)
	}
	_, err := w.Write(buf.Bytes())
	return err
}

func renderReadingsHuman(w io.Writer, res *aire.ReadingsResult) error {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "MITECO Hourly %s (%s) Readings — showing %d (WFS total matched: %s)\n",
		sanitizeText(res.Pollutant.DisplayName), sanitizeText(res.Pollutant.Name), res.Count, formatTotalAvailable(res.TotalAvailable))
	if res.Station != nil {
		fmt.Fprintf(&buf, "Station: %s (%s, %s)\n", sanitizeText(res.Station.Name), sanitizeText(res.Station.EuropeanCode), fallbackDash(res.Station.Municipality))
	} else if res.Municipality != "" {
		fmt.Fprintf(&buf, "Municipality filter: %s\n", sanitizeText(res.Municipality))
	}
	for _, warn := range res.Warnings {
		fmt.Fprintf(&buf, "Warning: %s\n", sanitizeText(warn))
	}
	if len(res.Readings) == 0 {
		fmt.Fprintln(&buf, "No readings returned for the current filters.")
		_, err := w.Write(buf.Bytes())
		return err
	}
	fmt.Fprintf(&buf, "%-25s  %-8s  %-22s  %-16s  %8s  %-6s  %s\n",
		"MEASURED (LOCAL/UTC)", "CODE", "STATION", "MUNICIPALITY", "VALUE", "UNIT", "WFS LEGEND")
	for _, r := range res.Readings {
		fmt.Fprintf(&buf, "%-25s  %-8s  %-22s  %-16s  %8s  %-6s  %s\n",
			formatMeasuredTimestamp(r.MeasuredAtLocal, r.MeasuredAtUTC),
			fallbackDash(r.EuropeanCode),
			truncate(fallbackDash(r.StationName), 22),
			truncate(fallbackDash(r.Municipality), 16),
			formatReadingValue(r.Value),
			sanitizeText(r.Unit),
			fallbackDash(r.WFSLegend),
		)
	}
	_, err := w.Write(buf.Bytes())
	return err
}

func renderNearestHuman(w io.Writer, res *aire.NearestStationsResult) error {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "Nearest MITECO Stations to (%.4f, %.4f)", res.QueryLat, res.QueryLon)
	if res.RadiusKM != nil {
		fmt.Fprintf(&buf, " within %.2f km", *res.RadiusKM)
	}
	fmt.Fprintf(&buf, " — showing %d of %d\n", res.Count, res.TotalWithinRadius)
	for _, warn := range res.Warnings {
		fmt.Fprintf(&buf, "Warning: %s\n", sanitizeText(warn))
	}
	if len(res.Stations) == 0 {
		fmt.Fprintln(&buf, "No stations found within the requested radius.")
		_, err := w.Write(buf.Bytes())
		return err
	}
	fmt.Fprintf(&buf, "%8s  %-8s  %-26s  %-18s  %-20s  %s\n",
		"DIST KM", "CODE", "NAME", "MUNICIPALITY", "PROVINCE", "TIMEZONE")
	for _, st := range res.Stations {
		fmt.Fprintf(&buf, "%8.2f  %-8s  %-26s  %-18s  %-20s  %s\n",
			st.DistanceKM,
			fallbackDash(st.EuropeanCode),
			truncate(fallbackDash(st.Name), 26),
			truncate(fallbackDash(st.Municipality), 18),
			truncate(fallbackDash(st.Province), 20),
			fallbackDash(st.Timezone),
		)
	}
	_, err := w.Write(buf.Bytes())
	return err
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 1 {
		return string(r[:max])
	}
	return string(r[:max-1]) + "…"
}
