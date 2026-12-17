package aire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const sampleStationsGeoJSON = `{
  "type": "FeatureCollection",
  "features": [
    {
      "type": "Feature",
      "id": "ca_red_estaciones.1",
      "geometry": {"type": "Point", "coordinates": [-2.61944444, 42.51833337]},
      "geometry_name": "shape",
      "properties": {
        "cod_nacional": "01022001",
        "nombre": "EL CIEGO",
        "cod_europeo": "ES1672A",
        "municipio": "ELCIEGO",
        "gdb_geomattr_data": "[B@5bd131cd"
      }
    },
    {
      "type": "Feature",
      "id": "ca_red_estaciones.2",
      "geometry": {"type": "Point", "coordinates": [-3.77444444, 40.51805559]},
      "geometry_name": "shape",
      "properties": {
        "cod_nacional": "28079058",
        "nombre": "EL PARDO",
        "cod_europeo": "ES1945A",
        "municipio": "MADRID",
        "gdb_geomattr_data": "[B@160f3ccd"
      }
    },
    {
      "type": "Feature",
      "id": "ca_red_estaciones.3",
      "geometry": {"type": "Point", "coordinates": [-3.73194444, 40.39472226]},
      "geometry_name": "shape",
      "properties": {
        "cod_nacional": "28079018",
        "nombre": "FAROLILLO",
        "cod_europeo": "ES0126A",
        "municipio": "MADRID",
        "gdb_geomattr_data": "[B@727ebaa1"
      }
    },
    {
      "type": "Feature",
      "id": "ca_red_estaciones.4",
      "geometry": {"type": "Point", "coordinates": [-3.531, 40.351]},
      "geometry_name": "shape",
      "properties": {
        "cod_nacional": "28123001",
        "nombre": "RIVAS",
        "cod_europeo": "ES1568A",
        "municipio": "RIVAS-VACIAMADRID",
        "gdb_geomattr_data": null
      }
    },
    {
      "type": "Feature",
      "id": "ca_red_estaciones.5",
      "geometry": {"type": "Point", "coordinates": [-15.445028, 27.89763902]},
      "geometry_name": "shape",
      "properties": {
        "cod_nacional": "35002001",
        "nombre": "AGÜIMES",
        "cod_europeo": "ES1745A",
        "municipio": "AGÜIMES",
        "gdb_geomattr_data": "[B@deadbeef"
      }
    },
    {
      "type": "Feature",
      "id": "ca_red_estaciones.6",
      "geometry": {"type": "Point", "coordinates": [-5.3147, 35.89300003]},
      "geometry_name": "shape",
      "properties": {
        "cod_nacional": "51001001",
        "nombre": "PUERTO ESPAÑA",
        "cod_europeo": "ES2100A",
        "municipio": "CEUTA",
        "gdb_geomattr_data": "[B@12345678"
      }
    },
    {
      "type": "Feature",
      "id": "ca_red_estaciones.7",
      "geometry": {"type": "Point", "coordinates": [2.65, 39.57]},
      "geometry_name": "shape",
      "properties": {
        "cod_nacional": "07040001",
        "nombre": "PALMA FONERS",
        "cod_europeo": "ES1605A",
        "municipio": "PALMA",
        "gdb_geomattr_data": "[B@99999999"
      }
    }
  ],
  "totalFeatures": 7,
  "numberMatched": 7,
  "numberReturned": 7,
  "timeStamp": "2026-12-17T16:23:17.337Z"
}`

const sampleNO2ReadingsGeoJSON = `{
  "type": "FeatureCollection",
  "features": [
    {
      "type": "Feature",
      "id": "ca_vestacion_lecturas_horarias_NO2.1",
      "geometry": {"type": "Point", "coordinates": [-2.61944444, 42.51833337]},
      "properties": {
        "cod_nacional": 1022001,
        "cod_estacion_dem": "ES1672A",
        "latitud_g": 42.51833333,
        "longitud_g": -2.61944444,
        "nombre": "EL CIEGO",
        "magnitud": "NO2",
        "punto_muestreo": "01022001_8_8",
        "fecha": "2026/12/17 14:00:00",
        "dato": 0,
        "situacion": 0,
        "leyenda": "<=50 ug/m3",
        "fecha_date": "2026-12-17T14:00:00Z",
        "gdb_geomattr_data": "[B@abc123"
      }
    },
    {
      "type": "Feature",
      "id": "ca_vestacion_lecturas_horarias_NO2.2",
      "geometry": {"type": "Point", "coordinates": [-15.445028, 27.89763902]},
      "properties": {
        "cod_nacional": 35002001,
        "cod_estacion_dem": "ES1745A",
        "latitud_g": 27.897639,
        "longitud_g": -15.445028,
        "nombre": "AGÜIMES",
        "magnitud": "NO2",
        "punto_muestreo": "35002001_8_8",
        "fecha": "2026/12/17 14:00:00",
        "dato": 6.5,
        "situacion": 0,
        "leyenda": "<=50 ug/m3",
        "fecha_date": "",
        "gdb_geomattr_data": null
      }
    }
  ],
  "totalFeatures": 541749,
  "numberMatched": 541749,
  "numberReturned": 2,
  "timeStamp": "2026-12-17T16:23:17.689Z"
}`

const samplePM25ReadingsGeoJSON = `{
  "type": "FeatureCollection",
  "features": [
    {
      "type": "Feature",
      "id": "ca_vestacion_lecturas_horarias_PM25.1",
      "geometry": {"type": "Point", "coordinates": [-5.3147, 35.89300003]},
      "properties": {
        "cod_nacional": 51001001,
        "cod_estacion_dem": "ES2100A",
        "latitud_g": 35.893,
        "longitud_g": -5.3147,
        "nombre": "PUERTO ESPAÑA",
        "magnitud": "PM2.5",
        "punto_muestreo": "51001001_9_49",
        "fecha": "2026/12/17 15:00:00",
        "dato": 2.38,
        "situacion": 0,
        "leyenda": "<=12.5 ug/m3",
        "fecha_date": "2026-12-17T15:00:00Z"
      }
    }
  ],
  "totalFeatures": 100,
  "numberMatched": 100,
  "numberReturned": 1,
  "timeStamp": "2026-12-17T16:23:18.706Z"
}`

const emptyGeoJSON = `{"type":"FeatureCollection","features":[],"totalFeatures":0,"numberMatched":0,"numberReturned":0,"timeStamp":"2026-12-17T16:23:50.666Z","crs":null}`

func TestValidateLoopbackBaseURL(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr bool
	}{
		{name: "localhost http", raw: "http://localhost:8080/ows/", want: "http://localhost:8080/ows"},
		{name: "127.0.0.1 http", raw: "http://127.0.0.1:19999", want: "http://127.0.0.1:19999"},
		{name: "ipv6 loopback bracketed", raw: "https://[::1]:8443/geoserver/ows", want: "https://[::1]:8443/geoserver/ows"},
		{name: "uppercase LOCALHOST", raw: "http://LOCALHOST:9000", want: "http://LOCALHOST:9000"},
		{name: "empty rejected", raw: "   ", wantErr: true},
		{name: "remote host rejected", raw: "https://gis.miteco.gob.es/geoserver/evaluacionambiental/ows", wantErr: true},
		{name: "unicode lookalike rejected", raw: "http://localho\u017ft:8080", wantErr: true},
		{name: "userinfo rejected", raw: "http://user:pass@127.0.0.1:8080", wantErr: true},
		{name: "query rejected", raw: "http://127.0.0.1:8080/ows?a=1", wantErr: true},
		{name: "force query rejected", raw: "http://127.0.0.1:8080/ows?", wantErr: true},
		{name: "fragment rejected", raw: "http://127.0.0.1:8080/ows#frag", wantErr: true},
		{name: "empty port rejected", raw: "http://127.0.0.1:/ows", wantErr: true},
		{name: "port out of range", raw: "http://127.0.0.1:70000", wantErr: true},
		{name: "unbracketed ipv6 rejected", raw: "http://::1:8080", wantErr: true},
		{name: "ipv6 zone rejected", raw: "http://[::1%25lo]:8080", wantErr: true},
		{name: "ftp scheme rejected", raw: "ftp://127.0.0.1:21", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ValidateLoopbackBaseURL(tt.raw)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %q", tt.raw, got)
				}
				var valErr *ValidationError
				if !errors.As(err, &valErr) {
					t.Fatalf("expected ValidationError, got %T: %v", err, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tt.raw, err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNormalizePollutant(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{name: "NO2", in: "NO2", want: "NO2"},
		{name: "lowercase o3", in: " o3 ", want: "O3"},
		{name: "PM10", in: "pm10", want: "PM10"},
		{name: "PM25", in: "PM25", want: "PM25"},
		{name: "PM2.5 alias", in: "PM2.5", want: "PM25"},
		{name: "pm2.5 lowercase alias", in: "pm2.5", want: "PM25"},
		{name: "SO2", in: "so2", want: "SO2"},
		{name: "blank rejected", in: " ", wantErr: true},
		{name: "unsupported CO rejected", in: "CO", wantErr: true},
		{name: "injection rejected", in: "NO2' OR 1=1", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info, err := LookupPollutant(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %+v", tt.in, info)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tt.in, err)
			}
			if info.Code != tt.want {
				t.Fatalf("got code %q, want %q", info.Code, tt.want)
			}
		})
	}
}

func TestCQLFilterSafety(t *testing.T) {
	tests := []struct {
		name    string
		codes   []string
		want    string
		wantErr bool
	}{
		{name: "single valid code", codes: []string{"ES2100A"}, want: "cod_estacion_dem='ES2100A'"},
		{name: "multiple valid codes", codes: []string{"ES0126A", "ES1945A"}, want: "cod_estacion_dem IN ('ES0126A','ES1945A')"},
		{name: "reject empty slice", codes: nil, wantErr: true},
		{name: "reject quote injection", codes: []string{"ES2100A' OR '1'='1"}, wantErr: true},
		{name: "reject semicolon", codes: []string{"ES2100A;DROP"}, wantErr: true},
		{name: "reject whitespace", codes: []string{"ES2100A OR 1=1"}, wantErr: true},
		{name: "reject parens", codes: []string{"ES2100A)"}, wantErr: true},
		{name: "reject NUL", codes: []string{"ES2100A\x00"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := BuildStationCodeCQLFilter(tt.codes)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}

	t.Run("QuoteCQLString escapes single quotes and blocks control chars", func(t *testing.T) {
		q, err := QuoteCQLString("L'HOSPITALET")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if q != "'L''HOSPITALET'" {
			t.Fatalf("got %q, want %q", q, "'L''HOSPITALET'")
		}
		if _, err := QuoteCQLString("bad\nline"); err == nil {
			t.Fatal("expected error for newline in CQL string")
		}
	})
}

func TestStationsFilteringAndResolution(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("typeNames") != LayerStations {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json;charset=UTF-8")
		_, _ = w.Write([]byte(sampleStationsGeoJSON))
	}))
	defer srv.Close()

	client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))

	t.Run("list all and scrub binary artifact", func(t *testing.T) {
		res, err := client.Stations(context.Background(), StationFilterOptions{})
		if err != nil {
			t.Fatalf("Stations failed: %v", err)
		}
		if res.TotalMatched != 7 || res.Count != 7 {
			t.Fatalf("got total=%d count=%d, want 7/7", res.TotalMatched, res.Count)
		}
		rawJSON, _ := json.Marshal(res)
		if strings.Contains(string(rawJSON), "[B@") || strings.Contains(string(rawJSON), "gdb_geomattr_data") {
			t.Fatalf("binary artifact leaked into output: %s", string(rawJSON))
		}
		// Verify Canary timezone vs Peninsula timezone.
		byCode := map[string]Station{}
		for _, st := range res.Stations {
			byCode[st.EuropeanCode] = st
		}
		if byCode["ES1745A"].Timezone != "Atlantic/Canary" || byCode["ES1745A"].CCAA != "Canarias" {
			t.Fatalf("unexpected Canary metadata: %+v", byCode["ES1745A"])
		}
		if byCode["ES1945A"].Timezone != "Europe/Madrid" || byCode["ES1945A"].Province != "Madrid" || byCode["ES1945A"].CCAA != "Comunidad de Madrid" {
			t.Fatalf("unexpected Madrid metadata: %+v", byCode["ES1945A"])
		}
		if byCode["ES1672A"].Province != "Araba/Álava" || byCode["ES1672A"].CCAA != "País Vasco" {
			t.Fatalf("unexpected Basque metadata: %+v", byCode["ES1672A"])
		}
	})

	t.Run("accent-insensitive NFC and NFD search", func(t *testing.T) {
		for _, q := range []string{"aguimes", "AGÜIMES", "Agu\u0308imes"} {
			res, err := client.Stations(context.Background(), StationFilterOptions{Search: q})
			if err != nil {
				t.Fatalf("search %q failed: %v", q, err)
			}
			if res.Count != 1 || res.Stations[0].EuropeanCode != "ES1745A" {
				t.Fatalf("search %q got %+v", q, res.Stations)
			}
		}
	})

	t.Run("exact municipality match avoids RIVAS-VACIAMADRID when querying Madrid", func(t *testing.T) {
		res, err := client.Stations(context.Background(), StationFilterOptions{Municipality: "Madrid"})
		if err != nil {
			t.Fatalf("municipio Madrid failed: %v", err)
		}
		if res.Count != 2 {
			t.Fatalf("got %d stations for Madrid, want 2 (excluding Rivas-Vaciamadrid): %+v", res.Count, res.Stations)
		}
	})

	t.Run("CCAA filtering with alias Baleares and Pais Vasco", func(t *testing.T) {
		resB, err := client.Stations(context.Background(), StationFilterOptions{CCAA: "Baleares"})
		if err != nil || resB.Count != 1 || resB.Stations[0].EuropeanCode != "ES1605A" {
			t.Fatalf("CCAA Baleares failed: err=%v res=%+v", err, resB)
		}
		resPV, err := client.Stations(context.Background(), StationFilterOptions{CCAA: "Pais Vasco"})
		if err != nil || resPV.Count != 1 || resPV.Stations[0].EuropeanCode != "ES1672A" {
			t.Fatalf("CCAA Pais Vasco failed: err=%v res=%+v", err, resPV)
		}
	})

	t.Run("ambiguous station resolution returns AmbiguousMatchError", func(t *testing.T) {
		_, err := client.ResolveStation(context.Background(), "EL ")
		var ambErr *AmbiguousMatchError
		if !errors.As(err, &ambErr) {
			t.Fatalf("expected AmbiguousMatchError, got %T: %v", err, err)
		}
		if ambErr.TotalMatches != 2 {
			t.Fatalf("expected 2 matches, got %d", ambErr.TotalMatches)
		}
	})

	t.Run("station not found returns NotFoundError", func(t *testing.T) {
		_, err := client.ResolveStation(context.Background(), "ES9999Z")
		var nfErr *NotFoundError
		if !errors.As(err, &nfErr) {
			t.Fatalf("expected NotFoundError, got %T: %v", err, err)
		}
	})

	t.Run("leading-zero national code resolves station", func(t *testing.T) {
		st, err := client.ResolveStation(context.Background(), "1022001")
		if err != nil {
			t.Fatalf("ResolveStation failed: %v", err)
		}
		if st.EuropeanCode != "ES1672A" || st.NationalCode != "01022001" {
			t.Fatalf("unexpected station: %+v", st)
		}
	})
}

func TestReadingsAndStationDetail(t *testing.T) {
	var lastCQL atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("srsName") != "EPSG:4326" {
			t.Errorf("expected srsName=EPSG:4326, got %q", q.Get("srsName"))
		}
		if cql := q.Get("CQL_FILTER"); cql != "" {
			lastCQL.Store(cql)
		}
		w.Header().Set("Content-Type", "application/json;charset=UTF-8")
		switch q.Get("typeNames") {
		case LayerStations:
			_, _ = w.Write([]byte(sampleStationsGeoJSON))
		case "evaluacionambiental:ca_vestacion_lecturas_horarias_NO2":
			_, _ = w.Write([]byte(sampleNO2ReadingsGeoJSON))
		case "evaluacionambiental:ca_vestacion_lecturas_horarias_PM25":
			_, _ = w.Write([]byte(samplePM25ReadingsGeoJSON))
		default:
			_, _ = w.Write([]byte(emptyGeoJSON))
		}
	}))
	defer srv.Close()

	client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))

	t.Run("readings normalize zero value, padding, timestamps, and Canary timezone", func(t *testing.T) {
		res, err := client.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Limit: 5})
		if err != nil {
			t.Fatalf("Readings failed: %v", err)
		}
		if res.TotalAvailable != 541749 || res.Count != 2 {
			t.Fatalf("unexpected counts: total=%d count=%d", res.TotalAvailable, res.Count)
		}
		r0 := res.Readings[0]
		if r0.NationalCode != "01022001" {
			t.Fatalf("expected zero-padded national code 01022001, got %q", r0.NationalCode)
		}
		if r0.Value == nil || *r0.Value != 0 {
			t.Fatalf("expected 0 value preserved, got %v", r0.Value)
		}
		if r0.MeasuredAtUTC != "2026-12-17T14:00:00Z" || r0.MeasuredAtLocal != "2026-12-17T15:00:00+01:00" {
			t.Fatalf("unexpected Peninsula timestamps: utc=%q local=%q", r0.MeasuredAtUTC, r0.MeasuredAtLocal)
		}
		if r0.Municipality != "ELCIEGO" || r0.WFSLegend != "<=50 ug/m3" || r0.WFSSituationCode == nil || *r0.WFSSituationCode != 0 {
			t.Fatalf("unexpected reading metadata: %+v", r0)
		}
		// Second reading had empty fecha_date -> fallback to fecha in UTC -> Atlantic/Canary in Dec (UTC+0).
		r1 := res.Readings[1]
		if r1.Timezone != "Atlantic/Canary" || r1.MeasuredAtUTC != "2026-12-17T14:00:00Z" || r1.MeasuredAtLocal != "2026-12-17T14:00:00Z" {
			t.Fatalf("unexpected Canary reading timestamps: tz=%q utc=%q local=%q", r1.Timezone, r1.MeasuredAtUTC, r1.MeasuredAtLocal)
		}
	})

	t.Run("readings with station builds safe CQL_FILTER", func(t *testing.T) {
		res, err := client.Readings(context.Background(), ReadingsOptions{Pollutant: "PM2.5", Station: "ES2100A", Limit: 2})
		if err != nil {
			t.Fatalf("Readings failed: %v", err)
		}
		if res.Pollutant.Code != "PM25" || res.Pollutant.DisplayName != "PM2.5" {
			t.Fatalf("unexpected pollutant: %+v", res.Pollutant)
		}
		if got, _ := lastCQL.Load().(string); got != "cod_estacion_dem='ES2100A'" {
			t.Fatalf("unexpected CQL_FILTER: %q", got)
		}
	})

	t.Run("readings with municipality builds safe IN CQL_FILTER", func(t *testing.T) {
		_, err := client.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Municipality: "Madrid", Limit: 5})
		if err != nil {
			t.Fatalf("Readings failed: %v", err)
		}
		got, _ := lastCQL.Load().(string)
		if got != "cod_estacion_dem IN ('ES0126A','ES1945A')" {
			t.Fatalf("unexpected municipality CQL_FILTER: %q", got)
		}
	})

	t.Run("combining station and municipality rejected", func(t *testing.T) {
		_, err := client.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Station: "ES2100A", Municipality: "Madrid"})
		var valErr *ValidationError
		if !errors.As(err, &valErr) {
			t.Fatalf("expected ValidationError, got %T: %v", err, err)
		}
	})

	t.Run("StationDetail returns station plus available hourly pollutants", func(t *testing.T) {
		detail, err := client.StationDetail(context.Background(), "ES2100A")
		if err != nil {
			t.Fatalf("StationDetail failed: %v", err)
		}
		if detail.Station.EuropeanCode != "ES2100A" {
			t.Fatalf("unexpected station: %+v", detail.Station)
		}
		if len(detail.LatestReadings) != 2 {
			t.Fatalf("expected 2 non-empty pollutant readings (NO2 + PM25), got %d", len(detail.LatestReadings))
		}
	})
}

func TestNearestStations(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(sampleStationsGeoJSON))
	}))
	defer srv.Close()

	client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))

	t.Run("nearest to Puerta del Sol Madrid", func(t *testing.T) {
		res, err := client.NearestStations(context.Background(), NearestOptions{Lat: 40.4168, Lon: -3.7038, Limit: 2})
		if err != nil {
			t.Fatalf("NearestStations failed: %v", err)
		}
		if res.Count != 2 {
			t.Fatalf("expected 2 results, got %d", res.Count)
		}
		if res.Stations[0].EuropeanCode != "ES0126A" {
			t.Fatalf("expected FAROLILLO (ES0126A) closest to Sol, got %s (%.2f km)", res.Stations[0].EuropeanCode, res.Stations[0].DistanceKM)
		}
		if res.Stations[0].DistanceKM > 5 || res.Stations[0].DistanceKM <= 0 {
			t.Fatalf("unexpected distance to FAROLILLO: %.2f km", res.Stations[0].DistanceKM)
		}
	})

	t.Run("radius filter", func(t *testing.T) {
		r := 5.0
		res, err := client.NearestStations(context.Background(), NearestOptions{Lat: 40.4168, Lon: -3.7038, RadiusKM: &r, Limit: 10})
		if err != nil {
			t.Fatalf("NearestStations failed: %v", err)
		}
		if res.Count != 1 || res.TotalWithinRadius != 1 {
			t.Fatalf("expected 1 station within 5km, got count=%d total=%d", res.Count, res.TotalWithinRadius)
		}
	})

	t.Run("invalid coordinates rejected before network", func(t *testing.T) {
		badRadius := -1.0
		cases := []NearestOptions{
			{Lat: 91, Lon: 0, Limit: 5},
			{Lat: 0, Lon: -181, Limit: 5},
			{Lat: math.NaN(), Lon: 0, Limit: 5},
			{Lat: 40, Lon: math.Inf(1), Limit: 5},
			{Lat: 40, Lon: -3, RadiusKM: &badRadius, Limit: 5},
		}
		for _, tc := range cases {
			_, err := client.NearestStations(context.Background(), tc)
			var valErr *ValidationError
			if !errors.As(err, &valErr) {
				t.Fatalf("expected ValidationError for %+v, got %T: %v", tc, err, err)
			}
		}
	})
}

func TestHTTPClientHardening(t *testing.T) {
	t.Run("403 and 429 fail immediately at headers with zero retries", func(t *testing.T) {
		for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests} {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.Header().Set("Retry-After", "60")
				w.WriteHeader(status)
				_, _ = w.Write([]byte("blocked"))
			}))
			client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
			_, err := client.Stations(context.Background(), StationFilterOptions{})
			srv.Close()
			if hits.Load() != 1 {
				t.Fatalf("status %d: expected 1 attempt, got %d", status, hits.Load())
			}
			var upErr *UpstreamError
			if !errors.As(err, &upErr) || !upErr.Blocked || upErr.StatusCode != status || upErr.RetryAfter != "60" {
				t.Fatalf("status %d: unexpected error %#v", status, err)
			}
		}
	})

	t.Run("500 retries once and succeeds", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if hits.Add(1) == 1 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(sampleStationsGeoJSON))
		}))
		defer srv.Close()
		client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
		res, err := client.Stations(context.Background(), StationFilterOptions{})
		if err != nil {
			t.Fatalf("expected retry to succeed, got %v", err)
		}
		if hits.Load() != 2 || res.Count != 7 {
			t.Fatalf("hits=%d count=%d", hits.Load(), res.Count)
		}
	})

	t.Run("503 with large Retry-After does not retry", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer srv.Close()
		client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
		_, err := client.Stations(context.Background(), StationFilterOptions{})
		if hits.Load() != 1 || err == nil {
			t.Fatalf("expected 1 hit and error, got hits=%d err=%v", hits.Load(), err)
		}
	})

	t.Run("GeoServer XML ExceptionReport parsed cleanly", func(t *testing.T) {
		xmlBody := `<?xml version="1.0" encoding="UTF-8"?><ows:ExceptionReport version="2.0.0"><ows:Exception exceptionCode="InvalidParameterValue"><ows:ExceptionText>Illegal property name: bad_col</ows:ExceptionText></ows:Exception></ows:ExceptionReport>`
		for _, code := range []int{http.StatusBadRequest, http.StatusOK} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(code)
				_, _ = w.Write([]byte(xmlBody))
			}))
			client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
			_, err := client.Stations(context.Background(), StationFilterOptions{})
			srv.Close()
			var upErr *UpstreamError
			if !errors.As(err, &upErr) {
				t.Fatalf("code %d: expected UpstreamError, got %T: %v", code, err, err)
			}
			if !strings.Contains(upErr.Message, "Illegal property name: bad_col") || strings.Contains(upErr.Message, "<ows:ExceptionReport") {
				t.Fatalf("code %d: unexpected parsed message: %q", code, upErr.Message)
			}
		}
	})

	t.Run("cross-origin redirect blocked without leaking target URL", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "https://evil.example.test/secret-token")
			w.WriteHeader(http.StatusFound)
		}))
		defer srv.Close()
		client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
		_, err := client.Stations(context.Background(), StationFilterOptions{})
		if err == nil {
			t.Fatal("expected redirect error")
		}
		if strings.Contains(err.Error(), "evil.example.test") || strings.Contains(err.Error(), "secret-token") {
			t.Fatalf("redirect target leaked in error: %v", err)
		}
	})

	t.Run("malformed redirect rejected without leaking location", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "http://[::1:bad/secret")
			w.WriteHeader(http.StatusFound)
		}))
		defer srv.Close()
		client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
		_, err := client.Stations(context.Background(), StationFilterOptions{})
		if err == nil {
			t.Fatal("expected malformed redirect error")
		}
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("malformed redirect leaked in error: %v", err)
		}
	})

	t.Run("invalid UTF-8 rejected", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte{0xff, 0xfe, '{', '}'})
		}))
		defer srv.Close()
		client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
		_, err := client.Stations(context.Background(), StationFilterOptions{})
		if err == nil || !strings.Contains(err.Error(), "UTF-8") {
			t.Fatalf("expected UTF-8 error, got %v", err)
		}
	})

	t.Run("response cap enforced", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(strings.Repeat(" ", 256)))
		}))
		defer srv.Close()
		client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0), withMaxResponseBytes(64))
		_, err := client.Stations(context.Background(), StationFilterOptions{})
		if err == nil || !strings.Contains(err.Error(), "safety limit") {
			t.Fatalf("expected safety limit error, got %v", err)
		}
	})
}

func TestLiveMITECO(t *testing.T) {
	if os.Getenv("CALIDAD_AIRE_LIVE") != "1" {
		t.Skip("set CALIDAD_AIRE_LIVE=1 to run live tests against gis.miteco.gob.es")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := NewClient()

	stations, err := client.Stations(ctx, StationFilterOptions{Limit: 0})
	if err != nil {
		t.Fatalf("live Stations failed: %v", err)
	}
	if stations.TotalMatched < 700 {
		t.Fatalf("expected >=700 live stations, got %d", stations.TotalMatched)
	}
	t.Logf("live stations: total=%d", stations.TotalMatched)

	for _, p := range []string{"NO2", "O3", "PM10", "PM25", "SO2"} {
		res, err := client.Readings(ctx, ReadingsOptions{Pollutant: p, Limit: 2})
		if err != nil {
			t.Fatalf("live Readings(%s) failed: %v", p, err)
		}
		if res.Count == 0 {
			t.Fatalf("live Readings(%s) returned 0 readings", p)
		}
		t.Logf("live %s: total_available=%d latest=%s station=%s value=%v %s",
			p, res.TotalAvailable, res.Readings[0].MeasuredAtUTC, res.Readings[0].EuropeanCode,
			fmtVal(res.Readings[0].Value), res.Readings[0].Unit)
	}

	nearest, err := client.NearestStations(ctx, NearestOptions{Lat: 40.4168, Lon: -3.7038, Limit: 3})
	if err != nil {
		t.Fatalf("live NearestStations failed: %v", err)
	}
	if nearest.Count != 3 {
		t.Fatalf("expected 3 nearest stations, got %d", nearest.Count)
	}
	t.Logf("live nearest to Madrid Sol: %s (%s) %.2f km", nearest.Stations[0].Name, nearest.Stations[0].EuropeanCode, nearest.Stations[0].DistanceKM)
}

func fmtVal(v *float64) string {
	if v == nil {
		return "null"
	}
	return fmt.Sprintf("%.2f", *v)
}
