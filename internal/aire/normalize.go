package aire

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode"
)

const (
	tzMadrid = "Europe/Madrid"
	tzCanary = "Atlantic/Canary"

	earthMeanRadiusKM = 6371.0088
	maxRadiusKM       = 20050.0
	maxStationLimit   = 5000
	maxReadingsLimit  = 500
	maxNearestLimit   = 100
	maxCQLInCodes     = 50

	// LayerStations is the MITECO GeoServer WFS layer for the national air quality station network.
	LayerStations = "evaluacionambiental:ca_red_estaciones"
)

var (
	locMadrid *time.Location
	locCanary *time.Location
)

func init() {
	var err error
	locMadrid, err = time.LoadLocation(tzMadrid)
	if err != nil {
		panic("failed to load Europe/Madrid timezone: " + err.Error())
	}
	locCanary, err = time.LoadLocation(tzCanary)
	if err != nil {
		panic("failed to load Atlantic/Canary timezone: " + err.Error())
	}
}

// ValidPollutantCodes lists the canonical pollutant codes supported by MITECO hourly WFS layers.
var ValidPollutantCodes = []string{"NO2", "O3", "PM10", "PM25", "SO2"}

var pollutantCatalog = []PollutantInfo{
	{
		Code:            "NO2",
		DisplayName:     "NO2",
		Name:            "Nitrogen dioxide",
		Unit:            "ug/m3",
		AveragingPeriod: "hourly",
		WFSLayer:        "evaluacionambiental:ca_vestacion_lecturas_horarias_NO2",
	},
	{
		Code:            "O3",
		DisplayName:     "O3",
		Name:            "Ozone",
		Unit:            "ug/m3",
		AveragingPeriod: "hourly",
		WFSLayer:        "evaluacionambiental:ca_vestacion_lecturas_horarias_O3",
	},
	{
		Code:            "PM10",
		DisplayName:     "PM10",
		Name:            "Particulate matter (<= 10 um)",
		Unit:            "ug/m3",
		AveragingPeriod: "hourly",
		WFSLayer:        "evaluacionambiental:ca_vestacion_lecturas_horarias_PM10",
	},
	{
		Code:            "PM25",
		DisplayName:     "PM2.5",
		Name:            "Particulate matter (<= 2.5 um)",
		Unit:            "ug/m3",
		AveragingPeriod: "hourly",
		WFSLayer:        "evaluacionambiental:ca_vestacion_lecturas_horarias_PM25",
	},
	{
		Code:            "SO2",
		DisplayName:     "SO2",
		Name:            "Sulfur dioxide",
		Unit:            "ug/m3",
		AveragingPeriod: "hourly",
		WFSLayer:        "evaluacionambiental:ca_vestacion_lecturas_horarias_SO2",
	},
}

// SupportedPollutants returns a copy of the 5 supported MITECO WFS hourly pollutant definitions.
func SupportedPollutants() []PollutantInfo {
	out := make([]PollutantInfo, len(pollutantCatalog))
	copy(out, pollutantCatalog)
	return out
}

// LookupPollutant validates and normalizes a pollutant code (accepting PM2.5 as an alias for PM25).
func LookupPollutant(raw string) (PollutantInfo, error) {
	norm := strings.ToUpper(strings.TrimSpace(raw))
	if norm == "PM2.5" {
		norm = "PM25"
	}
	for _, p := range pollutantCatalog {
		if p.Code == norm {
			return p, nil
		}
	}
	return PollutantInfo{}, &ValidationError{
		Message: fmt.Sprintf("invalid pollutant %q: expected one of %s (or PM2.5)", strings.TrimSpace(raw), strings.Join(ValidPollutantCodes, ", ")),
	}
}

type ineProvince struct {
	Province string
	CCAA     string
	Timezone string
}

// Official 52-entry Spanish INE 2-digit province prefix table (cod_nacional[0:2]).
var ineProvinces = map[string]ineProvince{
	"01": {Province: "Araba/Álava", CCAA: "País Vasco", Timezone: tzMadrid},
	"02": {Province: "Albacete", CCAA: "Castilla-La Mancha", Timezone: tzMadrid},
	"03": {Province: "Alacant/Alicante", CCAA: "Comunitat Valenciana", Timezone: tzMadrid},
	"04": {Province: "Almería", CCAA: "Andalucía", Timezone: tzMadrid},
	"05": {Province: "Ávila", CCAA: "Castilla y León", Timezone: tzMadrid},
	"06": {Province: "Badajoz", CCAA: "Extremadura", Timezone: tzMadrid},
	"07": {Province: "Illes Balears", CCAA: "Illes Balears", Timezone: tzMadrid},
	"08": {Province: "Barcelona", CCAA: "Cataluña", Timezone: tzMadrid},
	"09": {Province: "Burgos", CCAA: "Castilla y León", Timezone: tzMadrid},
	"10": {Province: "Cáceres", CCAA: "Extremadura", Timezone: tzMadrid},
	"11": {Province: "Cádiz", CCAA: "Andalucía", Timezone: tzMadrid},
	"12": {Province: "Castelló/Castellón", CCAA: "Comunitat Valenciana", Timezone: tzMadrid},
	"13": {Province: "Ciudad Real", CCAA: "Castilla-La Mancha", Timezone: tzMadrid},
	"14": {Province: "Córdoba", CCAA: "Andalucía", Timezone: tzMadrid},
	"15": {Province: "A Coruña", CCAA: "Galicia", Timezone: tzMadrid},
	"16": {Province: "Cuenca", CCAA: "Castilla-La Mancha", Timezone: tzMadrid},
	"17": {Province: "Girona", CCAA: "Cataluña", Timezone: tzMadrid},
	"18": {Province: "Granada", CCAA: "Andalucía", Timezone: tzMadrid},
	"19": {Province: "Guadalajara", CCAA: "Castilla-La Mancha", Timezone: tzMadrid},
	"20": {Province: "Gipuzkoa", CCAA: "País Vasco", Timezone: tzMadrid},
	"21": {Province: "Huelva", CCAA: "Andalucía", Timezone: tzMadrid},
	"22": {Province: "Huesca", CCAA: "Aragón", Timezone: tzMadrid},
	"23": {Province: "Jaén", CCAA: "Andalucía", Timezone: tzMadrid},
	"24": {Province: "León", CCAA: "Castilla y León", Timezone: tzMadrid},
	"25": {Province: "Lleida", CCAA: "Cataluña", Timezone: tzMadrid},
	"26": {Province: "La Rioja", CCAA: "La Rioja", Timezone: tzMadrid},
	"27": {Province: "Lugo", CCAA: "Galicia", Timezone: tzMadrid},
	"28": {Province: "Madrid", CCAA: "Comunidad de Madrid", Timezone: tzMadrid},
	"29": {Province: "Málaga", CCAA: "Andalucía", Timezone: tzMadrid},
	"30": {Province: "Murcia", CCAA: "Región de Murcia", Timezone: tzMadrid},
	"31": {Province: "Navarra", CCAA: "Comunidad Foral de Navarra", Timezone: tzMadrid},
	"32": {Province: "Ourense", CCAA: "Galicia", Timezone: tzMadrid},
	"33": {Province: "Asturias", CCAA: "Principado de Asturias", Timezone: tzMadrid},
	"34": {Province: "Palencia", CCAA: "Castilla y León", Timezone: tzMadrid},
	"35": {Province: "Las Palmas", CCAA: "Canarias", Timezone: tzCanary},
	"36": {Province: "Pontevedra", CCAA: "Galicia", Timezone: tzMadrid},
	"37": {Province: "Salamanca", CCAA: "Castilla y León", Timezone: tzMadrid},
	"38": {Province: "Santa Cruz de Tenerife", CCAA: "Canarias", Timezone: tzCanary},
	"39": {Province: "Cantabria", CCAA: "Cantabria", Timezone: tzMadrid},
	"40": {Province: "Segovia", CCAA: "Castilla y León", Timezone: tzMadrid},
	"41": {Province: "Sevilla", CCAA: "Andalucía", Timezone: tzMadrid},
	"42": {Province: "Soria", CCAA: "Castilla y León", Timezone: tzMadrid},
	"43": {Province: "Tarragona", CCAA: "Cataluña", Timezone: tzMadrid},
	"44": {Province: "Teruel", CCAA: "Aragón", Timezone: tzMadrid},
	"45": {Province: "Toledo", CCAA: "Castilla-La Mancha", Timezone: tzMadrid},
	"46": {Province: "València/Valencia", CCAA: "Comunitat Valenciana", Timezone: tzMadrid},
	"47": {Province: "Valladolid", CCAA: "Castilla y León", Timezone: tzMadrid},
	"48": {Province: "Bizkaia", CCAA: "País Vasco", Timezone: tzMadrid},
	"49": {Province: "Zamora", CCAA: "Castilla y León", Timezone: tzMadrid},
	"50": {Province: "Zaragoza", CCAA: "Aragón", Timezone: tzMadrid},
	"51": {Province: "Ceuta", CCAA: "Ceuta", Timezone: tzMadrid},
	"52": {Province: "Melilla", CCAA: "Melilla", Timezone: tzMadrid},
}

func lookupProvinceFromNationalCode(nationalCode string) (code string, info ineProvince, ok bool) {
	if len(nationalCode) < 2 {
		return "", ineProvince{Timezone: tzMadrid}, false
	}
	prefix := nationalCode[:2]
	if p, found := ineProvinces[prefix]; found {
		return prefix, p, true
	}
	return "", ineProvince{Timezone: tzMadrid}, false
}

// LocationForTimezone returns the loaded IANA *time.Location for a station timezone string.
func LocationForTimezone(tz string) *time.Location {
	if tz == tzCanary {
		return locCanary
	}
	return locMadrid
}

// scrubWFSString removes whitespace, literal "null" sentinels, and Java byte-array artifacts like "[B@5bd131cd".
func scrubWFSString(s string) string {
	t := strings.TrimSpace(s)
	if t == "" || strings.EqualFold(t, "null") {
		return ""
	}
	if strings.HasPrefix(t, "[B@") || strings.HasPrefix(t, "[C@") || (strings.HasPrefix(t, "[L") && strings.Contains(t, "@")) {
		return ""
	}
	return t
}

// parseNationalCode parses cod_nacional from either a JSON string ("01022001") or integer (1022001)
// and zero-pads numeric national codes to 8 digits.
func parseNationalCode(raw json.RawMessage) string {
	trimmed := trimJSONWhitespace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if trimmed[0] == '"' {
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return ""
		}
		s = scrubWFSString(s)
	} else {
		if n, err := ParseExactJSONInt64(trimmed); err == nil && n > 0 {
			s = strconv.FormatInt(n, 10)
		} else {
			return ""
		}
	}
	if s == "" {
		return ""
	}
	if isAllASCIIUnsignedDigits(s) && len(s) < 8 {
		return strings.Repeat("0", 8-len(s)) + s
	}
	return s
}

func isAllASCIIUnsignedDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func parseWFSCount(raw json.RawMessage) int {
	trimmed := trimJSONWhitespace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0
	}
	if n, err := ParseExactJSONInt64(trimmed); err == nil && n >= 0 {
		return int(n)
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n >= 0 {
				return n
			}
		}
	}
	return 0
}

// normalizeStations converts a WFS GeoJSON FeatureCollection from ca_red_estaciones into sorted Stations.
func normalizeStations(fc rawFeatureCollection) ([]Station, error) {
	if fc.Type != "FeatureCollection" {
		return nil, &UpstreamError{Message: "MITECO stations response is not a GeoJSON FeatureCollection"}
	}
	out := make([]Station, 0, len(fc.Features))
	seen := make(map[string]struct{}, len(fc.Features))
	for _, feat := range fc.Features {
		if len(feat.Properties) == 0 {
			continue
		}
		var props rawStationProps
		if err := json.Unmarshal(feat.Properties, &props); err != nil {
			return nil, &UpstreamError{Message: "MITECO station feature contained invalid properties schema"}
		}
		eu := strings.ToUpper(scrubWFSString(props.CodEuropeo))
		nat := parseNationalCode(props.CodNacional)
		name := scrubWFSString(props.Nombre)
		muni := scrubWFSString(props.Municipio)
		if eu == "" && nat == "" {
			continue
		}
		var lon, lat float64
		if feat.Geometry != nil && len(feat.Geometry.Coordinates) >= 2 {
			lon = feat.Geometry.Coordinates[0]
			lat = feat.Geometry.Coordinates[1]
		}
		if math.IsNaN(lat) || math.IsInf(lat, 0) || math.IsNaN(lon) || math.IsInf(lon, 0) {
			continue
		}
		provCode, provInfo, _ := lookupProvinceFromNationalCode(nat)
		st := Station{
			EuropeanCode: eu,
			NationalCode: nat,
			Name:         name,
			Municipality: muni,
			ProvinceCode: provCode,
			Province:     provInfo.Province,
			CCAA:         provInfo.CCAA,
			Latitude:     roundCoord(lat),
			Longitude:    roundCoord(lon),
			Timezone:     provInfo.Timezone,
		}
		key := eu
		if key == "" {
			key = nat
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].EuropeanCode != out[j].EuropeanCode {
			return out[i].EuropeanCode < out[j].EuropeanCode
		}
		return out[i].NationalCode < out[j].NationalCode
	})
	return out, nil
}

func roundCoord(v float64) float64 {
	return math.Round(v*1e6) / 1e6
}

func roundKM(v float64) float64 {
	return math.Round(v*100) / 100
}

// normalizeReadings converts a WFS hourly FeatureCollection into normalized Reading items,
// joining optional station metadata from the cached station catalog when available.
func normalizeReadings(poll PollutantInfo, fc rawFeatureCollection, stationByEU, stationByNat map[string]Station) ([]Reading, int, error) {
	if fc.Type != "FeatureCollection" {
		return nil, 0, &UpstreamError{Message: fmt.Sprintf("MITECO %s readings response is not a GeoJSON FeatureCollection", poll.Code)}
	}
	totalAvail := parseWFSCount(fc.NumberMatched)
	if totalAvail == 0 {
		totalAvail = parseWFSCount(fc.TotalFeatures)
	}

	out := make([]Reading, 0, len(fc.Features))
	for _, feat := range fc.Features {
		if len(feat.Properties) == 0 {
			continue
		}
		var props rawReadingProps
		if err := json.Unmarshal(feat.Properties, &props); err != nil {
			return nil, 0, &UpstreamError{Message: fmt.Sprintf("MITECO %s reading feature contained invalid properties schema", poll.Code)}
		}
		eu := strings.ToUpper(scrubWFSString(props.CodEstacionDem))
		nat := parseNationalCode(props.CodNacional)
		name := scrubWFSString(props.Nombre)
		label := scrubWFSString(props.Magnitud)
		if label == "" {
			label = poll.DisplayName
		}

		// Join station catalog for municipality/province/CCAA/timezone when available.
		var muni, prov, ccaa string
		tz := tzMadrid
		if st, ok := stationByEU[eu]; ok && eu != "" {
			muni, prov, ccaa, tz = st.Municipality, st.Province, st.CCAA, st.Timezone
			if name == "" {
				name = st.Name
			}
			if nat == "" {
				nat = st.NationalCode
			}
		} else if st, ok := stationByNat[nat]; ok && nat != "" {
			muni, prov, ccaa, tz = st.Municipality, st.Province, st.CCAA, st.Timezone
			if name == "" {
				name = st.Name
			}
			if eu == "" {
				eu = st.EuropeanCode
			}
		} else {
			_, provInfo, _ := lookupProvinceFromNationalCode(nat)
			prov, ccaa, tz = provInfo.Province, provInfo.CCAA, provInfo.Timezone
		}

		loc := LocationForTimezone(tz)
		utcStr, localStr := parseReadingTimestamp(props.FechaDate, props.Fecha, loc)

		var latPtr, lonPtr *float64
		if feat.Geometry != nil && len(feat.Geometry.Coordinates) >= 2 {
			lon := roundCoord(feat.Geometry.Coordinates[0])
			lat := roundCoord(feat.Geometry.Coordinates[1])
			if !math.IsNaN(lat) && !math.IsInf(lat, 0) && !math.IsNaN(lon) && !math.IsInf(lon, 0) {
				latPtr, lonPtr = &lat, &lon
			}
		} else if props.LatitudG != nil && props.LongitudG != nil {
			lat := roundCoord(*props.LatitudG)
			lon := roundCoord(*props.LongitudG)
			if !math.IsNaN(lat) && !math.IsInf(lat, 0) && !math.IsNaN(lon) && !math.IsInf(lon, 0) {
				latPtr, lonPtr = &lat, &lon
			}
		}

		var valPtr *float64
		if props.Dato != nil && !math.IsNaN(*props.Dato) && !math.IsInf(*props.Dato, 0) {
			v := *props.Dato
			valPtr = &v
		}
		var sitPtr *int
		if props.Situacion != nil {
			s := *props.Situacion
			sitPtr = &s
		}

		out = append(out, Reading{
			Pollutant:        poll.Code,
			PollutantLabel:   label,
			EuropeanCode:     eu,
			NationalCode:     nat,
			StationName:      name,
			Municipality:     muni,
			Province:         prov,
			CCAA:             ccaa,
			SamplingPoint:    scrubWFSString(props.PuntoMuestreo),
			Value:            valPtr,
			Unit:             poll.Unit,
			MeasuredAtUTC:    utcStr,
			MeasuredAtLocal:  localStr,
			Timezone:         tz,
			RawFecha:         scrubWFSString(props.Fecha),
			WFSLegend:        scrubWFSString(props.Leyenda),
			WFSSituationCode: sitPtr,
			Latitude:         latPtr,
			Longitude:        lonPtr,
		})
	}
	if totalAvail < len(out) {
		totalAvail = len(out)
	}
	return out, totalAvail, nil
}

// parseReadingTimestamp parses MITECO WFS fecha_date (ISO UTC) with fallback to fecha ("YYYY/MM/DD HH:MM:SS" UTC).
func parseReadingTimestamp(fechaDate, fecha string, loc *time.Location) (string, string) {
	if loc == nil {
		loc = locMadrid
	}
	fd := scrubWFSString(fechaDate)
	if fd != "" {
		for _, layout := range []string{time.RFC3339, time.RFC3339Nano, "2006-01-02T15:04:05"} {
			if t, err := time.Parse(layout, fd); err == nil {
				tUTC := t.UTC()
				return tUTC.Format(time.RFC3339), tUTC.In(loc).Format(time.RFC3339)
			}
		}
	}
	f := scrubWFSString(fecha)
	if f != "" {
		for _, layout := range []string{"2006/01/02 15:04:05", "2006-01-02 15:04:05"} {
			if t, err := time.ParseInLocation(layout, f, time.UTC); err == nil {
				return t.Format(time.RFC3339), t.In(loc).Format(time.RFC3339)
			}
		}
	}
	return "", ""
}

// foldText normalizes strings for accent-insensitive Spanish matching (NFC/NFD safe).
func foldText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		switch r {
		case 'á', 'à', 'ä', 'â':
			b.WriteByte('a')
		case 'é', 'è', 'ë', 'ê':
			b.WriteByte('e')
		case 'í', 'ì', 'ï', 'î':
			b.WriteByte('i')
		case 'ó', 'ò', 'ö', 'ô':
			b.WriteByte('o')
		case 'ú', 'ù', 'ü', 'û':
			b.WriteByte('u')
		case 'ñ':
			b.WriteByte('n')
		case 'ç':
			b.WriteByte('c')
		default:
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' {
				b.WriteRune(r)
			} else {
				b.WriteByte(' ')
			}
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func foldCCAAQuery(s string) string {
	f := foldText(s)
	switch f {
	case "baleares", "islas baleares":
		return "illes balears"
	case "catalunya":
		return "cataluna"
	case "euskadi":
		return "pais vasco"
	case "comunidad valenciana":
		return "comunitat valenciana"
	case "galiza":
		return "galicia"
	default:
		return f
	}
}

// ValidateStationFilterOptions checks station filter arguments before any network I/O.
func ValidateStationFilterOptions(opts StationFilterOptions) error {
	if opts.Search != "" && foldText(opts.Search) == "" {
		return &ValidationError{Message: fmt.Sprintf("invalid search %q: must contain letters or digits", opts.Search)}
	}
	if opts.Municipality != "" && foldText(opts.Municipality) == "" {
		return &ValidationError{Message: fmt.Sprintf("invalid municipio %q: must contain letters or digits", opts.Municipality)}
	}
	if opts.CCAA != "" && foldText(opts.CCAA) == "" {
		return &ValidationError{Message: fmt.Sprintf("invalid ccaa %q: must contain letters or digits", opts.CCAA)}
	}
	if opts.Limit < 0 || opts.Limit > maxStationLimit {
		return &ValidationError{Message: fmt.Sprintf("limit must be between 0 and %d", maxStationLimit)}
	}
	return nil
}

// ValidateStationQuery checks a single station query before any network I/O.
func ValidateStationQuery(query string) error {
	if foldText(query) == "" {
		return &ValidationError{Message: "station query must contain letters or digits"}
	}
	return nil
}

// ValidateReadingsOptions validates hourly readings arguments before any network I/O.
func ValidateReadingsOptions(opts ReadingsOptions) (PollutantInfo, error) {
	poll, err := LookupPollutant(opts.Pollutant)
	if err != nil {
		return PollutantInfo{}, err
	}
	if strings.TrimSpace(opts.Station) != "" && strings.TrimSpace(opts.Municipality) != "" {
		return PollutantInfo{}, &ValidationError{Message: "cannot specify both station and municipio filters together"}
	}
	if opts.Station != "" {
		if err := ValidateStationQuery(opts.Station); err != nil {
			return PollutantInfo{}, err
		}
	}
	if opts.Municipality != "" && foldText(opts.Municipality) == "" {
		return PollutantInfo{}, &ValidationError{Message: fmt.Sprintf("invalid municipio %q: must contain letters or digits", opts.Municipality)}
	}
	if opts.Limit < 0 || opts.Limit > maxReadingsLimit {
		return PollutantInfo{}, &ValidationError{Message: fmt.Sprintf("limit must be between 1 and %d", maxReadingsLimit)}
	}
	return poll, nil
}

// ValidateNearestOptions validates coordinates, optional radius, and limit before any network I/O.
func ValidateNearestOptions(opts NearestOptions) error {
	if math.IsNaN(opts.Lat) || math.IsInf(opts.Lat, 0) || opts.Lat < -90 || opts.Lat > 90 {
		return &ValidationError{Message: "lat must be a finite number between -90 and 90"}
	}
	if math.IsNaN(opts.Lon) || math.IsInf(opts.Lon, 0) || opts.Lon < -180 || opts.Lon > 180 {
		return &ValidationError{Message: "lon must be a finite number between -180 and 180"}
	}
	if opts.RadiusKM != nil {
		r := *opts.RadiusKM
		if math.IsNaN(r) || math.IsInf(r, 0) || r <= 0 || r > maxRadiusKM {
			return &ValidationError{Message: fmt.Sprintf("radius_km must be a finite number greater than 0 and at most %.0f", maxRadiusKM)}
		}
	}
	if opts.Limit < 0 || opts.Limit > maxNearestLimit {
		return &ValidationError{Message: fmt.Sprintf("limit must be between 1 and %d", maxNearestLimit)}
	}
	return nil
}

// FilterStations filters stations by search, municipality (exact folded match preferred over substring),
// and CCAA (with Spanish alias folding).
func FilterStations(stations []Station, opts StationFilterOptions) []Station {
	qSearch := foldText(opts.Search)
	qMuni := foldText(opts.Municipality)
	qCCAA := foldCCAAQuery(opts.CCAA)

	// Start with CCAA and Search filtering.
	pool := make([]Station, 0, len(stations))
	for _, st := range stations {
		if qCCAA != "" {
			if !strings.Contains(foldText(st.CCAA), qCCAA) {
				continue
			}
		}
		if qSearch != "" {
			if !matchesStationSearch(st, qSearch) {
				continue
			}
		}
		pool = append(pool, st)
	}

	if qMuni == "" {
		return pool
	}

	// Prefer exact folded municipality match (e.g. "Madrid" -> MADRID, excluding RIVAS-VACIAMADRID).
	var exact, partial []Station
	for _, st := range pool {
		fm := foldText(st.Municipality)
		if fm == qMuni {
			exact = append(exact, st)
		} else if strings.Contains(fm, qMuni) {
			partial = append(partial, st)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return partial
}

func matchesStationSearch(st Station, foldedQuery string) bool {
	return strings.Contains(foldText(st.EuropeanCode), foldedQuery) ||
		strings.Contains(foldText(st.NationalCode), foldedQuery) ||
		strings.Contains(foldText(st.Name), foldedQuery) ||
		strings.Contains(foldText(st.Municipality), foldedQuery) ||
		strings.Contains(foldText(st.Province), foldedQuery) ||
		strings.Contains(foldText(st.CCAA), foldedQuery)
}

// ResolveStation resolves one station by exact European code, exact national code (with leading-zero normalization),
// exact folded name, or unique substring match. Returns AmbiguousMatchError or NotFoundError when unresolved.
func ResolveStation(stations []Station, query string) (Station, error) {
	if err := ValidateStationQuery(query); err != nil {
		return Station{}, err
	}
	trimmed := strings.TrimSpace(query)
	upper := strings.ToUpper(trimmed)

	// 1. Exact European code (e.g. ES2100A).
	for _, st := range stations {
		if st.EuropeanCode != "" && st.EuropeanCode == upper {
			return st, nil
		}
	}

	// 2. Exact national code (accepting unpadded 7-digit integer form like "1022001" == "01022001").
	paddedNat := trimmed
	if isAllASCIIUnsignedDigits(trimmed) && len(trimmed) < 8 {
		paddedNat = strings.Repeat("0", 8-len(trimmed)) + trimmed
	}
	for _, st := range stations {
		if st.NationalCode != "" && (st.NationalCode == trimmed || st.NationalCode == paddedNat) {
			return st, nil
		}
	}

	folded := foldText(trimmed)

	// 3. Exact folded station name.
	var exactName []Station
	for _, st := range stations {
		if foldText(st.Name) == folded {
			exactName = append(exactName, st)
		}
	}
	if len(exactName) == 1 {
		return exactName[0], nil
	}
	if len(exactName) > 1 {
		return Station{}, buildAmbiguousError(trimmed, exactName)
	}

	// 4. Substring match on station code or name.
	var nameMatches []Station
	for _, st := range stations {
		if strings.Contains(foldText(st.EuropeanCode), folded) ||
			strings.Contains(foldText(st.NationalCode), folded) ||
			strings.Contains(foldText(st.Name), folded) {
			nameMatches = append(nameMatches, st)
		}
	}
	if len(nameMatches) == 1 {
		return nameMatches[0], nil
	}
	if len(nameMatches) > 1 {
		return Station{}, buildAmbiguousError(trimmed, nameMatches)
	}

	// 5. Fallback substring match including municipality.
	var broadMatches []Station
	for _, st := range stations {
		if strings.Contains(foldText(st.Municipality), folded) {
			broadMatches = append(broadMatches, st)
		}
	}
	if len(broadMatches) == 1 {
		return broadMatches[0], nil
	}
	if len(broadMatches) > 1 {
		return Station{}, buildAmbiguousError(trimmed, broadMatches)
	}

	return Station{}, &NotFoundError{Message: fmt.Sprintf("station %q not found in MITECO network", trimmed)}
}

func buildAmbiguousError(query string, matches []Station) *AmbiguousMatchError {
	capN := len(matches)
	if capN > 10 {
		capN = 10
	}
	cands := make([]AmbiguousCandidate, 0, capN)
	for _, st := range matches[:capN] {
		cands = append(cands, AmbiguousCandidate{
			EuropeanCode: st.EuropeanCode,
			NationalCode: st.NationalCode,
			Name:         st.Name,
			Municipality: st.Municipality,
			Province:     st.Province,
			CCAA:         st.CCAA,
		})
	}
	return &AmbiguousMatchError{
		Query:        query,
		TotalMatches: len(matches),
		Candidates:   cands,
	}
}

// HaversineKM computes the great-circle distance in kilometers between two WGS84 coordinates.
func HaversineKM(lat1, lon1, lat2, lon2 float64) float64 {
	const degToRad = math.Pi / 180.0
	dLat := (lat2 - lat1) * degToRad
	dLon := (lon2 - lon1) * degToRad
	rLat1 := lat1 * degToRad
	rLat2 := lat2 * degToRad

	sinDLat := math.Sin(dLat / 2)
	sinDLon := math.Sin(dLon / 2)
	a := sinDLat*sinDLat + math.Cos(rLat1)*math.Cos(rLat2)*sinDLon*sinDLon
	if a > 1 {
		a = 1
	} else if a < 0 {
		a = 0
	}
	return 2 * earthMeanRadiusKM * math.Asin(math.Sqrt(a))
}

// FindNearestStations sorts stations by Haversine distance from (opts.Lat, opts.Lon),
// optionally filtering by opts.RadiusKM and capping by opts.Limit.
func FindNearestStations(stations []Station, opts NearestOptions) (totalWithin int, nearest []NearestStation) {
	all := make([]NearestStation, 0, len(stations))
	for _, st := range stations {
		dist := HaversineKM(opts.Lat, opts.Lon, st.Latitude, st.Longitude)
		if opts.RadiusKM != nil && dist > *opts.RadiusKM {
			continue
		}
		all = append(all, NearestStation{
			Station:    st,
			DistanceKM: roundKM(dist),
		})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].DistanceKM != all[j].DistanceKM {
			return all[i].DistanceKM < all[j].DistanceKM
		}
		return all[i].EuropeanCode < all[j].EuropeanCode
	})
	totalWithin = len(all)
	limit := opts.Limit
	if limit <= 0 {
		limit = 5
	}
	if len(all) > limit {
		all = all[:limit]
	}
	if all == nil {
		all = []NearestStation{}
	}
	return totalWithin, all
}

// ValidateCQLStationCode enforces a strict ASCII allowlist [A-Za-z0-9_-]{1,32} for WFS station codes.
func ValidateCQLStationCode(code string) error {
	if len(code) == 0 || len(code) > 32 {
		return &ValidationError{Message: fmt.Sprintf("invalid station code %q for WFS filter", code)}
	}
	for i := 0; i < len(code); i++ {
		c := code[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return &ValidationError{Message: fmt.Sprintf("invalid station code %q for WFS filter", code)}
		}
	}
	return nil
}

// QuoteCQLString safely quotes a string literal for GeoServer CQL_FILTER by rejecting
// control characters and doubling single quotes.
func QuoteCQLString(val string) (string, error) {
	for _, r := range val {
		if r < 0x20 || r == 0x7f {
			return "", &ValidationError{Message: "CQL string literal must not contain control characters"}
		}
	}
	escaped := strings.ReplaceAll(val, "'", "''")
	return "'" + escaped + "'", nil
}

// BuildStationCodeCQLFilter builds an injection-safe CQL_FILTER over cod_estacion_dem.
func BuildStationCodeCQLFilter(codes []string) (string, error) {
	if len(codes) == 0 {
		return "", &ValidationError{Message: "at least one station code is required for CQL filter"}
	}
	quoted := make([]string, 0, len(codes))
	for _, c := range codes {
		if err := ValidateCQLStationCode(c); err != nil {
			return "", err
		}
		q, err := QuoteCQLString(c)
		if err != nil {
			return "", err
		}
		quoted = append(quoted, q)
	}
	if len(quoted) == 1 {
		return "cod_estacion_dem=" + quoted[0], nil
	}
	return "cod_estacion_dem IN (" + strings.Join(quoted, ",") + ")", nil
}

// BuildNationalCodeCQLFilter builds an injection-safe integer CQL_FILTER over cod_nacional.
func BuildNationalCodeCQLFilter(codes []string) (string, error) {
	if len(codes) == 0 {
		return "", &ValidationError{Message: "at least one national code is required for CQL filter"}
	}
	nums := make([]string, 0, len(codes))
	for _, c := range codes {
		if len(c) == 0 || len(c) > 10 || !isAllASCIIUnsignedDigits(c) {
			return "", &ValidationError{Message: fmt.Sprintf("invalid national station code %q for WFS filter", c)}
		}
		n, err := strconv.ParseInt(c, 10, 64)
		if err != nil || n <= 0 {
			return "", &ValidationError{Message: fmt.Sprintf("invalid national station code %q for WFS filter", c)}
		}
		nums = append(nums, strconv.FormatInt(n, 10))
	}
	if len(nums) == 1 {
		return "cod_nacional=" + nums[0], nil
	}
	return "cod_nacional IN (" + strings.Join(nums, ",") + ")", nil
}

// ParseExactJSONInt64 parses an exact JSON integer token without float rounding or accepting fractional/exponent values.
func ParseExactJSONInt64(raw []byte) (int64, error) {
	trimmed := trimJSONWhitespace(raw)
	if len(trimmed) == 0 {
		return 0, errors.New("empty integer token")
	}
	if bytes.ContainsAny(trimmed, ".eE") {
		return 0, errors.New("non-integral number")
	}
	if trimmed[0] == '+' {
		return 0, errors.New("invalid JSON integer")
	}
	// Reject leading zeros like 01 or -01 per RFC 8259.
	digits := trimmed
	if digits[0] == '-' {
		digits = digits[1:]
	}
	if len(digits) == 0 || (len(digits) > 1 && digits[0] == '0') {
		return 0, errors.New("invalid JSON integer")
	}
	return strconv.ParseInt(string(trimmed), 10, 64)
}

// ParseExactJSONFloat64 parses a strict finite JSON number token (rejecting strings, booleans, NaN, Inf).
func ParseExactJSONFloat64(raw []byte) (float64, error) {
	trimmed := trimJSONWhitespace(raw)
	if len(trimmed) == 0 {
		return 0, errors.New("empty number token")
	}
	c := trimmed[0]
	if !((c >= '0' && c <= '9') || c == '-') {
		return 0, errors.New("expected JSON number")
	}
	if !json.Valid(trimmed) {
		return 0, errors.New("invalid JSON number")
	}
	v, err := strconv.ParseFloat(string(trimmed), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, errors.New("non-finite JSON number")
	}
	return v, nil
}
