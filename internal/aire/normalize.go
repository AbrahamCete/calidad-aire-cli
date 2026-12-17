package aire

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode"
	"unicode/utf8"
)

const (
	tzMadrid = "Europe/Madrid"
	tzCanary = "Atlantic/Canary"

	earthMeanRadiusKM            = 6371.0088
	maxRadiusKM                  = 20050.0
	maxStationLimit              = 5000
	maxReadingsLimit             = 500
	maxNearestLimit              = 100
	maxCQLInCodes                = 50
	maxMunicipalityBatchStations = 250
	coordConflictThresholdKM     = 0.5
	maxJSONDepth                 = 64
	maxDecimalTokenLen           = 128
	maxDecimalAbsExponent        = 300

	// StaleReadingThreshold is the maximum age before a published hourly reading is marked stale.
	StaleReadingThreshold = 6 * time.Hour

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
	norm := normalizePollutantToken(raw)
	for _, p := range pollutantCatalog {
		if p.Code == norm {
			return p, nil
		}
	}
	return PollutantInfo{}, &ValidationError{
		Message: fmt.Sprintf("invalid pollutant %q: expected one of %s (or PM2.5)", strings.TrimSpace(raw), strings.Join(ValidPollutantCodes, ", ")),
	}
}

func normalizePollutantToken(raw string) string {
	norm := strings.ToUpper(strings.TrimSpace(raw))
	if norm == "PM2.5" {
		return "PM25"
	}
	return norm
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
		return "", ineProvince{}, false
	}
	prefix := nationalCode[:2]
	if p, found := ineProvinces[prefix]; found {
		return prefix, p, true
	}
	return "", ineProvince{}, false
}

// LocationForTimezone returns the loaded IANA *time.Location for a validated station timezone string,
// or nil if the timezone is empty or unrecognized (never silently defaulting to Europe/Madrid).
func LocationForTimezone(tz string) *time.Location {
	switch tz {
	case tzMadrid:
		return locMadrid
	case tzCanary:
		return locCanary
	default:
		return nil
	}
}

func collectUnknownTimezoneWarnings(stations []Station) []string {
	var warnings []string
	for _, st := range stations {
		if st.Timezone != "" {
			continue
		}
		id := st.EuropeanCode
		if id == "" {
			id = st.NationalCode
		}
		warnings = append(warnings, fmt.Sprintf("station %s has missing or unrecognized INE province prefix in cod_nacional (%q); timezone omitted", id, st.NationalCode))
	}
	return warnings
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

// parseStrictNationalCode parses cod_nacional from either a JSON string ("01022001") or positive integer (1022001).
// Returns ("", nil) when absent/null/empty, or an UpstreamError when malformed (e.g. letters or <=0).
func parseStrictNationalCode(raw json.RawMessage) (string, error) {
	trimmed := trimJSONWhitespace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", nil
	}
	var s string
	if trimmed[0] == '"' {
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return "", &UpstreamError{Message: "MITECO upstream returned invalid cod_nacional string"}
		}
		s = scrubWFSString(s)
		if s == "" {
			return "", nil
		}
	} else {
		n, err := ParseExactJSONInt64(trimmed)
		if err != nil || n <= 0 {
			return "", &UpstreamError{Message: "MITECO upstream returned invalid numeric cod_nacional"}
		}
		s = strconv.FormatInt(n, 10)
	}
	if len(s) > 10 || !isAllASCIIUnsignedDigits(s) {
		return "", &UpstreamError{Message: fmt.Sprintf("MITECO upstream returned malformed cod_nacional %q", s)}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return "", &UpstreamError{Message: fmt.Sprintf("MITECO upstream returned invalid cod_nacional %q", s)}
	}
	if len(s) < 8 {
		return strings.Repeat("0", 8-len(s)) + s, nil
	}
	return s, nil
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

// parseOptionalWFSCount parses WFS numberMatched / totalFeatures / numberReturned.
// Returns (value, known, err). "unknown" / null / omitted returns (0, false, nil).
func parseOptionalWFSCount(raw json.RawMessage) (int, bool, error) {
	trimmed := trimJSONWhitespace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0, false, nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return 0, false, &UpstreamError{Message: "MITECO WFS count field is not a valid string"}
		}
		s = strings.TrimSpace(s)
		if s == "" || strings.EqualFold(s, "unknown") {
			return 0, false, nil
		}
		if !isAllASCIIUnsignedDigits(s) {
			return 0, false, &UpstreamError{Message: fmt.Sprintf("MITECO WFS count field %q is invalid", s)}
		}
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return 0, false, &UpstreamError{Message: fmt.Sprintf("MITECO WFS count field %q is out of range", s)}
		}
		return n, true, nil
	}
	n, err := ParseExactJSONInt64(trimmed)
	if err != nil || n < 0 || n > int64(math.MaxInt32) {
		return 0, false, &UpstreamError{Message: "MITECO WFS count field is not a valid non-negative integer"}
	}
	return int(n), true, nil
}

func validateNoDuplicateKeysJSON(raw []byte, depth int) error {
	if depth > maxJSONDepth {
		return errors.New("JSON nesting depth exceeded")
	}
	trimmed := trimJSONWhitespace(raw)
	if len(trimmed) == 0 {
		return errors.New("empty JSON value")
	}
	switch trimmed[0] {
	case '{':
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		if delim, ok := tok.(json.Delim); !ok || delim != '{' {
			return errors.New("expected JSON object")
		}
		seen := make(map[string]struct{})
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return err
			}
			key, ok := keyTok.(string)
			if !ok {
				return errors.New("expected string key")
			}
			if _, dup := seen[key]; dup {
				return fmt.Errorf("duplicate key %q", key)
			}
			seen[key] = struct{}{}
			var val json.RawMessage
			if err := dec.Decode(&val); err != nil {
				return err
			}
			if err := validateNoDuplicateKeysJSON(val, depth+1); err != nil {
				return err
			}
		}
		endTok, err := dec.Token()
		if err != nil {
			return err
		}
		if delim, ok := endTok.(json.Delim); !ok || delim != '}' {
			return errors.New("unterminated JSON object")
		}
		var trailing any
		if err := dec.Decode(&trailing); err != io.EOF {
			return errors.New("unexpected trailing tokens")
		}
		return nil
	case '[':
		var elems []json.RawMessage
		if err := json.Unmarshal(trimmed, &elems); err != nil {
			return err
		}
		for _, el := range elems {
			if err := validateNoDuplicateKeysJSON(el, depth+1); err != nil {
				return err
			}
		}
		return nil
	default:
		if !json.Valid(trimmed) {
			return errors.New("invalid JSON value")
		}
		return nil
	}
}

// parseFeatureCollectionStrict validates GeoJSON FeatureCollection structure, non-null features array,
// valid Feature objects, non-null properties objects, and exact numberReturned parity.
func parseFeatureCollectionStrict(body []byte, label string) (rawFeatureCollection, []rawFeature, *int, error) {
	if err := validateNoDuplicateKeysJSON(body, 0); err != nil {
		return rawFeatureCollection{}, nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s response contained invalid or duplicate JSON keys: %s", label, err.Error())}
	}
	var fc rawFeatureCollection
	if err := json.Unmarshal(body, &fc); err != nil {
		return rawFeatureCollection{}, nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s endpoint returned invalid GeoJSON schema", label)}
	}
	if fc.Type != "FeatureCollection" {
		return rawFeatureCollection{}, nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s response is not a GeoJSON FeatureCollection", label)}
	}
	trimmedFeats := trimJSONWhitespace(fc.Features)
	if len(trimmedFeats) == 0 || trimmedFeats[0] != '[' {
		return rawFeatureCollection{}, nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s response is missing a valid features array", label)}
	}
	var rawElemList []json.RawMessage
	if err := json.Unmarshal(trimmedFeats, &rawElemList); err != nil {
		return rawFeatureCollection{}, nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s response features array could not be parsed", label)}
	}
	features := make([]rawFeature, 0, len(rawElemList))
	for _, el := range rawElemList {
		tel := trimJSONWhitespace(el)
		if len(tel) == 0 || tel[0] != '{' {
			return rawFeatureCollection{}, nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s response contained a non-object feature entry", label)}
		}
		var f rawFeature
		if err := json.Unmarshal(tel, &f); err != nil {
			return rawFeatureCollection{}, nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s response contained malformed feature", label)}
		}
		if f.Type != "Feature" {
			return rawFeatureCollection{}, nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s response contained feature with invalid type %q", label, f.Type)}
		}
		tprops := trimJSONWhitespace(f.Properties)
		if len(tprops) == 0 || tprops[0] != '{' {
			return rawFeatureCollection{}, nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s response contained feature with missing or null properties", label)}
		}
		features = append(features, f)
	}

	if nr, hasNR, err := parseOptionalWFSCount(fc.NumberReturned); err != nil {
		return rawFeatureCollection{}, nil, nil, err
	} else if hasNR && nr != len(features) {
		return rawFeatureCollection{}, nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s response declared numberReturned=%d but returned %d features", label, nr, len(features))}
	}

	var matchedPtr *int
	if nm, hasNM, err := parseOptionalWFSCount(fc.NumberMatched); err != nil {
		return rawFeatureCollection{}, nil, nil, err
	} else if hasNM {
		v := nm
		matchedPtr = &v
	} else if tf, hasTF, err := parseOptionalWFSCount(fc.TotalFeatures); err != nil {
		return rawFeatureCollection{}, nil, nil, err
	} else if hasTF {
		v := tf
		matchedPtr = &v
	}
	if matchedPtr != nil && *matchedPtr < len(features) {
		return rawFeatureCollection{}, nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s response declared total=%d fewer than returned features=%d", label, *matchedPtr, len(features))}
	}
	return fc, features, matchedPtr, nil
}

// parsePointGeometryStrict decodes GeoJSON geometry with null awareness.
// Returns (nil, nil, nil) when geometry is absent or null.
// Rejects non-Point types, missing/null coordinates, non-numeric elements, or out-of-range WGS84 bounds.
func parsePointGeometryStrict(raw json.RawMessage, label string) (*float64, *float64, error) {
	trimmed := trimJSONWhitespace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil, nil
	}
	if trimmed[0] != '{' {
		return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s feature geometry must be an object or null", label)}
	}
	var g rawGeometry
	if err := json.Unmarshal(trimmed, &g); err != nil {
		return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s feature contained malformed geometry", label)}
	}
	if g.Type != "Point" {
		return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s feature geometry must be Point (got %q)", label, g.Type)}
	}
	if len(g.Coordinates) < 2 {
		return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s Point geometry must contain [lon, lat]", label)}
	}
	lon, err := ParseExactDecimalInRange(string(trimJSONWhitespace(g.Coordinates[0])), -180, 180, false)
	if err != nil {
		return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s Point geometry has invalid longitude", label)}
	}
	lat, err := ParseExactDecimalInRange(string(trimJSONWhitespace(g.Coordinates[1])), -90, 90, false)
	if err != nil {
		return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s Point geometry has invalid latitude", label)}
	}
	return &lat, &lon, nil
}

func parseOptionalCoordAttr(raw json.RawMessage, minBound, maxBound int64, fieldName, label string) (*float64, error) {
	trimmed := trimJSONWhitespace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	v, err := ParseExactDecimalInRange(string(trimmed), minBound, maxBound, false)
	if err != nil {
		return nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s reading has invalid %s", label, fieldName)}
	}
	return &v, nil
}

func parseOptionalFloatValue(raw json.RawMessage, fieldName, label string) (*float64, error) {
	trimmed := trimJSONWhitespace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	v, err := ParseExactJSONFloat64(trimmed)
	if err != nil {
		return nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s reading has invalid %s value", label, fieldName)}
	}
	return &v, nil
}

func stationsEqual(a, b Station) bool {
	if a.EuropeanCode != b.EuropeanCode ||
		a.NationalCode != b.NationalCode ||
		a.Name != b.Name ||
		a.Municipality != b.Municipality ||
		a.ProvinceCode != b.ProvinceCode ||
		a.Province != b.Province ||
		a.CCAA != b.CCAA ||
		a.Timezone != b.Timezone {
		return false
	}
	if (a.Latitude == nil) != (b.Latitude == nil) || (a.Longitude == nil) != (b.Longitude == nil) {
		return false
	}
	if a.Latitude != nil && *a.Latitude != *b.Latitude {
		return false
	}
	if a.Longitude != nil && *a.Longitude != *b.Longitude {
		return false
	}
	return true
}

// normalizeStationFeatures converts validated raw features from ca_red_estaciones into sorted,
// conflict-free Stations. Any malformed or conflicting upstream identifier returns UpstreamError.
func normalizeStationFeatures(features []rawFeature) ([]Station, error) {
	out := make([]Station, 0, len(features))
	seenEU := make(map[string]Station, len(features))
	seenNat := make(map[string]Station, len(features))

	for _, feat := range features {
		var props rawStationProps
		if err := json.Unmarshal(feat.Properties, &props); err != nil {
			return nil, &UpstreamError{Message: "MITECO station feature contained invalid properties schema"}
		}
		eu := strings.ToUpper(scrubWFSString(props.CodEuropeo))
		if eu != "" {
			if err := ValidateCQLStationCode(eu); err != nil {
				return nil, &UpstreamError{Message: fmt.Sprintf("MITECO station catalog contained invalid cod_europeo %q", eu)}
			}
		}
		nat, err := parseStrictNationalCode(props.CodNacional)
		if err != nil {
			return nil, err
		}
		if eu == "" && nat == "" {
			return nil, &UpstreamError{Message: "MITECO station catalog contained a feature missing both cod_europeo and cod_nacional"}
		}
		lat, lon, err := parsePointGeometryStrict(feat.Geometry, "stations_catalog")
		if err != nil {
			return nil, err
		}
		if lat != nil && lon != nil {
			rlat := roundCoord(*lat)
			rlon := roundCoord(*lon)
			lat, lon = &rlat, &rlon
		}

		provCode, provInfo, _ := lookupProvinceFromNationalCode(nat)
		st := Station{
			EuropeanCode: eu,
			NationalCode: nat,
			Name:         scrubWFSString(props.Nombre),
			Municipality: scrubWFSString(props.Municipio),
			ProvinceCode: provCode,
			Province:     provInfo.Province,
			CCAA:         provInfo.CCAA,
			Latitude:     lat,
			Longitude:    lon,
			Timezone:     provInfo.Timezone,
		}

		dupExact := false
		if eu != "" {
			if prev, exists := seenEU[eu]; exists {
				if !stationsEqual(prev, st) {
					return nil, &UpstreamError{Message: fmt.Sprintf("MITECO station catalog returned conflicting entries for cod_europeo %s", eu)}
				}
				dupExact = true
			}
		}
		if nat != "" {
			if prev, exists := seenNat[nat]; exists {
				if !stationsEqual(prev, st) {
					return nil, &UpstreamError{Message: fmt.Sprintf("MITECO station catalog returned conflicting entries for cod_nacional %s", nat)}
				}
				dupExact = true
			}
		}
		if dupExact {
			continue
		}
		if eu != "" {
			seenEU[eu] = st
		}
		if nat != "" {
			seenNat[nat] = st
		}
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

type readingExpectation struct {
	Pollutant       PollutantInfo
	FilterActive    bool
	AllowedEUCodes  map[string]struct{}
	AllowedNatCodes map[string]struct{}
	SingleStation   *Station
}

// normalizeReadingFeatures converts validated raw features into normalized Reading items,
// validating pollutant parity, station identity consistency, filter membership, coordinates,
// timestamps (strict explicit RFC 3339 offset), freshness, and non-negative concentrations.
func normalizeReadingFeatures(
	expect readingExpectation,
	features []rawFeature,
	stationByEU map[string]Station,
	stationByNat map[string]Station,
	now time.Time,
) ([]Reading, []string, error) {
	poll := expect.Pollutant
	label := "readings_" + poll.Code
	out := make([]Reading, 0, len(features))
	warnedConflict := map[string]struct{}{}
	var warnings []string
	discardedNeg := 0

	for _, feat := range features {
		var props rawReadingProps
		if err := json.Unmarshal(feat.Properties, &props); err != nil {
			return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s reading feature contained invalid properties schema", poll.Code)}
		}
		eu := strings.ToUpper(scrubWFSString(props.CodEstacionDem))
		if eu != "" {
			if err := ValidateCQLStationCode(eu); err != nil {
				return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s reading contained invalid cod_estacion_dem %q", poll.Code, eu)}
			}
		}
		nat, err := parseStrictNationalCode(props.CodNacional)
		if err != nil {
			return nil, nil, err
		}
		if eu == "" && nat == "" {
			return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s reading missing both cod_estacion_dem and cod_nacional", poll.Code)}
		}

		// H03: Verify returned pollutant matches requested layer when magnitud is populated.
		rawMag := scrubWFSString(props.Magnitud)
		if rawMag != "" {
			if normalizePollutantToken(rawMag) != poll.Code {
				return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s layer returned mismatched pollutant %q", poll.Code, rawMag)}
			}
		}
		pollLabel := rawMag
		if pollLabel == "" {
			pollLabel = poll.DisplayName
		}

		// H03: Verify EU and national codes do not contradict each other in the known catalog.
		stEU, hasEU := stationByEU[eu]
		stNat, hasNat := stationByNat[nat]
		if eu != "" && nat != "" {
			if hasEU && stEU.NationalCode != "" && stEU.NationalCode != nat {
				return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s reading has conflicting station identifiers: cod_estacion_dem=%s expects cod_nacional=%s but got %s", poll.Code, eu, stEU.NationalCode, nat)}
			}
			if hasNat && stNat.EuropeanCode != "" && stNat.EuropeanCode != eu {
				return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s reading has conflicting station identifiers: cod_nacional=%s expects cod_estacion_dem=%s but got %s", poll.Code, nat, stNat.EuropeanCode, eu)}
			}
		}

		// H03: Verify filtered query membership.
		if expect.FilterActive {
			if err := verifyReadingFilterMembership(expect, eu, nat); err != nil {
				return nil, nil, err
			}
		}

		// Join station catalog metadata when available.
		var (
			name      = scrubWFSString(props.Nombre)
			muni      string
			prov      string
			ccaa      string
			tz        string
			catalogSt *Station
		)
		if eu != "" && hasEU {
			st := stEU
			catalogSt = &st
		} else if nat != "" && hasNat {
			st := stNat
			catalogSt = &st
		}
		if catalogSt != nil {
			muni, prov, ccaa, tz = catalogSt.Municipality, catalogSt.Province, catalogSt.CCAA, catalogSt.Timezone
			if name == "" {
				name = catalogSt.Name
			}
			if nat == "" {
				nat = catalogSt.NationalCode
			}
			if eu == "" {
				eu = catalogSt.EuropeanCode
			}
		} else {
			_, provInfo, _ := lookupProvinceFromNationalCode(nat)
			prov, ccaa, tz = provInfo.Province, provInfo.CCAA, provInfo.Timezone
		}
		if tz == "" {
			key := eu + "|" + nat + "|tz"
			if _, seen := warnedConflict[key]; !seen {
				warnedConflict[key] = struct{}{}
				idLabel := eu
				if idLabel == "" {
					idLabel = nat
				}
				warnings = append(warnings, fmt.Sprintf("station %s has missing or unrecognized INE province prefix in cod_nacional (%q); timezone and measured_at_local omitted", idLabel, nat))
			}
		}

		// Require explicit RFC 3339 timezone offset on fecha_date (never assume UTC on offset-less strings)
		// and cross-check consistency with fecha when present.
		loc := LocationForTimezone(tz)
		tUTC, utcStr, localStr, err := parseReadingTimestampStrict(props.FechaDate, props.Fecha, loc)
		if err != nil {
			return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s reading has invalid or missing timestamp: %s", poll.Code, err.Error())}
		}

		var ageHours *float64
		var stale bool
		if !now.IsZero() {
			age := now.Sub(tUTC)
			if age >= 0 {
				ah := math.Round(age.Hours()*100) / 100
				ageHours = &ah
				if age > StaleReadingThreshold {
					stale = true
				}
			}
		}

		// H04 & M05: Strictly parse geometry and attribute coordinates; warn on divergence > 500m.
		geomLat, geomLon, err := parsePointGeometryStrict(feat.Geometry, label)
		if err != nil {
			return nil, nil, err
		}
		attrLat, err := parseOptionalCoordAttr(props.LatitudG, -90, 90, "latitud_g", label)
		if err != nil {
			return nil, nil, err
		}
		attrLon, err := parseOptionalCoordAttr(props.LongitudG, -180, 180, "longitud_g", label)
		if err != nil {
			return nil, nil, err
		}
		if (attrLat == nil) != (attrLon == nil) {
			return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s reading has incomplete latitud_g/longitud_g pair", poll.Code)}
		}

		var outLat, outLon *float64
		if geomLat != nil && geomLon != nil {
			rlat, rlon := roundCoord(*geomLat), roundCoord(*geomLon)
			outLat, outLon = &rlat, &rlon
		} else if attrLat != nil && attrLon != nil {
			rlat, rlon := roundCoord(*attrLat), roundCoord(*attrLon)
			outLat, outLon = &rlat, &rlon
		}

		var outAttrLat, outAttrLon *float64
		if attrLat != nil && attrLon != nil {
			if geomLat != nil && geomLon != nil {
				dist := HaversineKM(*geomLat, *geomLon, *attrLat, *attrLon)
				if dist > coordConflictThresholdKM {
					alat, alon := roundCoord(*attrLat), roundCoord(*attrLon)
					outAttrLat, outAttrLon = &alat, &alon
					key := eu + "|" + nat + "|attr"
					if _, seen := warnedConflict[key]; !seen {
						warnedConflict[key] = struct{}{}
						idLabel := eu
						if idLabel == "" {
							idLabel = nat
						}
						warnings = append(warnings, fmt.Sprintf("station %s reading geometry (%.6f, %.6f) differs from latitud_g/longitud_g attributes (%.6f, %.6f) by %.2f km", idLabel, *geomLat, *geomLon, *attrLat, *attrLon, dist))
					}
				}
			}
		}
		if catalogSt != nil && catalogSt.Latitude != nil && catalogSt.Longitude != nil && outLat != nil && outLon != nil {
			dist := HaversineKM(*catalogSt.Latitude, *catalogSt.Longitude, *outLat, *outLon)
			if dist > coordConflictThresholdKM {
				key := eu + "|" + nat + "|cat"
				if _, seen := warnedConflict[key]; !seen {
					warnedConflict[key] = struct{}{}
					idLabel := eu
					if idLabel == "" {
						idLabel = nat
					}
					warnings = append(warnings, fmt.Sprintf("station %s reading coordinates (%.6f, %.6f) differ from ca_red_estaciones catalog coordinates (%.6f, %.6f) by %.2f km", idLabel, *outLat, *outLon, *catalogSt.Latitude, *catalogSt.Longitude, dist))
				}
			}
		}

		valPtr, err := parseOptionalFloatValue(props.Dato, "dato", label)
		if err != nil {
			return nil, nil, err
		}
		if valPtr != nil {
			if *valPtr < 0 {
				discardedNeg++
				idLabel := eu
				if idLabel == "" {
					idLabel = nat
				}
				warnings = append(warnings, fmt.Sprintf("discarded MITECO %s reading for station %s at %s with invalid negative concentration (%g)", poll.Code, idLabel, utcStr, *valPtr))
				continue
			}
			if *valPtr == 0 {
				zero := 0.0
				valPtr = &zero
			}
		}

		rawLegend := scrubWFSString(props.Leyenda)
		var wfsLegend string
		var sitPtr *int
		if valPtr == nil {
			if rawLegend != "" || props.Situacion != nil {
				idLabel := eu
				if idLabel == "" {
					idLabel = nat
				}
				warnings = append(warnings, fmt.Sprintf("station %s reading at %s has null dato; omitted upstream wfs_legend/wfs_situation_code", idLabel, utcStr))
			}
		} else {
			wfsLegend = rawLegend
			if props.Situacion != nil {
				s := *props.Situacion
				sitPtr = &s
			}
		}

		out = append(out, Reading{
			Pollutant:          poll.Code,
			PollutantLabel:     pollLabel,
			EuropeanCode:       eu,
			NationalCode:       nat,
			StationName:        name,
			Municipality:       muni,
			Province:           prov,
			CCAA:               ccaa,
			SamplingPoint:      scrubWFSString(props.PuntoMuestreo),
			Value:              valPtr,
			Unit:               poll.Unit,
			MeasuredAtUTC:      utcStr,
			MeasuredAtLocal:    localStr,
			Timezone:           tz,
			AgeHours:           ageHours,
			Stale:              stale,
			RawFecha:           scrubWFSString(props.Fecha),
			WFSLegend:          wfsLegend,
			WFSSituationCode:   sitPtr,
			Latitude:           outLat,
			Longitude:          outLon,
			AttributeLatitude:  outAttrLat,
			AttributeLongitude: outAttrLon,
		})
	}
	if len(features) > 0 && len(out) == 0 && discardedNeg > 0 {
		return nil, nil, &UpstreamError{Message: fmt.Sprintf("MITECO %s readings contained only invalid negative concentration values (%d rejected)", poll.Code, discardedNeg)}
	}
	return out, warnings, nil
}

func verifyReadingFilterMembership(expect readingExpectation, eu, nat string) error {
	if expect.SingleStation != nil {
		st := expect.SingleStation
		if st.EuropeanCode != "" && eu != "" && eu != st.EuropeanCode {
			return &UpstreamError{Message: fmt.Sprintf("MITECO %s filtered query for station %s returned unexpected station %s", expect.Pollutant.Code, st.EuropeanCode, eu)}
		}
		if st.NationalCode != "" && nat != "" && nat != st.NationalCode {
			return &UpstreamError{Message: fmt.Sprintf("MITECO %s filtered query for station %s returned unexpected cod_nacional %s", expect.Pollutant.Code, st.NationalCode, nat)}
		}
		matched := (st.EuropeanCode != "" && eu == st.EuropeanCode) || (st.NationalCode != "" && nat == st.NationalCode)
		if !matched {
			return &UpstreamError{Message: fmt.Sprintf("MITECO %s filtered query for station %s returned an unverified station row", expect.Pollutant.Code, st.EuropeanCode)}
		}
		return nil
	}

	euAllowed := eu != "" && len(expect.AllowedEUCodes) > 0
	natAllowed := nat != "" && len(expect.AllowedNatCodes) > 0
	var euOK, natOK bool
	if euAllowed {
		_, euOK = expect.AllowedEUCodes[eu]
	}
	if natAllowed {
		_, natOK = expect.AllowedNatCodes[nat]
	}
	// If the row supplies a code from an expected namespace and it is NOT in that set, fail unless matched by the other expected set.
	if euOK || natOK {
		return nil
	}
	got := eu
	if got == "" {
		got = nat
	}
	return &UpstreamError{Message: fmt.Sprintf("MITECO %s filtered query returned reading for unexpected station %s", expect.Pollutant.Code, got)}
}

// validateRFC3339Offset checks RFC 3339 section 5.6 offset bounds (hours 00..23, minutes 00..59).
func validateRFC3339Offset(s string) bool {
	if len(s) == 0 {
		return false
	}
	last := s[len(s)-1]
	if last == 'Z' || last == 'z' {
		return true
	}
	if len(s) < 6 {
		return false
	}
	tail := s[len(s)-6:]
	if (tail[0] != '+' && tail[0] != '-') || tail[3] != ':' {
		return false
	}
	hhStr, mmStr := tail[1:3], tail[4:6]
	if !isAllASCIIUnsignedDigits(hhStr) || !isAllASCIIUnsignedDigits(mmStr) {
		return false
	}
	hh, _ := strconv.Atoi(hhStr)
	mm, _ := strconv.Atoi(mmStr)
	return hh >= 0 && hh <= 23 && mm >= 0 && mm <= 59
}

// parseReadingTimestampStrict requires fecha_date to be present with an explicit RFC 3339
// timezone offset (Z or ±HH:MM within valid RFC 3339 section 5.6 bounds) and never assumes UTC
// for offset-less fecha_date or falls back to offset-less fecha. When fecha is also present, it
// is cross-checked for consistency against fecha_date. When loc is nil, localStr is omitted ("").
func parseReadingTimestampStrict(fechaDate, fecha string, loc *time.Location) (time.Time, string, string, error) {
	fd := scrubWFSString(fechaDate)
	if fd == "" {
		return time.Time{}, "", "", errors.New("missing fecha_date with explicit RFC 3339 timezone offset")
	}
	if !validateRFC3339Offset(fd) {
		return time.Time{}, "", "", fmt.Errorf("fecha_date %q must include an explicit RFC 3339 timezone offset (Z or ±HH:MM)", fd)
	}
	t, err := time.Parse(time.RFC3339Nano, fd)
	if err != nil {
		return time.Time{}, "", "", fmt.Errorf("invalid RFC 3339 fecha_date %q", fd)
	}
	tUTC := t.UTC()

	if f := scrubWFSString(fecha); f != "" {
		if err := crossCheckFechaConsistency(f, t, tUTC, fd); err != nil {
			return time.Time{}, "", "", err
		}
	}

	utcStr := tUTC.Format(time.RFC3339Nano)
	var localStr string
	if loc != nil {
		localStr = tUTC.In(loc).Format(time.RFC3339Nano)
	}
	return tUTC, utcStr, localStr, nil
}

func crossCheckFechaConsistency(f string, t, tUTC time.Time, rawFechaDate string) error {
	if validateRFC3339Offset(f) {
		ft, err := time.Parse(time.RFC3339Nano, f)
		if err != nil {
			return fmt.Errorf("invalid RFC 3339 fecha %q alongside fecha_date %q", f, rawFechaDate)
		}
		if !ft.Equal(tUTC) {
			return fmt.Errorf("fecha %q does not match fecha_date %q", f, rawFechaDate)
		}
		return nil
	}
	var parsed time.Time
	var parsedOK bool
	for _, layout := range []string{"2006/01/02 15:04:05.999999999", "2006-01-02 15:04:05.999999999"} {
		if pt, err := time.ParseInLocation(layout, f, time.UTC); err == nil {
			parsed = pt
			parsedOK = true
			break
		}
	}
	if !parsedOK {
		return fmt.Errorf("unparseable fecha %q alongside fecha_date %q", f, rawFechaDate)
	}
	checkNsec := strings.Contains(f, ".")
	if !sameWallClock(parsed, tUTC, checkNsec) && !sameWallClock(parsed, t, checkNsec) {
		return fmt.Errorf("fecha %q does not match fecha_date %q", f, rawFechaDate)
	}
	return nil
}

func sameWallClock(a, b time.Time, checkNsec bool) bool {
	if a.Year() != b.Year() || a.Month() != b.Month() || a.Day() != b.Day() ||
		a.Hour() != b.Hour() || a.Minute() != b.Minute() || a.Second() != b.Second() {
		return false
	}
	if checkNsec && a.Nanosecond() != b.Nanosecond() {
		return false
	}
	return true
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

// ResolveStation resolves one station with strict precedence:
// 1. Exact European code
// 2. Exact national code (with leading-zero normalization)
// 3. Exact folded station name
// 4. Exact folded municipality (selects single match, or returns AmbiguousMatchError if multiple)
// 5. Fuzzy substring on code or station name
// 6. Fuzzy substring on municipality
func ResolveStation(stations []Station, query string) (Station, error) {
	if err := ValidateStationQuery(query); err != nil {
		return Station{}, err
	}
	trimmed := strings.TrimSpace(query)
	upper := strings.ToUpper(trimmed)

	// 1. Exact European code (e.g. ES2100A).
	var exactEU []Station
	for _, st := range stations {
		if st.EuropeanCode != "" && st.EuropeanCode == upper {
			exactEU = append(exactEU, st)
		}
	}
	if len(exactEU) == 1 {
		return exactEU[0], nil
	}
	if len(exactEU) > 1 {
		return Station{}, buildAmbiguousError(trimmed, exactEU)
	}

	// 2. Exact national code (accepting unpadded 7-digit integer form like "1022001" == "01022001").
	paddedNat := trimmed
	if isAllASCIIUnsignedDigits(trimmed) && len(trimmed) < 8 {
		paddedNat = strings.Repeat("0", 8-len(trimmed)) + trimmed
	}
	var exactNat []Station
	for _, st := range stations {
		if st.NationalCode != "" && (st.NationalCode == trimmed || st.NationalCode == paddedNat) {
			exactNat = append(exactNat, st)
		}
	}
	if len(exactNat) == 1 {
		return exactNat[0], nil
	}
	if len(exactNat) > 1 {
		return Station{}, buildAmbiguousError(trimmed, exactNat)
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

	// 4. H02: Exact folded municipality BEFORE fuzzy substring matching.
	var exactMuni []Station
	for _, st := range stations {
		if foldText(st.Municipality) == folded {
			exactMuni = append(exactMuni, st)
		}
	}
	if len(exactMuni) == 1 {
		return exactMuni[0], nil
	}
	if len(exactMuni) > 1 {
		return Station{}, buildAmbiguousError(trimmed, exactMuni)
	}

	// 5. Fuzzy substring match on station code or name.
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

	// 6. Fallback substring match on municipality.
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

	return Station{}, &NotFoundError{Message: fmt.Sprintf("station %q not found in MITECO station catalog", trimmed)}
}

// isStrictEuropeanStationCode checks whether s matches the exact European station ID pattern (e.g. ES2200A, ES0012R).
func isStrictEuropeanStationCode(s string) bool {
	if len(s) != 7 {
		return false
	}
	if s[0] < 'A' || s[0] > 'Z' || s[1] < 'A' || s[1] > 'Z' {
		return false
	}
	for i := 2; i < 6; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	c := s[6]
	return (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// parseDirectExactStationCode recognizes a strictly formatted European code (ES2200A) or
// 8-digit national code with valid INE province prefix (15059005) for bounded direct WFS lookup (M04).
func parseDirectExactStationCode(raw string) (euCode, natCode string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	upper := strings.ToUpper(trimmed)
	if isStrictEuropeanStationCode(upper) {
		return upper, "", true
	}
	if len(trimmed) == 8 && isAllASCIIUnsignedDigits(trimmed) {
		if _, _, validProv := lookupProvinceFromNationalCode(trimmed); validProv {
			return "", trimmed, true
		}
	}
	return "", "", false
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

// FindNearestStations sorts stations by full-precision Haversine distance from (opts.Lat, opts.Lon),
// excludes stations lacking valid geometry (H04), applies radius and limit on unrounded distances (M07),
// and rounds DistanceKM to 2 decimals only for output display.
func FindNearestStations(stations []Station, opts NearestOptions) (totalWithin int, nearest []NearestStation) {
	type ranked struct {
		station Station
		rawDist float64
	}
	all := make([]ranked, 0, len(stations))
	for _, st := range stations {
		if st.Latitude == nil || st.Longitude == nil {
			continue
		}
		dist := HaversineKM(opts.Lat, opts.Lon, *st.Latitude, *st.Longitude)
		if opts.RadiusKM != nil && dist > *opts.RadiusKM {
			continue
		}
		all = append(all, ranked{station: st, rawDist: dist})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].rawDist != all[j].rawDist {
			return all[i].rawDist < all[j].rawDist
		}
		if all[i].station.EuropeanCode != all[j].station.EuropeanCode {
			return all[i].station.EuropeanCode < all[j].station.EuropeanCode
		}
		return all[i].station.NationalCode < all[j].station.NationalCode
	})
	totalWithin = len(all)
	limit := opts.Limit
	if limit <= 0 {
		limit = 5
	}
	if len(all) > limit {
		all = all[:limit]
	}
	out := make([]NearestStation, 0, len(all))
	for _, item := range all {
		out = append(out, NearestStation{
			Station:    item.station,
			DistanceKM: roundKM(item.rawDist),
		})
	}
	return totalWithin, out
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
// invalid UTF-8 and all Unicode control characters (including C0, DEL, and C1 controls)
// and doubling single quotes.
func QuoteCQLString(val string) (string, error) {
	if !utf8.ValidString(val) {
		return "", &ValidationError{Message: "CQL string literal must be valid UTF-8"}
	}
	for _, r := range val {
		if unicode.IsControl(r) {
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

// parseBoundedDecimalRat parses a strict RFC 8259 JSON decimal token into an exact *big.Rat
// with bounded length and exponent to prevent CPU/memory DoS and binary64 boundary rounding.
func parseBoundedDecimalRat(s string) (*big.Rat, error) {
	if len(s) == 0 || len(s) > maxDecimalTokenLen {
		return nil, errors.New("invalid decimal token")
	}
	i := 0
	if s[i] == '-' {
		i++
		if i >= len(s) {
			return nil, errors.New("invalid decimal token")
		}
	}
	// Integer part: single '0' or [1-9][0-9]*
	if s[i] == '0' {
		i++
		if i < len(s) && s[i] >= '0' && s[i] <= '9' {
			return nil, errors.New("leading zeros are not allowed")
		}
	} else if s[i] >= '1' && s[i] <= '9' {
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
	} else {
		return nil, errors.New("invalid decimal token")
	}
	// Optional fractional part
	if i < len(s) && s[i] == '.' {
		i++
		fracStart := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == fracStart {
			return nil, errors.New("invalid fractional decimal")
		}
	}
	// Optional exponent part
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		expStart := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == expStart {
			return nil, errors.New("invalid exponent")
		}
		expStr := s[expStart:i]
		// Bound exponent before SetString to prevent huge big.Rat allocations.
		expVal, err := strconv.Atoi(expStr)
		if err != nil || expVal > maxDecimalAbsExponent {
			return nil, errors.New("exponent out of supported bounds")
		}
	}
	if i != len(s) {
		return nil, errors.New("unexpected trailing characters in number")
	}
	rat, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, errors.New("failed to parse decimal number")
	}
	return rat, nil
}

// ParseExactDecimalInRange validates a strict decimal token against exact [minInt, maxInt]
// (or (minInt, maxInt] when exclusiveMin is true) BEFORE converting to float64, rejecting
// boundary rounding escapes (e.g. 90.0000000000000000001) and nonzero underflow (e.g. 1e-9999).
func ParseExactDecimalInRange(raw string, minInt, maxInt int64, exclusiveMin bool) (float64, error) {
	rat, err := parseBoundedDecimalRat(raw)
	if err != nil {
		return 0, err
	}
	minRat := new(big.Rat).SetInt64(minInt)
	maxRat := new(big.Rat).SetInt64(maxInt)
	cmpMin := rat.Cmp(minRat)
	if exclusiveMin {
		if cmpMin <= 0 {
			return 0, fmt.Errorf("value must be greater than %d", minInt)
		}
	} else {
		if cmpMin < 0 {
			return 0, fmt.Errorf("value must be at least %d", minInt)
		}
	}
	if rat.Cmp(maxRat) > 0 {
		return 0, fmt.Errorf("value must be at most %d", maxInt)
	}
	f, _ := rat.Float64()
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, errors.New("non-finite number")
	}
	// Reject nonzero underflow to 0 (e.g. 1e-350).
	if rat.Sign() != 0 && f == 0 {
		return 0, errors.New("nonzero decimal underflowed float64")
	}
	return f, nil
}

// ParseExactJSONInt64 parses an exact JSON integer token, supporting mathematically integral
// JSON Schema numbers (e.g. 2, 2.0, 2e0, 20e-1) without float64 rounding while rejecting
// fractional numbers, leading zeros, strings, booleans, and out-of-range values (L05).
func ParseExactJSONInt64(raw []byte) (int64, error) {
	trimmed := trimJSONWhitespace(raw)
	if len(trimmed) == 0 {
		return 0, errors.New("empty integer token")
	}
	rat, err := parseBoundedDecimalRat(string(trimmed))
	if err != nil {
		return 0, err
	}
	if !rat.IsInt() {
		return 0, errors.New("non-integral number")
	}
	num := rat.Num()
	if !num.IsInt64() {
		return 0, errors.New("integer out of int64 range")
	}
	return num.Int64(), nil
}

// ParsePlainJSONInt64 parses a strict plain integer token without decimal point or exponent
// (used for JSON-RPC request IDs).
func ParsePlainJSONInt64(raw []byte) (int64, error) {
	trimmed := trimJSONWhitespace(raw)
	if len(trimmed) == 0 {
		return 0, errors.New("empty integer token")
	}
	if bytes.ContainsAny(trimmed, ".eE+") {
		return 0, errors.New("invalid JSON integer")
	}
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
	rat, err := parseBoundedDecimalRat(string(trimmed))
	if err != nil {
		return 0, err
	}
	f, _ := rat.Float64()
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, errors.New("non-finite JSON number")
	}
	if rat.Sign() != 0 && f == 0 {
		return 0, errors.New("nonzero decimal underflowed float64")
	}
	return f, nil
}
