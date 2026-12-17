package aire

import (
	"encoding/json"
	"fmt"
)

const (
	sourceMITECO          = "MITECO GeoServer WFS 2.0.0 (gis.miteco.gob.es/geoserver/evaluacionambiental/ows)"
	stationsMetadata      = "Station catalog from MITECO WFS layer evaluacionambiental:ca_red_estaciones (WGS84 / EPSG:4326 shape geometry); province, CCAA, and IANA timezone (Atlantic/Canary for INE 35/38, Europe/Madrid for remaining valid INE 01..52) are derived from the 2-digit INE province prefix of cod_nacional (omitted with a warning when missing or unrecognized)."
	stationDetailMetadata = "Latest published hourly reading per pollutant (ordered NO2, O3, PM10, PM2.5, SO2; timestamps may vary by pollutant; readings older than 6 hours are marked stale); station coordinates come from ca_red_estaciones shape geometry, reading coordinates come from each reading's shape geometry (or latitud_g/longitud_g fallback), and wfs_legend/wfs_situation_code are raw upstream WFS fields (omitted when value is null) without fabricated ICA index bands."
	readingsMetadata      = "Latest published hourly readings from MITECO WFS layers evaluacionambiental:ca_vestacion_lecturas_horarias_* sorted newest first (readings older than 6 hours are marked stale); reading coordinates come from each reading's shape geometry (or latitud_g/longitud_g fallback), and wfs_legend/wfs_situation_code are raw upstream WFS fields (omitted when value is null) without fabricated ICA index bands."
	nearestMetadata       = "Great-circle distance (Haversine, WGS84 mean radius 6371.0088 km) ranked on full precision over MITECO ca_red_estaciones WGS84 shape coordinates (EPSG:4326) and rounded to 2 decimals for display; stations without valid geometry are excluded."
	pollutantsWFSNote     = "Hourly pollutant layers published by MITECO GeoServer WFS 2.0.0."
)

// ValidationError indicates invalid caller input (CLI exit 2 / MCP -32602).
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// NotFoundError indicates a missing station, municipality, or empty lookup (CLI exit 3).
type NotFoundError struct {
	Message string
}

func (e *NotFoundError) Error() string { return e.Message }

// AmbiguousCandidate summarizes one matching station when a station query is ambiguous.
type AmbiguousCandidate struct {
	EuropeanCode string `json:"european_code"`
	NationalCode string `json:"national_code"`
	Name         string `json:"name"`
	Municipality string `json:"municipality,omitempty"`
	Province     string `json:"province,omitempty"`
	CCAA         string `json:"ccaa,omitempty"`
}

// AmbiguousMatchError indicates a station query matched more than one station (CLI exit 3).
type AmbiguousMatchError struct {
	Query        string               `json:"query"`
	TotalMatches int                  `json:"total_matches"`
	Candidates   []AmbiguousCandidate `json:"candidates"`
}

func (e *AmbiguousMatchError) Error() string {
	return fmt.Sprintf("station query %q is ambiguous (%d matches); use --municipio or an exact European code (e.g. ES2100A) / 8-digit national code", e.Query, e.TotalMatches)
}

// UpstreamError indicates a network, HTTP, XML ExceptionReport, or schema failure from MITECO WFS (CLI exit 1).
type UpstreamError struct {
	StatusCode int
	Blocked    bool
	RetryAfter string
	Message    string
}

func (e *UpstreamError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.StatusCode > 0 {
		return fmt.Sprintf("MITECO WFS upstream error (HTTP %d)", e.StatusCode)
	}
	return "MITECO WFS upstream error"
}

// PollutantInfo describes one supported MITECO WFS hourly pollutant layer.
type PollutantInfo struct {
	Code            string `json:"code"`
	DisplayName     string `json:"display_name"`
	Name            string `json:"name"`
	Unit            string `json:"unit"`
	AveragingPeriod string `json:"averaging_period"`
	WFSLayer        string `json:"wfs_layer"`
}

// PollutantsResult is the response payload for listing supported pollutants.
type PollutantsResult struct {
	Count        int             `json:"count"`
	Pollutants   []PollutantInfo `json:"pollutants"`
	MetadataNote string          `json:"metadata_note"`
	Source       string          `json:"source"`
}

// Station represents a normalized MITECO national air quality monitoring station.
type Station struct {
	EuropeanCode string   `json:"european_code"`
	NationalCode string   `json:"national_code"`
	Name         string   `json:"name"`
	Municipality string   `json:"municipality,omitempty"`
	ProvinceCode string   `json:"province_code,omitempty"`
	Province     string   `json:"province,omitempty"`
	CCAA         string   `json:"ccaa,omitempty"`
	Latitude     *float64 `json:"latitude,omitempty"`
	Longitude    *float64 `json:"longitude,omitempty"`
	Timezone     string   `json:"timezone,omitempty"`
}

// StationFilterOptions configures filtering over the MITECO station catalog.
type StationFilterOptions struct {
	Search       string
	Municipality string
	CCAA         string
	Limit        int
}

// StationListResult is the response payload for listing/filtering stations.
type StationListResult struct {
	RetrievedAt  string    `json:"retrieved_at"`
	TotalMatched int       `json:"total_matched"`
	Count        int       `json:"count"`
	Stations     []Station `json:"stations"`
	Warnings     []string  `json:"warnings,omitempty"`
	MetadataNote string    `json:"metadata_note"`
	Source       string    `json:"source"`
}

// StationDetailResult combines station metadata with its latest available hourly readings.
type StationDetailResult struct {
	Station             Station   `json:"station"`
	RetrievedAt         string    `json:"retrieved_at"`
	CatalogRetrievedAt  string    `json:"catalog_retrieved_at,omitempty"`
	PollutantsAvailable []string  `json:"pollutants_available"`
	LatestReadings      []Reading `json:"latest_readings"`
	Warnings            []string  `json:"warnings,omitempty"`
	MetadataNote        string    `json:"metadata_note"`
	Source              string    `json:"source"`
}

// Reading represents one normalized hourly measurement from MITECO GeoServer WFS.
type Reading struct {
	Pollutant          string   `json:"pollutant"`
	PollutantLabel     string   `json:"pollutant_label"`
	EuropeanCode       string   `json:"european_code"`
	NationalCode       string   `json:"national_code,omitempty"`
	StationName        string   `json:"station_name"`
	Municipality       string   `json:"municipality,omitempty"`
	Province           string   `json:"province,omitempty"`
	CCAA               string   `json:"ccaa,omitempty"`
	SamplingPoint      string   `json:"sampling_point,omitempty"`
	Value              *float64 `json:"value"`
	Unit               string   `json:"unit"`
	MeasuredAtUTC      string   `json:"measured_at_utc"`
	MeasuredAtLocal    string   `json:"measured_at_local,omitempty"`
	Timezone           string   `json:"timezone,omitempty"`
	AgeHours           *float64 `json:"age_hours,omitempty"`
	Stale              bool     `json:"stale"`
	RawFecha           string   `json:"raw_fecha,omitempty"`
	WFSLegend          string   `json:"wfs_legend,omitempty"`
	WFSSituationCode   *int     `json:"wfs_situation_code,omitempty"`
	Latitude           *float64 `json:"latitude,omitempty"`
	Longitude          *float64 `json:"longitude,omitempty"`
	AttributeLatitude  *float64 `json:"attribute_latitude,omitempty"`
	AttributeLongitude *float64 `json:"attribute_longitude,omitempty"`
}

// ReadingsOptions configures an hourly readings query.
type ReadingsOptions struct {
	Pollutant    string
	Station      string
	Municipality string
	Limit        int
}

// ReadingsResult is the response payload for hourly pollutant readings.
type ReadingsResult struct {
	Pollutant          PollutantInfo `json:"pollutant"`
	Station            *Station      `json:"station,omitempty"`
	Municipality       string        `json:"municipality,omitempty"`
	RetrievedAt        string        `json:"retrieved_at"`
	CatalogRetrievedAt string        `json:"catalog_retrieved_at,omitempty"`
	TotalAvailable     *int          `json:"total_available,omitempty"`
	Count              int           `json:"count"`
	Readings           []Reading     `json:"readings"`
	Warnings           []string      `json:"warnings,omitempty"`
	MetadataNote       string        `json:"metadata_note"`
	Source             string        `json:"source"`
}

// NearestOptions configures nearest-station lookup by WGS84 coordinates.
type NearestOptions struct {
	Lat      float64
	Lon      float64
	RadiusKM *float64
	Limit    int
}

// NearestStation augments a Station with its great-circle distance in kilometers.
type NearestStation struct {
	Station
	DistanceKM float64 `json:"distance_km"`
}

// NearestStationsResult is the response payload for nearest-station lookup.
type NearestStationsResult struct {
	QueryLat          float64          `json:"query_lat"`
	QueryLon          float64          `json:"query_lon"`
	RadiusKM          *float64         `json:"radius_km,omitempty"`
	RetrievedAt       string           `json:"retrieved_at"`
	TotalWithinRadius int              `json:"total_within_radius"`
	Count             int              `json:"count"`
	Stations          []NearestStation `json:"stations"`
	Warnings          []string         `json:"warnings,omitempty"`
	MetadataNote      string           `json:"metadata_note"`
	Source            string           `json:"source"`
}

// Raw GeoJSON FeatureCollection structures returned by MITECO GeoServer WFS 2.0.0.
type rawFeatureCollection struct {
	Type           string          `json:"type"`
	Features       json.RawMessage `json:"features"`
	TotalFeatures  json.RawMessage `json:"totalFeatures"`
	NumberMatched  json.RawMessage `json:"numberMatched"`
	NumberReturned json.RawMessage `json:"numberReturned"`
	TimeStamp      string          `json:"timeStamp"`
}

type rawFeature struct {
	Type       string          `json:"type"`
	ID         string          `json:"id"`
	Geometry   json.RawMessage `json:"geometry"`
	Properties json.RawMessage `json:"properties"`
}

type rawGeometry struct {
	Type        string            `json:"type"`
	Coordinates []json.RawMessage `json:"coordinates"`
}

type rawStationProps struct {
	CodNacional     json.RawMessage `json:"cod_nacional"`
	Nombre          string          `json:"nombre"`
	CodEuropeo      string          `json:"cod_europeo"`
	Municipio       string          `json:"municipio"`
	GDBGeomAttrData any             `json:"gdb_geomattr_data"`
}

type rawReadingProps struct {
	CodNacional     json.RawMessage `json:"cod_nacional"`
	CodEstacionDem  string          `json:"cod_estacion_dem"`
	LatitudG        json.RawMessage `json:"latitud_g"`
	LongitudG       json.RawMessage `json:"longitud_g"`
	Nombre          string          `json:"nombre"`
	Magnitud        string          `json:"magnitud"`
	PuntoMuestreo   string          `json:"punto_muestreo"`
	Fecha           string          `json:"fecha"`
	Dato            json.RawMessage `json:"dato"`
	Situacion       *int            `json:"situacion"`
	Leyenda         string          `json:"leyenda"`
	FechaDate       string          `json:"fecha_date"`
	GDBGeomAttrData any             `json:"gdb_geomattr_data"`
}
