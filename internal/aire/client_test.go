package aire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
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
        "nombre": "RIVAS-VACIAMADRID",
        "cod_europeo": "ES1807A",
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
        "fecha_date": "2026-12-17T14:00:00Z",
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

const sampleES2100ANO2GeoJSON = `{
  "type": "FeatureCollection",
  "features": [
    {
      "type": "Feature",
      "id": "ca_vestacion_lecturas_horarias_NO2.99",
      "geometry": {"type": "Point", "coordinates": [-5.3147, 35.89300003]},
      "properties": {
        "cod_nacional": 51001001,
        "cod_estacion_dem": "ES2100A",
        "latitud_g": 35.893,
        "longitud_g": -5.3147,
        "nombre": "PUERTO ESPAÑA",
        "magnitud": "NO2",
        "punto_muestreo": "51001001_8_8",
        "fecha": "2026/12/17 14:00:00",
        "dato": 45.28,
        "situacion": 0,
        "leyenda": "<=50 ug/m3",
        "fecha_date": "2026-12-17T14:00:00Z"
      }
    }
  ],
  "totalFeatures": 1,
  "numberMatched": 1,
  "numberReturned": 1
}`

const sampleMadridNO2GeoJSON = `{
  "type": "FeatureCollection",
  "features": [
    {
      "type": "Feature",
      "id": "ca_vestacion_lecturas_horarias_NO2.m1",
      "geometry": {"type": "Point", "coordinates": [-3.73194444, 40.39472226]},
      "properties": {
        "cod_nacional": 28079018,
        "cod_estacion_dem": "ES0126A",
        "nombre": "FAROLILLO",
        "magnitud": "NO2",
        "punto_muestreo": "28079018_8_8",
        "fecha": "2026/12/17 14:00:00",
        "dato": 12.0,
        "situacion": 0,
        "leyenda": "<=50 ug/m3",
        "fecha_date": "2026-12-17T14:00:00Z"
      }
    }
  ],
  "totalFeatures": 1,
  "numberMatched": 1,
  "numberReturned": 1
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
		{name: "uppercase LOCALHOST canonicalized to lowercase (H01)", raw: "http://LOCALHOST:9000", want: "http://localhost:9000"},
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

func TestH01LoopbackOverrideBypassesProxyDirectAndRedirected(t *testing.T) {
	var proxyHits atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		w.WriteHeader(http.StatusTeapot)
	}))
	defer proxySrv.Close()

	var originHits atomic.Int32
	var originSrv *httptest.Server
	originSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits := originHits.Add(1)
		if hits == 1 && r.URL.Path == "/redirect-case" {
			u, _ := url.Parse(originSrv.URL)
			w.Header().Set("Location", "http://LOCALHOST:"+u.Port()+"/ows?"+r.URL.RawQuery)
			w.WriteHeader(http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(sampleStationsGeoJSON))
	}))
	defer originSrv.Close()

	u, _ := url.Parse(originSrv.URL)
	t.Setenv("HTTP_PROXY", proxySrv.URL)
	t.Setenv("HTTPS_PROXY", proxySrv.URL)
	t.Setenv("NO_PROXY", "")

	validated, err := ValidateLoopbackBaseURL("http://LOCALHOST:" + u.Port() + "/redirect-case")
	if err != nil {
		t.Fatalf("ValidateLoopbackBaseURL failed: %v", err)
	}
	client := NewClient(WithBaseURL(validated), WithRetryDelay(0))
	res, err := client.Stations(context.Background(), StationFilterOptions{})
	if err != nil {
		t.Fatalf("Stations via mixed-case loopback redirect failed: %v", err)
	}
	if proxyHits.Load() != 0 {
		t.Fatalf("H01 regression: loopback override routed %d request(s) through HTTP_PROXY", proxyHits.Load())
	}
	if originHits.Load() != 2 || res.Count != 7 {
		t.Fatalf("expected 2 origin hits (initial + redirected) and 7 stations, got hits=%d count=%d", originHits.Load(), res.Count)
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

func TestCQLFilterSafetyAndL01(t *testing.T) {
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

	t.Run("QuoteCQLString escapes single quotes and blocks C0, C1, and invalid UTF-8 (L01)", func(t *testing.T) {
		q, err := QuoteCQLString("L'HOSPITALET")
		if err != nil || q != "'L''HOSPITALET'" {
			t.Fatalf("got q=%q err=%v", q, err)
		}
		for _, bad := range []string{"bad\nline", "bad\u0085nel", "bad\u009bcsi", string([]byte{0xff, 0xfe})} {
			if _, err := QuoteCQLString(bad); err == nil {
				t.Fatalf("expected error for %q in QuoteCQLString", bad)
			}
		}
	})
}

func TestH02StationResolutionPrecedence(t *testing.T) {
	stations := []Station{
		{EuropeanCode: "ES1945A", NationalCode: "28079058", Name: "EL PARDO", Municipality: "MADRID"},
		{EuropeanCode: "ES0126A", NationalCode: "28079018", Name: "FAROLILLO", Municipality: "MADRID"},
		{EuropeanCode: "ES1807A", NationalCode: "28123001", Name: "RIVAS-VACIAMADRID", Municipality: "RIVAS-VACIAMADRID"},
		{EuropeanCode: "ES2039A", NationalCode: "15055001", Name: "ESTACION NEDA SUR", Municipality: "NEDA"},
		{EuropeanCode: "ES2034A", NationalCode: "25119001", Name: "JUNEDA", Municipality: "JUNEDA"},
		{EuropeanCode: "ES1599A", NationalCode: "20016001", Name: "PAGOETA", Municipality: "AIA"},
		{EuropeanCode: "ES1999A", NationalCode: "25209001", Name: "CAIAC", Municipality: "SORT"},
	}

	t.Run("Madrid returns AmbiguousMatchError for Madrid stations, NOT Rivas-Vaciamadrid", func(t *testing.T) {
		_, err := ResolveStation(stations, "Madrid")
		var amb *AmbiguousMatchError
		if !errors.As(err, &amb) {
			t.Fatalf("expected AmbiguousMatchError, got %T: %v", err, err)
		}
		if amb.TotalMatches != 2 {
			t.Fatalf("expected 2 Madrid matches, got %d: %+v", amb.TotalMatches, amb.Candidates)
		}
		for _, c := range amb.Candidates {
			if c.EuropeanCode == "ES1807A" {
				t.Fatalf("Rivas-Vaciamadrid should not match exact municipality Madrid: %+v", amb.Candidates)
			}
		}
	})

	t.Run("Neda selects exact municipality NEDA instead of substring JUNEDA", func(t *testing.T) {
		st, err := ResolveStation(stations, "Neda")
		if err != nil {
			t.Fatalf("ResolveStation(Neda) failed: %v", err)
		}
		if st.EuropeanCode != "ES2039A" {
			t.Fatalf("got %s (%s), want ES2039A (NEDA)", st.EuropeanCode, st.Name)
		}
	})

	t.Run("Aia selects exact municipality AIA instead of substring CAIAC", func(t *testing.T) {
		st, err := ResolveStation(stations, "Aia")
		if err != nil {
			t.Fatalf("ResolveStation(Aia) failed: %v", err)
		}
		if st.EuropeanCode != "ES1599A" {
			t.Fatalf("got %s (%s), want ES1599A (AIA)", st.EuropeanCode, st.Name)
		}
	})
}

func TestStationsFilteringAndL10CacheTimestamp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("typeNames") != LayerStations {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json;charset=UTF-8")
		_, _ = w.Write([]byte(sampleStationsGeoJSON))
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 17, 16, 0, 0, 0, time.UTC)
	client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0), WithNowFunc(func() time.Time { return now }))

	t.Run("list all, scrub binary artifact, and preserve cached RetrievedAt (L10)", func(t *testing.T) {
		res1, err := client.Stations(context.Background(), StationFilterOptions{})
		if err != nil {
			t.Fatalf("Stations failed: %v", err)
		}
		if res1.TotalMatched != 7 || res1.Count != 7 {
			t.Fatalf("got total=%d count=%d, want 7/7", res1.TotalMatched, res1.Count)
		}
		rawJSON, _ := json.Marshal(res1)
		if strings.Contains(string(rawJSON), "[B@") || strings.Contains(string(rawJSON), "gdb_geomattr_data") {
			t.Fatalf("binary artifact leaked into output: %s", string(rawJSON))
		}
		now = now.Add(5 * time.Minute)
		res2, err := client.Stations(context.Background(), StationFilterOptions{})
		if err != nil {
			t.Fatalf("second Stations failed: %v", err)
		}
		if res2.RetrievedAt != res1.RetrievedAt {
			t.Fatalf("L10 regression: cached RetrievedAt advanced from %q to %q", res1.RetrievedAt, res2.RetrievedAt)
		}
	})

	t.Run("accent-insensitive NFC and NFD search", func(t *testing.T) {
		for _, q := range []string{"aguimes", "AGÜIMES", "Agu\u0308imes"} {
			res, err := client.Stations(context.Background(), StationFilterOptions{Search: q})
			if err != nil || res.Count != 1 || res.Stations[0].EuropeanCode != "ES1745A" {
				t.Fatalf("search %q failed: err=%v res=%+v", q, err, res)
			}
		}
	})

	t.Run("exact municipality match avoids RIVAS-VACIAMADRID when querying Madrid", func(t *testing.T) {
		res, err := client.Stations(context.Background(), StationFilterOptions{Municipality: "Madrid"})
		if err != nil || res.Count != 2 {
			t.Fatalf("got err=%v count=%d want 2", err, res.Count)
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

	t.Run("leading-zero national code resolves station", func(t *testing.T) {
		st, err := client.ResolveStation(context.Background(), "1022001")
		if err != nil || st.EuropeanCode != "ES1672A" || st.NationalCode != "01022001" {
			t.Fatalf("unexpected station: err=%v st=%+v", err, st)
		}
	})
}

func TestReadingsStationDetailAndH03M04M05M06M08M09(t *testing.T) {
	var lastCQL atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("srsName") != "EPSG:4326" {
			t.Errorf("expected srsName=EPSG:4326, got %q", q.Get("srsName"))
		}
		cql := q.Get("CQL_FILTER")
		if cql != "" {
			lastCQL.Store(cql)
		}
		w.Header().Set("Content-Type", "application/json;charset=UTF-8")
		switch q.Get("typeNames") {
		case LayerStations:
			_, _ = w.Write([]byte(sampleStationsGeoJSON))
		case "evaluacionambiental:ca_vestacion_lecturas_horarias_NO2":
			switch {
			case cql == "cod_estacion_dem='ES2100A'":
				_, _ = w.Write([]byte(sampleES2100ANO2GeoJSON))
			case strings.Contains(cql, "ES0126A"):
				_, _ = w.Write([]byte(sampleMadridNO2GeoJSON))
			case cql == "cod_estacion_dem='ES2200A'":
				_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-8.41,43.11]},"properties":{"cod_nacional":15059005,"cod_estacion_dem":"ES2200A","nombre":"VILAGUDIN","magnitud":"NO2","fecha":"2026/12/17 15:00:00","dato":6.2,"situacion":0,"leyenda":"<=50 ug/m3","fecha_date":"2026-12-17T15:00:00Z"}}],"totalFeatures":1112,"numberMatched":1112,"numberReturned":1}`))
			default:
				_, _ = w.Write([]byte(sampleNO2ReadingsGeoJSON))
			}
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
		if res.TotalAvailable == nil || *res.TotalAvailable != 541749 || res.Count != 2 {
			t.Fatalf("unexpected counts: total=%v count=%d", res.TotalAvailable, res.Count)
		}
		r0 := res.Readings[0]
		if r0.NationalCode != "01022001" || r0.Value == nil || *r0.Value != 0 {
			t.Fatalf("unexpected r0: %+v", r0)
		}
		if r0.MeasuredAtUTC != "2026-12-17T14:00:00Z" || r0.MeasuredAtLocal != "2026-12-17T15:00:00+01:00" {
			t.Fatalf("unexpected Peninsula timestamps: utc=%q local=%q", r0.MeasuredAtUTC, r0.MeasuredAtLocal)
		}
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

	t.Run("M04: direct bounded lookup for uncatalogued exact code ES2200A succeeds; free text never sent to CQL", func(t *testing.T) {
		res, err := client.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Station: "ES2200A", Limit: 1})
		if err != nil {
			t.Fatalf("M04 direct fallback failed: %v", err)
		}
		if res.Count != 1 || res.Readings[0].EuropeanCode != "ES2200A" || res.Station != nil {
			t.Fatalf("unexpected M04 result: %+v", res)
		}
		if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "ca_red_estaciones") {
			t.Fatalf("expected uncatalogued warning, got %v", res.Warnings)
		}
		// Free text missing from catalog must return NotFoundError without issuing a CQL query.
		lastCQL.Store("UNCHANGED")
		_, err = client.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Station: "NonexistentFreeText", Limit: 1})
		var nf *NotFoundError
		if !errors.As(err, &nf) {
			t.Fatalf("expected NotFoundError for free text, got %T: %v", err, err)
		}
		if got, _ := lastCQL.Load().(string); got != "UNCHANGED" {
			t.Fatalf("free text unexpectedly sent CQL_FILTER %q", got)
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

	t.Run("StationDetail returns station plus available hourly pollutants", func(t *testing.T) {
		detail, err := client.StationDetail(context.Background(), "ES2100A")
		if err != nil {
			t.Fatalf("StationDetail failed: %v", err)
		}
		if detail.Station.EuropeanCode != "ES2100A" || len(detail.LatestReadings) != 2 {
			t.Fatalf("unexpected detail: %+v", detail)
		}
		if detail.CatalogRetrievedAt == "" || !strings.Contains(detail.MetadataNote, "ordered NO2, O3, PM10, PM2.5, SO2") {
			t.Fatalf("expected honest L10 metadata on detail: %+v", detail)
		}
	})
}

func TestH03MismatchedStationPollutantAndContradictoryIDsRejected(t *testing.T) {
	cases := []struct {
		name        string
		readingJSON string
		wantSubstr  string
	}{
		{
			name:        "wrong station returned on filtered query",
			readingJSON: `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.7,40.4]},"properties":{"cod_nacional":51001001,"cod_estacion_dem":"ES2100A","nombre":"PUERTO","magnitud":"NO2","fecha":"2026/12/17 14:00:00","dato":10,"fecha_date":"2026-12-17T14:00:00Z"}}],"numberReturned":1}`,
			wantSubstr:  "unexpected station ES2100A",
		},
		{
			name:        "wrong pollutant returned on NO2 layer",
			readingJSON: `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.73,40.39]},"properties":{"cod_nacional":28079018,"cod_estacion_dem":"ES0126A","nombre":"FAROLILLO","magnitud":"SO2","fecha":"2026/12/17 14:00:00","dato":10,"fecha_date":"2026-12-17T14:00:00Z"}}],"numberReturned":1}`,
			wantSubstr:  "mismatched pollutant",
		},
		{
			name:        "contradictory EU and national code vs catalog",
			readingJSON: `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.73,40.39]},"properties":{"cod_nacional":38001001,"cod_estacion_dem":"ES0126A","nombre":"FAROLILLO","magnitud":"NO2","fecha":"2026/12/17 14:00:00","dato":10,"fecha_date":"2026-12-17T14:00:00Z"}}],"numberReturned":1}`,
			wantSubstr:  "conflicting station identifiers",
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Query().Get("typeNames") == LayerStations {
					_, _ = w.Write([]byte(sampleStationsGeoJSON))
					return
				}
				_, _ = w.Write([]byte(tt.readingJSON))
			}))
			defer srv.Close()

			client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
			_, err := client.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Station: "ES0126A", Limit: 1})
			var upErr *UpstreamError
			if !errors.As(err, &upErr) || !strings.Contains(upErr.Message, tt.wantSubstr) {
				t.Fatalf("expected UpstreamError containing %q, got %T: %v", tt.wantSubstr, err, err)
			}
		})
	}
}

func TestH04AndM05GeometryValidationAndCoordinateConflict(t *testing.T) {
	t.Run("station with geometry:null is allowed but excluded from nearest (never 0,0)", func(t *testing.T) {
		body := `{"type":"FeatureCollection","features":[
			{"type":"Feature","geometry":null,"properties":{"cod_nacional":"28079018","cod_europeo":"ES0126A","nombre":"NO GEOM","municipio":"MADRID"}},
			{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.77444444,40.51805559]},"properties":{"cod_nacional":"28079058","cod_europeo":"ES1945A","nombre":"EL PARDO","municipio":"MADRID"}}
		],"numberMatched":2,"numberReturned":2}`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		defer srv.Close()
		client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
		res, err := client.NearestStations(context.Background(), NearestOptions{Lat: 0, Lon: 0, Limit: 5})
		if err != nil {
			t.Fatalf("NearestStations failed: %v", err)
		}
		if res.Count != 1 || res.Stations[0].EuropeanCode != "ES1945A" {
			t.Fatalf("null-geometry station was not excluded from nearest: %+v", res.Stations)
		}
	})

	t.Run("malformed geometry (null coords, 1-element, non-Point, out-of-range) rejected as UpstreamError", func(t *testing.T) {
		badGeoms := []string{
			`{"type":"Point","coordinates":[null,null]}`,
			`{"type":"Point","coordinates":[-3.7]}`,
			`{"type":"LineString","coordinates":[[-3.7,40.4],[-3.8,40.5]]}`,
			`{"type":"Point","coordinates":[500,-120]}`,
		}
		for _, g := range badGeoms {
			body := fmt.Sprintf(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":%s,"properties":{"cod_nacional":"28079018","cod_europeo":"ES0126A","nombre":"BAD","municipio":"MADRID"}}],"numberReturned":1}`, g)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
			_, err := client.Stations(context.Background(), StationFilterOptions{})
			srv.Close()
			var upErr *UpstreamError
			if !errors.As(err, &upErr) {
				t.Fatalf("geom %s: expected UpstreamError, got %T: %v", g, err, err)
			}
		}
	})

	t.Run("M05: coordinate divergence >500m emits explicit warning", func(t *testing.T) {
		cat := `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-0.376485,39.470719]},"properties":{"cod_nacional":"46250050","cod_europeo":"ES2095A","nombre":"VALENCIA","municipio":"VALENCIA"}}],"numberMatched":1,"numberReturned":1}`
		rdg := `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-0.376470,39.448330]},"properties":{"cod_nacional":46250050,"cod_estacion_dem":"ES2095A","latitud_g":39.470719,"longitud_g":-0.376485,"nombre":"VALENCIA","magnitud":"NO2","fecha":"2026/12/17 14:00:00","dato":15,"fecha_date":"2026-12-17T14:00:00Z"}}],"numberMatched":1,"numberReturned":1}`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("typeNames") == LayerStations {
				_, _ = w.Write([]byte(cat))
				return
			}
			_, _ = w.Write([]byte(rdg))
		}))
		defer srv.Close()
		client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
		res, err := client.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Station: "ES2095A", Limit: 1})
		if err != nil {
			t.Fatalf("Readings failed: %v", err)
		}
		if len(res.Warnings) == 0 || !strings.Contains(strings.Join(res.Warnings, " "), "2.49 km") {
			t.Fatalf("expected ~2.49 km coordinate conflict warning, got %v", res.Warnings)
		}
		if res.Readings[0].AttributeLatitude == nil || res.Readings[0].AttributeLongitude == nil {
			t.Fatalf("expected AttributeLatitude/AttributeLongitude populated on divergence: %+v", res.Readings[0])
		}
	})
}

func TestM01M02M03StrictGeoJSONPaginationAndCatalogConflicts(t *testing.T) {
	t.Run("M01: missing/null features, null feature elem, null properties, duplicate keys rejected", func(t *testing.T) {
		badPayloads := []string{
			`{"type":"FeatureCollection"}`,
			`{"type":"FeatureCollection","features":null}`,
			`{"type":"FeatureCollection","features":[null]}`,
			`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.7,40.4]},"properties":null}]}`,
			`{"type":"FeatureCollection","features":[],"features":[]}`,
		}
		for _, body := range badPayloads {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
			_, err := client.Stations(context.Background(), StationFilterOptions{})
			srv.Close()
			var upErr *UpstreamError
			if !errors.As(err, &upErr) {
				t.Fatalf("body %s: expected UpstreamError, got %T: %v", body, err, err)
			}
		}
	})

	t.Run("M02: catalog pagination collects all pages and never caches partial catalog", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("startIndex") == "1" {
				_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.77,40.51]},"properties":{"cod_nacional":"28079058","cod_europeo":"ES1945A","nombre":"EL PARDO","municipio":"MADRID"}}],"numberMatched":2,"numberReturned":1}`))
				return
			}
			_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.73,40.39]},"properties":{"cod_nacional":"28079018","cod_europeo":"ES0126A","nombre":"FAROLILLO","municipio":"MADRID"}}],"numberMatched":2,"numberReturned":1}`))
		}))
		defer srv.Close()
		client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
		res, err := client.Stations(context.Background(), StationFilterOptions{})
		if err != nil || res.Count != 2 {
			t.Fatalf("expected 2 paginated stations, got err=%v res=%+v", err, res)
		}
	})

	t.Run("M02: numberReturned mismatch rejected; unknown total omitted; local limit enforced", func(t *testing.T) {
		srvMismatch := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[],"numberReturned":5}`))
		}))
		c1 := NewClient(WithBaseURL(srvMismatch.URL), WithRetryDelay(0))
		_, err := c1.Stations(context.Background(), StationFilterOptions{})
		srvMismatch.Close()
		var upErr *UpstreamError
		if !errors.As(err, &upErr) {
			t.Fatalf("expected UpstreamError for numberReturned mismatch, got %T: %v", err, err)
		}

		srvUnknown := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("typeNames") == LayerStations {
				_, _ = w.Write([]byte(sampleStationsGeoJSON))
				return
			}
			// Return 2 rows with unknown total even when count=1 requested.
			_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[
				{"type":"Feature","geometry":{"type":"Point","coordinates":[-2.61,42.51]},"properties":{"cod_nacional":1022001,"cod_estacion_dem":"ES1672A","nombre":"EL CIEGO","magnitud":"NO2","fecha":"2026/12/17 14:00:00","dato":5,"fecha_date":"2026-12-17T14:00:00Z"}},
				{"type":"Feature","geometry":{"type":"Point","coordinates":[-15.44,27.89]},"properties":{"cod_nacional":35002001,"cod_estacion_dem":"ES1745A","nombre":"AGUIMES","magnitud":"NO2","fecha":"2026/12/17 13:00:00","dato":6,"fecha_date":"2026-12-17T13:00:00Z"}}
			],"totalFeatures":"unknown","numberMatched":"unknown","numberReturned":2}`))
		}))
		defer srvUnknown.Close()
		c2 := NewClient(WithBaseURL(srvUnknown.URL), WithRetryDelay(0))
		res, err := c2.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Limit: 1})
		if err != nil {
			t.Fatalf("Readings failed: %v", err)
		}
		if res.TotalAvailable != nil {
			t.Fatalf("expected nil TotalAvailable for unknown total, got %v", *res.TotalAvailable)
		}
		if res.Count != 1 || len(res.Readings) != 1 {
			t.Fatalf("expected local limit 1 enforced, got count=%d", res.Count)
		}
	})

	t.Run("M03: corrupt or conflicting catalog IDs return UpstreamError, never ValidationError", func(t *testing.T) {
		badCatalogs := []string{
			`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.7,40.4]},"properties":{"cod_nacional":"28079018","cod_europeo":"ES BAD CODE","nombre":"BAD","municipio":"MADRID"}}],"numberReturned":1}`,
			`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.7,40.4]},"properties":{"cod_nacional":"ABC123","cod_europeo":"ES0126A","nombre":"BAD","municipio":"MADRID"}}],"numberReturned":1}`,
			`{"type":"FeatureCollection","features":[
				{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.7,40.4]},"properties":{"cod_nacional":"01022001","cod_europeo":"ES0001A","nombre":"A","municipio":"M"}},
				{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.7,40.4]},"properties":{"cod_nacional":"01022001","cod_europeo":"ES0002A","nombre":"B","municipio":"M"}}
			],"numberReturned":2}`,
		}
		for _, body := range badCatalogs {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
			_, err := client.Stations(context.Background(), StationFilterOptions{})
			srv.Close()
			var upErr *UpstreamError
			if !errors.As(err, &upErr) {
				t.Fatalf("expected UpstreamError for corrupt catalog, got %T: %v", err, err)
			}
		}
	})
}

func TestM06BatchedMunicipalityAndNationalOnlyStations(t *testing.T) {
	// Build 55 EU stations + 1 national-only station all in municipality "SAN TEST".
	var featParts []string
	for i := 1; i <= 55; i++ {
		featParts = append(featParts, fmt.Sprintf(`{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.7,40.4]},"properties":{"cod_nacional":"2800%04d","cod_europeo":"ES%04dA","nombre":"ST %d","municipio":"SAN TEST"}}`, i, i, i))
	}
	featParts = append(featParts, `{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.7,40.4]},"properties":{"cod_nacional":"28009999","cod_europeo":"","nombre":"NAT ONLY","municipio":"SAN TEST"}}`)
	catBody := fmt.Sprintf(`{"type":"FeatureCollection","features":[%s],"numberMatched":56,"numberReturned":56}`, strings.Join(featParts, ","))

	var batchCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("typeNames") == LayerStations {
			_, _ = w.Write([]byte(catBody))
			return
		}
		batchCount.Add(1)
		cql := q.Get("CQL_FILTER")
		switch {
		case strings.Contains(cql, "ES0001A"):
			_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.7,40.4]},"properties":{"cod_nacional":28000001,"cod_estacion_dem":"ES0001A","nombre":"ST 1","magnitud":"NO2","fecha":"2026/12/17 13:00:00","dato":10,"fecha_date":"2026-12-17T13:00:00Z"}}],"numberMatched":10,"numberReturned":1}`))
		case strings.Contains(cql, "ES0055A"):
			_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.7,40.4]},"properties":{"cod_nacional":28000055,"cod_estacion_dem":"ES0055A","nombre":"ST 55","magnitud":"NO2","fecha":"2026/12/17 15:00:00","dato":25,"fecha_date":"2026-12-17T15:00:00Z"}}],"numberMatched":5,"numberReturned":1}`))
		case strings.Contains(cql, "cod_nacional=28009999"):
			_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.7,40.4]},"properties":{"cod_nacional":28009999,"cod_estacion_dem":"","nombre":"NAT ONLY","magnitud":"NO2","fecha":"2026/12/17 14:00:00","dato":18,"fecha_date":"2026-12-17T14:00:00Z"}}],"numberMatched":3,"numberReturned":1}`))
		default:
			_, _ = w.Write([]byte(emptyGeoJSON))
		}
	}))
	defer srv.Close()

	client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
	res, err := client.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Municipality: "SAN TEST", Limit: 2})
	if err != nil {
		t.Fatalf("batched Readings failed: %v", err)
	}
	// Expect 3 batches: 50 EU + 5 EU + 1 national-only.
	if batchCount.Load() != 3 {
		t.Fatalf("expected 3 WFS batches (50 EU + 5 EU + 1 nat-only), got %d", batchCount.Load())
	}
	if res.Count != 2 || res.Readings[0].EuropeanCode != "ES0055A" || res.Readings[1].NationalCode != "28009999" {
		t.Fatalf("expected merged newest-first [ES0055A, 28009999], got %+v", res.Readings)
	}
	if res.TotalAvailable == nil || *res.TotalAvailable != 18 {
		t.Fatalf("expected summed TotalAvailable=18, got %v", res.TotalAvailable)
	}
}

func TestM07UnroundedHaversineRanking(t *testing.T) {
	// Live audit coordinates: from (40.421662, -3.707769),
	// ES1422A (40.419167, -3.703333) is ~0.4669 km vs ES0115A (40.424167, -3.712222) ~0.4687 km.
	// Both round to 0.47 km, yet ES1422A is strictly closer!
	lat1, lon1 := 40.424167, -3.712222
	lat2, lon2 := 40.419167, -3.703333
	stations := []Station{
		{EuropeanCode: "ES0115A", NationalCode: "28079004", Name: "PLAZA DE ESPAÑA", Latitude: &lat1, Longitude: &lon1},
		{EuropeanCode: "ES1422A", NationalCode: "28079035", Name: "PLAZA DEL CARMEN", Latitude: &lat2, Longitude: &lon2},
	}
	_, nearest := FindNearestStations(stations, NearestOptions{Lat: 40.421662, Lon: -3.707769, Limit: 1})
	if len(nearest) != 1 || nearest[0].EuropeanCode != "ES1422A" {
		t.Fatalf("M07 regression: expected ES1422A (0.4669 km), got %+v", nearest)
	}
}

func TestM08StrictTimestampOffsetsAndFractions(t *testing.T) {
	tests := []struct {
		name      string
		fechaDate string
		fecha     string
		loc       *time.Location
		wantUTC   string
		wantLocal string
		wantErr   bool
	}{
		{
			name:      "explicit Z with matching fecha",
			fechaDate: "2026-12-17T14:00:00Z",
			fecha:     "2026/12/17 14:00:00",
			loc:       locMadrid,
			wantUTC:   "2026-12-17T14:00:00Z",
			wantLocal: "2026-12-17T15:00:00+01:00",
		},
		{
			name:      "explicit Z with empty fecha",
			fechaDate: "2026-12-17T14:00:00Z",
			fecha:     "",
			loc:       locCanary,
			wantUTC:   "2026-12-17T14:00:00Z",
			wantLocal: "2026-12-17T14:00:00Z",
		},
		{
			name:      "explicit positive offset with matching UTC fecha",
			fechaDate: "2026-12-17T15:00:00+01:00",
			fecha:     "2026/12/17 14:00:00",
			loc:       locMadrid,
			wantUTC:   "2026-12-17T14:00:00Z",
			wantLocal: "2026-12-17T15:00:00+01:00",
		},
		{
			name:      "explicit negative offset with empty fecha",
			fechaDate: "2026-12-17T09:00:00-05:00",
			fecha:     "",
			loc:       locMadrid,
			wantUTC:   "2026-12-17T14:00:00Z",
			wantLocal: "2026-12-17T15:00:00+01:00",
		},
		{
			name:      "fractional seconds preserved",
			fechaDate: "2026-12-17T14:00:00.789Z",
			fecha:     "2026/12/17 14:00:00",
			loc:       locMadrid,
			wantUTC:   "2026-12-17T14:00:00.789Z",
			wantLocal: "2026-12-17T15:00:00.789+01:00",
		},
		{
			name:      "nil location omits local timestamp instead of defaulting to Madrid",
			fechaDate: "2026-12-17T14:00:00Z",
			fecha:     "2026/12/17 14:00:00",
			loc:       nil,
			wantUTC:   "2026-12-17T14:00:00Z",
			wantLocal: "",
		},
		{
			name:      "offset-less fecha_date rejected instead of assuming UTC",
			fechaDate: "2026-12-17T17:00:00",
			fecha:     "2026/12/17 17:00:00",
			loc:       locMadrid,
			wantErr:   true,
		},
		{
			name:      "empty fecha_date with only fecha rejected instead of assuming UTC",
			fechaDate: "",
			fecha:     "2026/12/17 14:00:00",
			loc:       locMadrid,
			wantErr:   true,
		},
		{
			name:      "invalid RFC3339 offset hour +24:00 rejected",
			fechaDate: "2026-12-17T14:00:00+24:00",
			fecha:     "2026/12/17 14:00:00",
			loc:       locMadrid,
			wantErr:   true,
		},
		{
			name:      "invalid RFC3339 offset minute +02:60 rejected",
			fechaDate: "2026-12-17T14:00:00+02:60",
			fecha:     "2026/12/17 14:00:00",
			loc:       locMadrid,
			wantErr:   true,
		},
		{
			name:      "mismatched fecha vs fecha_date rejected",
			fechaDate: "2026-12-17T14:00:00Z",
			fecha:     "2026/12/17 15:00:00",
			loc:       locMadrid,
			wantErr:   true,
		},
		{
			name:      "unparseable fecha alongside valid fecha_date rejected",
			fechaDate: "2026-12-17T14:00:00Z",
			fecha:     "not-a-date",
			loc:       locMadrid,
			wantErr:   true,
		},
		{
			name:      "both timestamps unreadable rejected",
			fechaDate: "not-a-date",
			fecha:     "also-bad",
			loc:       locMadrid,
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, utc, local, err := parseReadingTimestampStrict(tt.fechaDate, tt.fecha, tt.loc)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got utc=%q local=%q", utc, local)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if utc != tt.wantUTC || local != tt.wantLocal {
				t.Fatalf("got utc=%q local=%q, want utc=%q local=%q", utc, local, tt.wantUTC, tt.wantLocal)
			}
		})
	}

	t.Run("Readings rejects offset-less and missing fecha_date rows as UpstreamError", func(t *testing.T) {
		badPayloads := []string{
			`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.73,40.39]},"properties":{"cod_nacional":28079018,"cod_estacion_dem":"ES0126A","nombre":"FAROLILLO","magnitud":"NO2","fecha":"2026/12/17 14:00:00","dato":10,"fecha_date":"2026-12-17T14:00:00"}}],"numberReturned":1}`,
			`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.73,40.39]},"properties":{"cod_nacional":28079018,"cod_estacion_dem":"ES0126A","nombre":"FAROLILLO","magnitud":"NO2","fecha":"2026/12/17 14:00:00","dato":10,"fecha_date":""}}],"numberReturned":1}`,
			`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.73,40.39]},"properties":{"cod_nacional":28079018,"cod_estacion_dem":"ES0126A","nombre":"FAROLILLO","magnitud":"NO2","fecha":"2026/12/17 15:00:00","dato":10,"fecha_date":"2026-12-17T14:00:00Z"}}],"numberReturned":1}`,
		}
		for _, payload := range badPayloads {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Query().Get("typeNames") == LayerStations {
					_, _ = w.Write([]byte(sampleStationsGeoJSON))
					return
				}
				_, _ = w.Write([]byte(payload))
			}))
			client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
			_, err := client.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Station: "ES0126A", Limit: 1})
			srv.Close()
			var upErr *UpstreamError
			if !errors.As(err, &upErr) {
				t.Fatalf("expected UpstreamError for payload %s, got %T: %v", payload, err, err)
			}
		}
	})
}

func TestFreshnessNullDatoNegativeConcentrationAndINETimezone(t *testing.T) {
	t.Run("freshness age_hours, stale flag, and warnings in Readings and StationDetail", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Query().Get("typeNames") {
			case LayerStations:
				_, _ = w.Write([]byte(sampleStationsGeoJSON))
			case "evaluacionambiental:ca_vestacion_lecturas_horarias_NO2":
				_, _ = w.Write([]byte(sampleES2100ANO2GeoJSON)) // 2026-12-17T14:00:00Z
			case "evaluacionambiental:ca_vestacion_lecturas_horarias_PM25":
				_, _ = w.Write([]byte(samplePM25ReadingsGeoJSON)) // 2026-12-17T15:00:00Z
			default:
				_, _ = w.Write([]byte(emptyGeoJSON))
			}
		}))
		defer srv.Close()

		// Fresh clock: 2026-12-17T16:30:00Z (NO2 is 2.5h old, PM2.5 is 1.5h old -> neither stale).
		freshNow := time.Date(2026, 12, 17, 16, 30, 0, 0, time.UTC)
		freshClient := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0), WithNowFunc(func() time.Time { return freshNow }))
		resFresh, err := freshClient.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Station: "ES2100A", Limit: 1})
		if err != nil {
			t.Fatalf("fresh Readings failed: %v", err)
		}
		if resFresh.Readings[0].Stale || resFresh.Readings[0].AgeHours == nil || *resFresh.Readings[0].AgeHours != 2.5 {
			t.Fatalf("expected fresh 2.5h reading, got stale=%v age=%v", resFresh.Readings[0].Stale, resFresh.Readings[0].AgeHours)
		}
		if len(resFresh.Warnings) != 0 {
			t.Fatalf("expected no stale warning for fresh reading, got %v", resFresh.Warnings)
		}

		// Boundary clock: 2026-12-17T20:00:00Z (NO2 is exactly 6.0h old -> not stale).
		boundaryNow := time.Date(2026, 12, 17, 20, 0, 0, 0, time.UTC)
		boundaryClient := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0), WithNowFunc(func() time.Time { return boundaryNow }))
		resBoundary, err := boundaryClient.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Station: "ES2100A", Limit: 1})
		if err != nil {
			t.Fatalf("boundary Readings failed: %v", err)
		}
		if resBoundary.Readings[0].Stale || resBoundary.Readings[0].AgeHours == nil || *resBoundary.Readings[0].AgeHours != 6.0 {
			t.Fatalf("expected non-stale 6.0h reading, got stale=%v age=%v", resBoundary.Readings[0].Stale, resBoundary.Readings[0].AgeHours)
		}

		// Stale clock: 2026-12-17T20:30:00Z (NO2 is 6.5h old -> stale; PM2.5 is 5.5h old -> fresh).
		staleNow := time.Date(2026, 12, 17, 20, 30, 0, 0, time.UTC)
		staleClient := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0), WithNowFunc(func() time.Time { return staleNow }))
		resStale, err := staleClient.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Station: "ES2100A", Limit: 1})
		if err != nil {
			t.Fatalf("stale Readings failed: %v", err)
		}
		if !resStale.Readings[0].Stale || resStale.Readings[0].AgeHours == nil || *resStale.Readings[0].AgeHours != 6.5 {
			t.Fatalf("expected stale 6.5h reading, got stale=%v age=%v", resStale.Readings[0].Stale, resStale.Readings[0].AgeHours)
		}
		if len(resStale.Warnings) == 0 || !strings.Contains(strings.ToLower(strings.Join(resStale.Warnings, " ")), "stale") {
			t.Fatalf("expected stale warning in Readings, got %v", resStale.Warnings)
		}

		detail, err := staleClient.StationDetail(context.Background(), "ES2100A")
		if err != nil {
			t.Fatalf("stale StationDetail failed: %v", err)
		}
		if len(detail.Warnings) == 0 || !strings.Contains(strings.Join(detail.Warnings, " "), "NO2") {
			t.Fatalf("expected stale warning mentioning NO2 in StationDetail, got %v", detail.Warnings)
		}
	})

	t.Run("null dato omits wfs_legend and wfs_situation_code with warning", func(t *testing.T) {
		payload := `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.73,40.39]},"properties":{"cod_nacional":28079018,"cod_estacion_dem":"ES0126A","nombre":"FAROLILLO","magnitud":"NO2","fecha":"2026/12/17 14:00:00","dato":null,"situacion":0,"leyenda":"bueno","fecha_date":"2026-12-17T14:00:00Z"}}],"numberReturned":1}`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("typeNames") == LayerStations {
				_, _ = w.Write([]byte(sampleStationsGeoJSON))
				return
			}
			_, _ = w.Write([]byte(payload))
		}))
		defer srv.Close()

		now := time.Date(2026, 12, 17, 15, 0, 0, 0, time.UTC)
		client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0), WithNowFunc(func() time.Time { return now }))
		res, err := client.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Station: "ES0126A", Limit: 1})
		if err != nil {
			t.Fatalf("Readings with null dato failed: %v", err)
		}
		if res.Count != 1 {
			t.Fatalf("expected 1 reading, got %d", res.Count)
		}
		r0 := res.Readings[0]
		if r0.Value != nil || r0.WFSLegend != "" || r0.WFSSituationCode != nil {
			t.Fatalf("expected null value with omitted wfs_legend and wfs_situation_code, got %+v", r0)
		}
		rawJSON, _ := json.Marshal(r0)
		if strings.Contains(string(rawJSON), "wfs_legend") || strings.Contains(string(rawJSON), "wfs_situation_code") || strings.Contains(string(rawJSON), "bueno") {
			t.Fatalf("wfs_legend/wfs_situation_code leaked for null dato: %s", string(rawJSON))
		}
		if len(res.Warnings) == 0 {
			t.Fatalf("expected warning explaining omitted upstream legend/situation for null dato")
		}
	})

	t.Run("negative concentrations discarded with warning or rejected when all rows invalid", func(t *testing.T) {
		allNeg := `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.73,40.39]},"properties":{"cod_nacional":28079018,"cod_estacion_dem":"ES0126A","nombre":"FAROLILLO","magnitud":"NO2","fecha":"2026/12/17 14:00:00","dato":-5.2,"situacion":0,"leyenda":"<=50 ug/m3","fecha_date":"2026-12-17T14:00:00Z"}}],"numberReturned":1}`
		mixed := `{"type":"FeatureCollection","features":[
			{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.73,40.39]},"properties":{"cod_nacional":28079018,"cod_estacion_dem":"ES0126A","nombre":"FAROLILLO","magnitud":"NO2","fecha":"2026/12/17 14:00:00","dato":-999,"situacion":0,"leyenda":"<=50 ug/m3","fecha_date":"2026-12-17T14:00:00Z"}},
			{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.73,40.39]},"properties":{"cod_nacional":28079018,"cod_estacion_dem":"ES0126A","nombre":"FAROLILLO","magnitud":"NO2","fecha":"2026/12/17 13:00:00","dato":12.4,"situacion":0,"leyenda":"<=50 ug/m3","fecha_date":"2026-12-17T13:00:00Z"}}
		],"numberReturned":2}`

		now := time.Date(2026, 12, 17, 15, 0, 0, 0, time.UTC)

		srvAllNeg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("typeNames") == LayerStations {
				_, _ = w.Write([]byte(sampleStationsGeoJSON))
				return
			}
			_, _ = w.Write([]byte(allNeg))
		}))
		_, err := NewClient(WithBaseURL(srvAllNeg.URL), WithRetryDelay(0), WithNowFunc(func() time.Time { return now })).Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Station: "ES0126A", Limit: 1})
		srvAllNeg.Close()
		var upErr *UpstreamError
		if !errors.As(err, &upErr) {
			t.Fatalf("expected UpstreamError when all readings have negative dato, got %T: %v", err, err)
		}

		srvMixed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("typeNames") == LayerStations {
				_, _ = w.Write([]byte(sampleStationsGeoJSON))
				return
			}
			_, _ = w.Write([]byte(mixed))
		}))
		defer srvMixed.Close()
		res, err := NewClient(WithBaseURL(srvMixed.URL), WithRetryDelay(0), WithNowFunc(func() time.Time { return now })).Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Station: "ES0126A", Limit: 5})
		if err != nil {
			t.Fatalf("mixed Readings failed: %v", err)
		}
		if res.Count != 1 || res.Readings[0].Value == nil || *res.Readings[0].Value != 12.4 {
			t.Fatalf("expected only valid 12.4 reading after discarding negative row, got %+v", res.Readings)
		}
		if len(res.Warnings) == 0 || !strings.Contains(strings.ToLower(strings.Join(res.Warnings, " ")), "negative") {
			t.Fatalf("expected warning about discarded negative concentration, got %v", res.Warnings)
		}
	})

	t.Run("unrecognized or missing INE cod_nacional prefix omits timezone instead of defaulting to Madrid", func(t *testing.T) {
		if LocationForTimezone("") != nil || LocationForTimezone("Invalid/Zone") != nil {
			t.Fatalf("LocationForTimezone must return nil for unknown/empty timezone")
		}
		cat := `{"type":"FeatureCollection","features":[
			{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.7,40.4]},"properties":{"cod_nacional":"99001001","cod_europeo":"ES9001A","nombre":"UNKNOWN PROV","municipio":"TEST"}},
			{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.7,40.4]},"properties":{"cod_nacional":"","cod_europeo":"ES9002A","nombre":"NO NAT CODE","municipio":"TEST"}}
		],"numberMatched":2,"numberReturned":2}`
		rdg := `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.7,40.4]},"properties":{"cod_nacional":99001001,"cod_estacion_dem":"ES9001A","nombre":"UNKNOWN PROV","magnitud":"NO2","fecha":"2026/12/17 14:00:00","dato":8.0,"situacion":0,"leyenda":"<=50 ug/m3","fecha_date":"2026-12-17T14:00:00Z"}}],"numberMatched":1,"numberReturned":1}`

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("typeNames") == LayerStations {
				_, _ = w.Write([]byte(cat))
				return
			}
			_, _ = w.Write([]byte(rdg))
		}))
		defer srv.Close()

		now := time.Date(2026, 12, 17, 15, 0, 0, 0, time.UTC)
		client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0), WithNowFunc(func() time.Time { return now }))

		stList, err := client.Stations(context.Background(), StationFilterOptions{})
		if err != nil {
			t.Fatalf("Stations failed: %v", err)
		}
		for _, st := range stList.Stations {
			if st.Timezone != "" {
				t.Fatalf("expected empty timezone for %s (cod_nacional=%q), got %q", st.EuropeanCode, st.NationalCode, st.Timezone)
			}
		}
		rawSt, _ := json.Marshal(stList.Stations[0])
		if strings.Contains(string(rawSt), `"timezone"`) {
			t.Fatalf("expected timezone omitted from JSON when unknown: %s", string(rawSt))
		}
		if len(stList.Warnings) == 0 {
			t.Fatalf("expected warning on Stations when timezone cannot be resolved")
		}

		rdgRes, err := client.Readings(context.Background(), ReadingsOptions{Pollutant: "NO2", Station: "ES9001A", Limit: 1})
		if err != nil {
			t.Fatalf("Readings failed: %v", err)
		}
		r0 := rdgRes.Readings[0]
		if r0.Timezone != "" || r0.MeasuredAtLocal != "" || r0.MeasuredAtUTC != "2026-12-17T14:00:00Z" {
			t.Fatalf("expected omitted timezone/measured_at_local and preserved UTC, got %+v", r0)
		}
		if len(rdgRes.Warnings) == 0 || !strings.Contains(strings.ToLower(strings.Join(rdgRes.Warnings, " ")), "timezone") {
			t.Fatalf("expected timezone warning on Readings, got %v", rdgRes.Warnings)
		}
	})
}

func TestM09StationDetailPrioritizesRateLimitAndCancelsSiblings(t *testing.T) {
	var no2Hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("typeNames") {
		case LayerStations:
			_, _ = w.Write([]byte(sampleStationsGeoJSON))
		case "evaluacionambiental:ca_vestacion_lecturas_horarias_NO2":
			no2Hits.Add(1)
			time.Sleep(40 * time.Millisecond)
			w.WriteHeader(http.StatusBadGateway)
		case "evaluacionambiental:ca_vestacion_lecturas_horarias_O3":
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			_, _ = w.Write([]byte(emptyGeoJSON))
		}
	}))
	defer srv.Close()

	client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(200*time.Millisecond))
	_, err := client.StationDetail(context.Background(), "ES2100A")
	var upErr *UpstreamError
	if !errors.As(err, &upErr) || !upErr.Blocked || upErr.StatusCode != http.StatusTooManyRequests || upErr.RetryAfter != "60" {
		t.Fatalf("M09 regression: expected prioritized 429 UpstreamError with Retry-After=60, got %#v", err)
	}
	if no2Hits.Load() > 1 {
		t.Fatalf("M09 regression: sibling NO2 retried (%d hits) after O3 returned 429", no2Hits.Load())
	}
}

func TestM12ExactDecimalRangeAndIntegralParsing(t *testing.T) {
	badDecimals := []struct {
		raw          string
		min, max     int64
		exclusiveMin bool
	}{
		{"90.0000000000000000001", -90, 90, false},
		{"-90.0000000000000000001", -90, 90, false},
		{"180.00000000000000000001", -180, 180, false},
		{"20050.00000000000000000001", 0, 20050, true},
		{"1e-9999", -90, 90, false},
		{"0", 0, 20050, true},
		{"0x10", -90, 90, false},
		{"1_0", -90, 90, false},
	}
	for _, tc := range badDecimals {
		if v, err := ParseExactDecimalInRange(tc.raw, tc.min, tc.max, tc.exclusiveMin); err == nil {
			t.Fatalf("expected error for %q in [%d,%d], got %v", tc.raw, tc.min, tc.max, v)
		}
	}
	if v, err := ParseExactDecimalInRange("-3.7038", -180, 180, false); err != nil || v != -3.7038 {
		t.Fatalf("valid decimal failed: v=%v err=%v", v, err)
	}

	// L05 exact integral JSON numbers.
	for _, raw := range []string{"2", "2.0", "2e0", "20e-1"} {
		n, err := ParseExactJSONInt64([]byte(raw))
		if err != nil || n != 2 {
			t.Fatalf("ParseExactJSONInt64(%q) = (%d, %v), want (2, nil)", raw, n, err)
		}
	}
	for _, raw := range []string{"2.5", "01", "1e9999", "true", `"2"`} {
		if n, err := ParseExactJSONInt64([]byte(raw)); err == nil {
			t.Fatalf("ParseExactJSONInt64(%q) expected error, got %d", raw, n)
		}
	}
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
		if err != nil || res.Count != 2 || res.Stations[0].EuropeanCode != "ES0126A" {
			t.Fatalf("unexpected NearestStations result: err=%v res=%+v", err, res)
		}
	})

	t.Run("radius filter", func(t *testing.T) {
		r := 5.0
		res, err := client.NearestStations(context.Background(), NearestOptions{Lat: 40.4168, Lon: -3.7038, RadiusKM: &r, Limit: 10})
		if err != nil || res.Count != 1 || res.TotalWithinRadius != 1 {
			t.Fatalf("expected 1 station within 5km, got err=%v count=%d total=%d", err, res.Count, res.TotalWithinRadius)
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

func TestHTTPClientHardeningAndL02(t *testing.T) {
	t.Run("403 and 429 fail immediately at headers with zero retries and sanitize bloated Retry-After (L02)", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.Header().Set("Retry-After", strings.Repeat("X", 4096))
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		defer srv.Close()
		client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
		_, err := client.Stations(context.Background(), StationFilterOptions{})
		var upErr *UpstreamError
		if !errors.As(err, &upErr) || !upErr.Blocked || upErr.RetryAfter != "" || hits.Load() != 1 {
			t.Fatalf("expected blocked error with sanitized empty RetryAfter and 1 hit, got hits=%d err=%#v", hits.Load(), err)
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
		if err != nil || hits.Load() != 2 || res.Count != 7 {
			t.Fatalf("hits=%d err=%v res=%+v", hits.Load(), err, res)
		}
	})

	t.Run("L02: huge XML ExceptionReport with 600 nodes is bounded in diagnostic length", func(t *testing.T) {
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><ows:ExceptionReport version="2.0.0"><ows:Exception>`)
		for i := 0; i < 600; i++ {
			b.WriteString(`<ows:ExceptionText>Illegal property name repeated diagnostic line number </ows:ExceptionText>`)
		}
		b.WriteString(`</ows:Exception></ows:ExceptionReport>`)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(b.String()))
		}))
		defer srv.Close()
		client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
		_, err := client.Stations(context.Background(), StationFilterOptions{})
		var upErr *UpstreamError
		if !errors.As(err, &upErr) {
			t.Fatalf("expected UpstreamError, got %T: %v", err, err)
		}
		if len(upErr.Message) > 512 {
			t.Fatalf("L02 regression: XML exception message was too large (%d bytes)", len(upErr.Message))
		}
	})

	t.Run("cross-origin and malformed redirects blocked without leaking URL", func(t *testing.T) {
		for _, loc := range []string{"https://evil.example.test/secret-token", "http://[::1:bad/secret-token"} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", loc)
				w.WriteHeader(http.StatusFound)
			}))
			client := NewClient(WithBaseURL(srv.URL), WithRetryDelay(0))
			_, err := client.Stations(context.Background(), StationFilterOptions{})
			srv.Close()
			if err == nil || strings.Contains(err.Error(), "secret-token") {
				t.Fatalf("redirect %q error leaked or missed: %v", loc, err)
			}
		}
	})

	t.Run("invalid UTF-8 and response cap enforced", func(t *testing.T) {
		srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte{0xff, 0xfe, '{', '}'})
		}))
		_, err := NewClient(WithBaseURL(srv1.URL), WithRetryDelay(0)).Stations(context.Background(), StationFilterOptions{})
		srv1.Close()
		if err == nil || !strings.Contains(err.Error(), "UTF-8") {
			t.Fatalf("expected UTF-8 error, got %v", err)
		}

		srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat(" ", 256)))
		}))
		_, err = NewClient(WithBaseURL(srv2.URL), WithRetryDelay(0), withMaxResponseBytes(64)).Stations(context.Background(), StationFilterOptions{})
		srv2.Close()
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
		t.Logf("live %s: total_available=%v latest=%s station=%s value=%v %s",
			p, fmtIntPtr(res.TotalAvailable), res.Readings[0].MeasuredAtUTC, res.Readings[0].EuropeanCode,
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

func fmtIntPtr(v *int) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprintf("%d", *v)
}
