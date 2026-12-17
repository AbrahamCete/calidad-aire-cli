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
        "nombre": "FAROLILLO\u001b[31mRED\u001b[0m",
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

	t.Run("help topics and invalid topic", func(t *testing.T) {
		for _, topic := range []string{"stations", "station", "readings", "nearest", "pollutants", "mcp", "version"} {
			code, out, _ := run("help", topic)
			if code != ExitOK || !strings.Contains(out, "Usage:") {
				t.Fatalf("help %s failed: code=%d out=%q", topic, code, out)
			}
		}
		code, _, errOut := run("help", "nonexistent")
		if code != ExitUsage || !strings.Contains(errOut, "unknown help topic") {
			t.Fatalf("expected ExitUsage for unknown help topic, got code=%d err=%q", code, errOut)
		}
		code, _, _ = run("help", "--bad")
		if code != ExitUsage {
			t.Fatalf("expected ExitUsage for flag in help, got %d", code)
		}
	})

	t.Run("pollutants json and human", func(t *testing.T) {
		code, out, _ := run("pollutants")
		if code != ExitOK {
			t.Fatalf("pollutants failed: code=%d", code)
		}
		var res aire.PollutantsResult
		if err := json.Unmarshal([]byte(out), &res); err != nil || res.Count != 5 {
			t.Fatalf("unexpected pollutants json: err=%v out=%q", err, out)
		}
		code, out, _ = run("pollutants", "--human")
		if code != ExitOK || !strings.Contains(out, "PM2.5") || !strings.Contains(out, "NO2") {
			t.Fatalf("unexpected pollutants human: code=%d out=%q", code, out)
		}
	})

	t.Run("stations json, human ANSI sanitization, and empty flag rejection", func(t *testing.T) {
		code, out, _ := run("stations", "--municipio", "Madrid", "--limit", "5")
		if code != ExitOK {
			t.Fatalf("stations failed: code=%d", code)
		}
		var res aire.StationListResult
		if err := json.Unmarshal([]byte(out), &res); err != nil || res.Count != 2 {
			t.Fatalf("unexpected stations json: err=%v res=%+v", err, res)
		}

		code, out, _ = run("stations", "--human")
		if code != ExitOK {
			t.Fatalf("stations --human failed: code=%d", code)
		}
		if strings.Contains(out, "\x1b") {
			t.Fatalf("ANSI escape leaked in --human output: %q", out)
		}
		if !strings.Contains(out, "FAROLILLORED") {
			t.Fatalf("expected sanitized station name in human output: %q", out)
		}

		code, _, errOut := run("stations", "--search=")
		if code != ExitUsage || !strings.Contains(errOut, "--search must not be empty") {
			t.Fatalf("expected ExitUsage for empty --search=, got code=%d err=%q", code, errOut)
		}
	})

	t.Run("station detail, ambiguous, and not found", func(t *testing.T) {
		code, out, _ := run("station", "ES0126A")
		if code != ExitOK || !strings.Contains(out, `"ES0126A"`) || !strings.Contains(out, `"NO2"`) {
			t.Fatalf("station ES0126A failed: code=%d out=%q", code, out)
		}
		code, out, _ = run("station", "ES0126A", "--human")
		if code != ExitOK || strings.Contains(out, "\x1b") {
			t.Fatalf("station --human failed: code=%d out=%q", code, out)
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

	t.Run("readings requires pollutant and works in json and human", func(t *testing.T) {
		code, _, errOut := run("readings")
		if code != ExitUsage || !strings.Contains(errOut, "--pollutant is required") {
			t.Fatalf("expected ExitUsage when --pollutant missing, got code=%d err=%q", code, errOut)
		}
		code, out, _ := run("readings", "--pollutant", "NO2", "--limit", "5")
		if code != ExitOK || !strings.Contains(out, `"24.5"`) && !strings.Contains(out, `24.5`) {
			t.Fatalf("readings failed: code=%d out=%q", code, out)
		}
		code, out, _ = run("readings", "--pollutant", "NO2", "--human")
		if code != ExitOK || strings.Contains(out, "\x1b") || !strings.Contains(out, "24.50") {
			t.Fatalf("readings --human failed: code=%d out=%q", code, out)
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
		code, out, _ = run("nearest", "--lat", "40.4168", "--lon", "-3.7038", "--radius-km", "5", "--human")
		if code != ExitOK || strings.Contains(out, "\x1b") {
			t.Fatalf("nearest --human failed: code=%d out=%q", code, out)
		}
		code, _, errOut = run("nearest", "--lat", "40.4168")
		if code != ExitUsage || !strings.Contains(errOut, "--lat and --lon are required") {
			t.Fatalf("expected ExitUsage when --lon missing, got code=%d err=%q", code, errOut)
		}
		// Reject option-looking value after --lon.
		code, _, _ = run("nearest", "--lat", "40.4168", "--lon", "--limit", "2")
		if code != ExitUsage {
			t.Fatalf("expected ExitUsage for --lon --limit, got %d", code)
		}
	})

	t.Run("EffectiveHumanFlag respects -- and ParseBool", func(t *testing.T) {
		tests := []struct {
			args []string
			want bool
		}{
			{args: []string{"--human"}, want: true},
			{args: []string{"--human=true"}, want: true},
			{args: []string{"--human=false"}, want: false},
			{args: []string{"--human", "--human=0"}, want: false},
			{args: []string{"--", "--human"}, want: false},
		}
		for _, tt := range tests {
			if got := EffectiveHumanFlag(tt.args); got != tt.want {
				t.Fatalf("EffectiveHumanFlag(%v)=%v want %v", tt.args, got, tt.want)
			}
		}
	})

	t.Run("stdout write error propagates exit 1", func(t *testing.T) {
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
	})

	t.Run("mcp rejects args and runs handler when configured", func(t *testing.T) {
		var called bool
		var out, errBuf bytes.Buffer
		app := &App{
			Client: aire.NewClient(aire.WithBaseURL(srv.URL)),
			Stdin:  strings.NewReader(""),
			Stdout: &out,
			Stderr: &errBuf,
			RunMCP: func(ctx context.Context, c *aire.Client, in io.Reader, w io.Writer) error {
				called = true
				return nil
			},
		}
		if code := app.Run(context.Background(), []string{"mcp", "--bad"}); code != ExitUsage {
			t.Fatalf("expected ExitUsage for mcp with args, got %d", code)
		}
		if code := app.Run(context.Background(), []string{"mcp"}); code != ExitOK || !called {
			t.Fatalf("expected ExitOK and handler called, got code=%d called=%v", code, called)
		}
	})
}
