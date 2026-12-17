package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AbrahamCete/calidad-aire-cli/internal/aire"
)

const cliStationsFixture = `{
  "type": "FeatureCollection",
  "features": [
    {
      "type": "Feature",
      "geometry": {"type": "Point", "coordinates": [-3.73194444, 40.39472226]},
      "properties": {
        "cod_nacional": "28079018",
        "nombre": "FAROLILLO\u001b[31mRED\u001b[0m\u009b31mC1\u009b0m\u009d0;OSC\u009c\u202e",
        "cod_europeo": "ES0126A",
        "municipio": "MADRID",
        "gdb_geomattr_data": "[B@123456"
      }
    },
    {
      "type": "Feature",
      "geometry": {"type": "Point", "coordinates": [-3.77444444, 40.51805559]},
      "properties": {
        "cod_nacional": "28079058",
        "nombre": "EL PARDO",
        "cod_europeo": "ES1945A",
        "municipio": "MADRID",
        "gdb_geomattr_data": null
      }
    },
    {
      "type": "Feature",
      "geometry": {"type": "Point", "coordinates": [-15.445028, 27.89763902]},
      "properties": {
        "cod_nacional": "35002001",
        "nombre": "AGÜIMES",
        "cod_europeo": "ES1745A",
        "municipio": "AGÜIMES"
      }
    }
  ],
  "totalFeatures": 3,
  "numberMatched": 3,
  "numberReturned": 3
}`

const cliReadingsFixture = `{
  "type": "FeatureCollection",
  "features": [
    {
      "type": "Feature",
      "geometry": {"type": "Point", "coordinates": [-3.73194444, 40.39472226]},
      "properties": {
        "cod_nacional": 28079018,
        "cod_estacion_dem": "ES0126A",
        "nombre": "FAROLILLO\u001b[31mRED\u001b[0m",
        "magnitud": "NO2",
        "punto_muestreo": "28079018_8_8",
        "fecha": "2026/12/17 14:00:00",
        "dato": 24.5,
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

const cliEmptyFixture = `{"type":"FeatureCollection","features":[],"totalFeatures":0,"numberMatched":0,"numberReturned":0}`

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("typeNames") {
		case aire.LayerStations:
			_, _ = w.Write([]byte(cliStationsFixture))
		case "evaluacionambiental:ca_vestacion_lecturas_horarias_NO2":
			_, _ = w.Write([]byte(cliReadingsFixture))
		default:
			_, _ = w.Write([]byte(cliEmptyFixture))
		}
	}))
}

func TestCLICommands(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()

	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		app := &App{
			Version: "v1.0.0-test",
			Client:  aire.NewClient(aire.WithBaseURL(srv.URL), aire.WithRetryDelay(0)),
			Stdin:   strings.NewReader(""),
			Stdout:  &out,
			Stderr:  &errBuf,
		}
		code := app.Run(context.Background(), args)
		return code, out.String(), errBuf.String()
	}

	t.Run("version json and human", func(t *testing.T) {
		code, out, _ := run("version")
		if code != ExitOK || !strings.Contains(out, `"calidad-aire-cli"`) || !strings.Contains(out, `"v1.0.0-test"`) {
			t.Fatalf("unexpected version json: code=%d out=%q", code, out)
		}
		code, out, _ = run("version", "--human")
		if code != ExitOK || !strings.Contains(out, "calidad-aire-cli v1.0.0-test") {
			t.Fatalf("unexpected version human: code=%d out=%q", code, out)
		}
	})

	t.Run("help topics including help help (L11)", func(t *testing.T) {
		for _, topic := range []string{"stations", "station", "readings", "nearest", "pollutants", "mcp", "version", "help"} {
			code, out, _ := run("help", topic)
			if code != ExitOK || !strings.Contains(out, "Usage:") {
				t.Fatalf("help %s failed: code=%d out=%q", topic, code, out)
			}
		}
		code, _, errOut := run("help", "nonexistent")
		if code != ExitUsage || !strings.Contains(errOut, "unknown help topic") {
			t.Fatalf("expected ExitUsage for unknown help topic, got code=%d err=%q", code, errOut)
		}
	})

	t.Run("L04: C1 CSI/OSC payloads consumed in human output and display controls escaped in stdout JSON", func(t *testing.T) {
		code, out, _ := run("stations", "--human")
		if code != ExitOK {
			t.Fatalf("stations --human failed: code=%d", code)
		}
		if strings.Contains(out, "\x1b") || strings.Contains(out, "\u009b") || strings.Contains(out, "\u009d") || strings.Contains(out, "\u202e") {
			t.Fatalf("control chars leaked in --human output: %q", out)
		}
		if strings.Contains(out, "31m") || strings.Contains(out, "0;OSC") {
			t.Fatalf("L04 regression: C1 CSI/OSC payload debris visible in --human output: %q", out)
		}
		if !strings.Contains(out, "FAROLILLOREDC1") {
			t.Fatalf("expected sanitized FAROLILLOREDC1 in human output: %q", out)
		}

		// Successful JSON stdout must escape C1 and BiDi controls while decoding identically.
		code, jsonOut, _ := run("stations")
		if code != ExitOK {
			t.Fatalf("stations json failed: code=%d", code)
		}
		if strings.Contains(jsonOut, "\u009b") || strings.Contains(jsonOut, "\u202e") {
			t.Fatalf("L04 regression: literal C1/BiDi emitted in stdout JSON: %q", jsonOut)
		}
		if !strings.Contains(jsonOut, `\u009b`) || !strings.Contains(jsonOut, `\u202e`) {
			t.Fatalf("expected escaped C1/BiDi in stdout JSON: %q", jsonOut)
		}
		var parsed aire.StationListResult
		if err := json.Unmarshal([]byte(jsonOut), &parsed); err != nil || parsed.Count != 3 {
			t.Fatalf("escaped stdout JSON failed to parse: err=%v", err)
		}
	})

	t.Run("L03: repeated flags cannot hide an earlier empty or whitespace value", func(t *testing.T) {
		cases := [][]string{
			{"stations", "--search=", "--search=A"},
			{"stations", "--ccaa", " ", "--ccaa", "Madrid"},
			{"readings", "--pollutant=", "--pollutant=NO2"},
		}
		for _, args := range cases {
			code, _, errOut := run(args...)
			if code != ExitUsage || !strings.Contains(errOut, "must not be empty") {
				t.Fatalf("L03 regression for %v: got code=%d err=%q", args, code, errOut)
			}
		}
	})

	t.Run("M12 & L11: strict base-10 limit and exact decimal bounds rejected before network", func(t *testing.T) {
		for _, badArgs := range [][]string{
			{"stations", "--limit", "010"},
			{"stations", "--limit", "0x10"},
			{"nearest", "--lat", "90.0000000000000000001", "--lon", "0"},
			{"nearest", "--lat", "40.4", "--lon", "180.00000000000000000001"},
			{"nearest", "--lat", "40.4", "--lon", "-3.7", "--radius-km", "20050.00000000000000000001"},
			{"nearest", "--lat", "1e-9999", "--lon", "0"},
		} {
			code, _, _ := run(badArgs...)
			if code != ExitUsage {
				t.Fatalf("expected ExitUsage for %v, got %d", badArgs, code)
			}
		}
	})

	t.Run("station detail, ambiguous, and not found", func(t *testing.T) {
		code, out, _ := run("station", "ES0126A")
		if code != ExitOK || !strings.Contains(out, `"ES0126A"`) || !strings.Contains(out, `"NO2"`) {
			t.Fatalf("station ES0126A failed: code=%d out=%q", code, out)
		}
		code, _, errOut := run("station", "Madrid")
		if code != ExitNotFound || !strings.Contains(errOut, "ambiguous_station") {
			t.Fatalf("expected ExitNotFound ambiguous_station, got code=%d err=%q", code, errOut)
		}
		code, _, errOut = run("station", "ES9999Z")
		if code != ExitNotFound || !strings.Contains(errOut, "not_found") {
			t.Fatalf("expected ExitNotFound not_found, got code=%d err=%q", code, errOut)
		}
	})

	t.Run("nearest accepts negative longitude and requires both lat and lon", func(t *testing.T) {
		code, out, errOut := run("nearest", "--lat", "40.4168", "--lon", "-3.7038", "--limit", "2")
		if code != ExitOK {
			t.Fatalf("nearest failed: code=%d err=%q", code, errOut)
		}
		var res aire.NearestStationsResult
		if err := json.Unmarshal([]byte(out), &res); err != nil || res.Count != 2 || res.Stations[0].EuropeanCode != "ES0126A" {
			t.Fatalf("unexpected nearest result: err=%v out=%q", err, out)
		}
		code, _, errOut = run("nearest", "--lat", "40.4168")
		if code != ExitUsage || !strings.Contains(errOut, "--lat and --lon are required") {
			t.Fatalf("expected ExitUsage when --lon missing, got code=%d err=%q", code, errOut)
		}
	})

	t.Run("stdout write error propagates exit 1 and mcp rejects args", func(t *testing.T) {
		var errBuf bytes.Buffer
		app := &App{
			Version: "v1.0.0",
			Client:  aire.NewClient(aire.WithBaseURL(srv.URL), aire.WithRetryDelay(0)),
			Stdout:  errWriter{},
			Stderr:  &errBuf,
		}
		if code := app.Run(context.Background(), []string{"pollutants"}); code != ExitUpstream {
			t.Fatalf("expected ExitUpstream on stdout write failure, got %d", code)
		}

		var called bool
		var out bytes.Buffer
		app2 := &App{
			Client: aire.NewClient(aire.WithBaseURL(srv.URL)),
			Stdin:  strings.NewReader(""),
			Stdout: &out,
			Stderr: &errBuf,
			RunMCP: func(ctx context.Context, c *aire.Client, in io.Reader, w io.Writer) error {
				called = true
				return nil
			},
		}
		if code := app2.Run(context.Background(), []string{"mcp", "--bad"}); code != ExitUsage {
			t.Fatalf("expected ExitUsage for mcp with args, got %d", code)
		}
		if code := app2.Run(context.Background(), []string{"mcp"}); code != ExitOK || !called {
			t.Fatalf("expected ExitOK and handler called, got code=%d called=%v", code, called)
		}
	})

	t.Run("human output renders stale warnings, null dato dashes, and unknown timezone dash/warning", func(t *testing.T) {
		customSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Query().Get("typeNames") {
			case aire.LayerStations:
				_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.73,40.39]},"properties":{"cod_nacional":"99001001","cod_europeo":"ES9001A","nombre":"UNKNOWN TZ","municipio":"TEST"}}],"totalFeatures":1,"numberMatched":1,"numberReturned":1}`))
			case "evaluacionambiental:ca_vestacion_lecturas_horarias_NO2":
				_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.73,40.39]},"properties":{"cod_nacional":99001001,"cod_estacion_dem":"ES9001A","nombre":"UNKNOWN TZ","magnitud":"NO2","fecha":"2026/12/17 06:00:00","dato":null,"situacion":0,"leyenda":"bueno","fecha_date":"2026-12-17T06:00:00Z"}}],"totalFeatures":1,"numberMatched":1,"numberReturned":1}`))
			default:
				_, _ = w.Write([]byte(cliEmptyFixture))
			}
		}))
		defer customSrv.Close()

		fixedNow := time.Date(2026, 12, 17, 15, 0, 0, 0, time.UTC)
		runCustom := func(args ...string) (int, string, string) {
			var out, errBuf bytes.Buffer
			app := &App{
				Version: "v0.1.1-test",
				Client: aire.NewClient(
					aire.WithBaseURL(customSrv.URL),
					aire.WithRetryDelay(0),
					aire.WithNowFunc(func() time.Time { return fixedNow }),
				),
				Stdout: &out,
				Stderr: &errBuf,
			}
			return app.Run(context.Background(), args), out.String(), errBuf.String()
		}

		code, stOut, _ := runCustom("stations", "--human")
		if code != ExitOK || !strings.Contains(stOut, "Warning:") || !strings.Contains(stOut, "timezone omitted") {
			t.Fatalf("expected stations --human timezone warning, got code=%d out=%q", code, stOut)
		}

		code, rdgOut, _ := runCustom("readings", "--pollutant", "NO2", "--station", "ES9001A", "--human")
		if code != ExitOK {
			t.Fatalf("readings --human failed: code=%d", code)
		}
		if strings.Contains(rdgOut, "bueno") {
			t.Fatalf("null dato must not render upstream legend 'bueno': %q", rdgOut)
		}
		if !strings.Contains(rdgOut, "2026-12-17T06:00:00Z") || !strings.Contains(strings.ToLower(rdgOut), "stale") {
			t.Fatalf("expected UTC fallback timestamp and stale warning in human readings output: %q", rdgOut)
		}

		code, detOut, _ := runCustom("station", "ES9001A", "--human")
		if code != ExitOK {
			t.Fatalf("station --human failed: code=%d", code)
		}
		if !strings.Contains(detOut, "Timezone: -") || !strings.Contains(detOut, "2026-12-17T06:00:00Z") {
			t.Fatalf("expected dash timezone and UTC display in station --human: %q", detOut)
		}
	})
}
