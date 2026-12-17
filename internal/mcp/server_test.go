package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AbrahamCete/calidad-aire-cli/internal/aire"
)

const mcpStationsFixture = `{
  "type": "FeatureCollection",
  "features": [
    {
      "type": "Feature",
      "geometry": {"type": "Point", "coordinates": [-3.73194444, 40.39472226]},
      "properties": {
        "cod_nacional": "28079018",
        "nombre": "FAROLILLO",
        "cod_europeo": "ES0126A",
        "municipio": "MADRID",
        "gdb_geomattr_data": "[B@abc"
      }
    },
    {
      "type": "Feature",
      "geometry": {"type": "Point", "coordinates": [-3.77444444, 40.51805559]},
      "properties": {
        "cod_nacional": "28079058",
        "nombre": "EL PARDO",
        "cod_europeo": "ES1945A",
        "municipio": "MADRID"
      }
    }
  ],
  "totalFeatures": 2,
  "numberMatched": 2,
  "numberReturned": 2
}`

const mcpNO2Fixture = `{
  "type": "FeatureCollection",
  "features": [
    {
      "type": "Feature",
      "geometry": {"type": "Point", "coordinates": [-3.73194444, 40.39472226]},
      "properties": {
        "cod_nacional": 28079018,
        "cod_estacion_dem": "ES0126A",
        "nombre": "FAROLILLO",
        "magnitud": "NO2",
        "punto_muestreo": "28079018_8_8",
        "fecha": "2026/12/17 14:00:00",
        "dato": 31.2,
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

const mcpEmptyFixture = `{"type":"FeatureCollection","features":[],"totalFeatures":0,"numberMatched":0,"numberReturned":0}`

const initReq = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test-client","version":"1.0"}}}`

type rawRPCResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

func runSession(t *testing.T, client *aire.Client, lines []string, opts serveOptions) []rawRPCResp {
	t.Helper()
	input := strings.Join(lines, "\n") + "\n"
	var out bytes.Buffer
	if err := serveStdio(context.Background(), client, "v1.0.0-test", strings.NewReader(input), &out, opts); err != nil {
		t.Fatalf("serveStdio returned error: %v", err)
	}
	var resps []rawRPCResp
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var r rawRPCResp
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("invalid JSON-RPC response line %q: %v", line, err)
		}
		resps = append(resps, r)
	}
	return resps
}

func newMCPTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("typeNames") {
		case aire.LayerStations:
			_, _ = w.Write([]byte(mcpStationsFixture))
		case "evaluacionambiental:ca_vestacion_lecturas_horarias_NO2":
			_, _ = w.Write([]byte(mcpNO2Fixture))
		default:
			_, _ = w.Write([]byte(mcpEmptyFixture))
		}
	}))
}

func TestMCPHandshakeToolsAndCalls(t *testing.T) {
	srv := newMCPTestServer(t)
	defer srv.Close()
	client := aire.NewClient(aire.WithBaseURL(srv.URL), aire.WithRetryDelay(0))

	t.Run("initialize, tools/list, and all 5 read-only tools including L05 integral numbers", func(t *testing.T) {
		resps := runSession(t, client, []string{
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{"roots":{"listChanged":true},"sampling":{},"customExt":{"x":1}},"clientInfo":{"name":"test-client","version":"1.0"}}}`,
			`{"jsonrpc":"2.0","id":2,"method":"ping","params":{"_meta":{"progressToken":"tok-1"}}}`,
			`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{}}`,
			`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"aire_list_pollutants","arguments":{}}}`,
			`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"aire_list_stations","arguments":{"municipio":"Madrid","limit":2.0}}}`,
			`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"aire_station_detail","arguments":{"station":"ES0126A"}}}`,
			`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"aire_latest_readings","arguments":{"pollutant":"NO2","station":"ES0126A","limit":20e-1}}}`,
			`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"aire_nearest_stations","arguments":{"lat":40.4168,"lon":-3.7038,"radius_km":20,"limit":2e0}}}`,
		}, defaultServeOptions())

		if len(resps) != 8 {
			t.Fatalf("expected 8 responses, got %d", len(resps))
		}
		byID := map[string]rawRPCResp{}
		for _, r := range resps {
			byID[string(r.ID)] = r
		}
		var listRes struct {
			Tools []toolDefinition `json:"tools"`
		}
		if err := json.Unmarshal(byID["3"].Result, &listRes); err != nil || len(listRes.Tools) != 5 {
			t.Fatalf("unexpected tools/list: err=%v count=%d", err, len(listRes.Tools))
		}
		for _, td := range listRes.Tools {
			if !td.Annotations.ReadOnlyHint || td.Annotations.DestructiveHint || !td.Annotations.IdempotentHint || !td.Annotations.OpenWorldHint {
				t.Fatalf("tool %s has unexpected annotations: %+v", td.Name, td.Annotations)
			}
		}
		for _, id := range []string{"4", "5", "6", "7", "8"} {
			r := byID[id]
			if r.Error != nil {
				t.Fatalf("id %s returned RPC error: %+v", id, r.Error)
			}
			var tc toolCallResult
			if err := json.Unmarshal(r.Result, &tc); err != nil || tc.IsError || len(tc.Content) != 1 {
				t.Fatalf("id %s unexpected toolCallResult: err=%v tc=%+v", id, err, tc)
			}
		}
	})

	t.Run("M12, L06, L07, L08 protocol and numeric boundary hardening", func(t *testing.T) {
		resps := runSession(t, client, []string{
			// L07: Invalid known capability types rejected BEFORE initialize succeeds.
			`{"jsonrpc":"2.0","id":100,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{"roots":{"listChanged":"not_bool"}},"clientInfo":{"name":"c","version":"1"}}}`,
			`{"jsonrpc":"2.0","id":101,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{"sampling":"not_obj"},"clientInfo":{"name":"c","version":"1"}}}`,
			`{"jsonrpc":"2.0","id":102,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{"elicitation":true},"clientInfo":{"name":"c","version":"1"}}}`,
			initReq,
			// L06: Non-empty pagination cursor rejected with -32602.
			`{"jsonrpc":"2.0","id":20,"method":"tools/list","params":{"cursor":"unknown"}}`,
			// L08: Malformed no-ID notifications/cancelled extension MUST be silently discarded (NO -32600 reply!).
			`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":999},"ext":{"a":1,"a":2}}`,
			// M12: Boundary-rounding decimal tokens rejected before network I/O.
			`{"jsonrpc":"2.0","id":21,"method":"tools/call","params":{"name":"aire_nearest_stations","arguments":{"lat":90.0000000000000000001,"lon":0}}}`,
			`{"jsonrpc":"2.0","id":22,"method":"tools/call","params":{"name":"aire_nearest_stations","arguments":{"lat":40,"lon":180.00000000000000000001}}}`,
			`{"jsonrpc":"2.0","id":23,"method":"tools/call","params":{"name":"aire_nearest_stations","arguments":{"lat":40,"lon":-3,"radius_km":20050.00000000000000000001}}}`,
			`{"jsonrpc":"2.0","id":24,"method":"tools/call","params":{"name":"aire_nearest_stations","arguments":{"lat":1e-9999,"lon":0}}}`,
			// Fractional integer limit rejected.
			`{"jsonrpc":"2.0","id":25,"method":"tools/call","params":{"name":"aire_list_stations","arguments":{"limit":2.5}}}`,
			// Non-RFC8259 whitespace (NBSP) rejected as parse error.
			"\u00a0" + `{"jsonrpc":"2.0","id":26,"method":"ping"}`,
		}, defaultServeOptions())

		// Expect 11 responses (the malformed notification produces ZERO responses!).
		if len(resps) != 11 {
			t.Fatalf("L08/protocol regression: expected 11 responses (malformed notification suppressed), got %d: %+v", len(resps), resps)
		}
		byID := map[string]rawRPCResp{}
		for _, r := range resps {
			if string(r.ID) == "null" {
				if r.Error == nil || r.Error.Code != -32700 {
					t.Fatalf("unexpected null-id response (L08?): %+v", r)
				}
				continue
			}
			byID[string(r.ID)] = r
		}
		for _, id := range []string{"100", "101", "102", "20", "21", "22", "23", "24", "25"} {
			if byID[id].Error == nil || byID[id].Error.Code != -32602 {
				t.Fatalf("id %s expected -32602, got %+v", id, byID[id])
			}
		}
	})

	t.Run("freshness indicators and strict timestamp upstream_error over MCP", func(t *testing.T) {
		staleNow := time.Date(2026, 12, 17, 22, 0, 0, 0, time.UTC)
		staleClient := aire.NewClient(
			aire.WithBaseURL(srv.URL),
			aire.WithRetryDelay(0),
			aire.WithNowFunc(func() time.Time { return staleNow }),
		)
		resps := runSession(t, staleClient, []string{
			initReq,
			`{"jsonrpc":"2.0","id":31,"method":"tools/call","params":{"name":"aire_latest_readings","arguments":{"pollutant":"NO2","station":"ES0126A","limit":1}}}`,
		}, defaultServeOptions())
		if len(resps) != 2 {
			t.Fatalf("expected 2 responses, got %d", len(resps))
		}
		var tc toolCallResult
		if err := json.Unmarshal(resps[1].Result, &tc); err != nil || tc.IsError || len(tc.Content) != 1 {
			t.Fatalf("unexpected toolCallResult: err=%v tc=%+v", err, tc)
		}
		var res aire.ReadingsResult
		if err := json.Unmarshal([]byte(tc.Content[0].Text), &res); err != nil {
			t.Fatalf("failed to parse ReadingsResult from MCP text: %v", err)
		}
		if res.Count != 1 || !res.Readings[0].Stale || res.Readings[0].AgeHours == nil || *res.Readings[0].AgeHours != 8.0 {
			t.Fatalf("expected stale 8.0h reading over MCP, got %+v", res.Readings)
		}
		if len(res.Warnings) == 0 || !strings.Contains(strings.ToLower(strings.Join(res.Warnings, " ")), "stale") {
			t.Fatalf("expected stale warning over MCP, got %v", res.Warnings)
		}

		badTSSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("typeNames") == aire.LayerStations {
				_, _ = w.Write([]byte(mcpStationsFixture))
				return
			}
			_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[-3.73,40.39]},"properties":{"cod_nacional":28079018,"cod_estacion_dem":"ES0126A","nombre":"FAROLILLO","magnitud":"NO2","fecha":"2026/12/17 14:00:00","dato":31.2,"fecha_date":"2026-12-17T14:00:00"}}],"numberReturned":1}`))
		}))
		defer badTSSrv.Close()
		badClient := aire.NewClient(aire.WithBaseURL(badTSSrv.URL), aire.WithRetryDelay(0))
		badResps := runSession(t, badClient, []string{
			initReq,
			`{"jsonrpc":"2.0","id":32,"method":"tools/call","params":{"name":"aire_latest_readings","arguments":{"pollutant":"NO2","station":"ES0126A","limit":1}}}`,
		}, defaultServeOptions())
		var badTC toolCallResult
		if err := json.Unmarshal(badResps[1].Result, &badTC); err != nil || !badTC.IsError || !strings.Contains(badTC.Content[0].Text, `"upstream_error"`) {
			t.Fatalf("expected upstream_error for offset-less fecha_date over MCP, got %+v", badTC)
		}
	})
}

func TestMCPTimeoutCancelCollisionAndL09StalledEOFBudget(t *testing.T) {
	t.Run("deadline exceeded returns structured timeout tool error", func(t *testing.T) {
		slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(500 * time.Millisecond):
			case <-r.Context().Done():
			}
		}))
		defer slowSrv.Close()

		client := aire.NewClient(aire.WithBaseURL(slowSrv.URL), aire.WithRetryDelay(0))
		opts := serveOptions{toolTimeout: 60 * time.Millisecond, eofDrainTimeout: time.Second, writeShutdownTimeout: 100 * time.Millisecond}
		resps := runSession(t, client, []string{
			initReq,
			`{"jsonrpc":"2.0","id":42,"method":"tools/call","params":{"name":"aire_list_stations","arguments":{}}}`,
		}, opts)

		var foundTimeout bool
		for _, r := range resps {
			if string(r.ID) == "42" {
				var tc toolCallResult
				if err := json.Unmarshal(r.Result, &tc); err == nil && tc.IsError && strings.Contains(tc.Content[0].Text, `"timeout"`) {
					foundTimeout = true
				}
			}
		}
		if !foundTimeout {
			t.Fatalf("expected structured timeout tool error for id 42, got %+v", resps)
		}
	})

	t.Run("client cancellation suppresses response and duplicate in-flight ID is rejected", func(t *testing.T) {
		started := make(chan struct{}, 1)
		release := make(chan struct{})
		slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}))
		defer slowSrv.Close()
		defer close(release)

		pr, pw := io.Pipe()
		var out bytes.Buffer
		done := make(chan error, 1)
		client := aire.NewClient(aire.WithBaseURL(slowSrv.URL), aire.WithRetryDelay(0))
		go func() {
			done <- serveStdio(context.Background(), client, "v1", pr, &out, defaultServeOptions())
		}()

		_, _ = io.WriteString(pw, initReq+"\n")
		_, _ = io.WriteString(pw, `{"jsonrpc":"2.0","id":77,"method":"tools/call","params":{"name":"aire_list_stations","arguments":{}}}`+"\n")
		<-started
		_, _ = io.WriteString(pw, `{"jsonrpc":"2.0","id":77,"method":"ping"}`+"\n")
		_, _ = io.WriteString(pw, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":77,"reason":"user canceled"}}`+"\n")
		_ = pw.Close()

		if err := <-done; err != nil {
			t.Fatalf("serveStdio error: %v", err)
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if len(lines) != 2 || !strings.Contains(lines[1], "duplicate in-flight request id") {
			t.Fatalf("expected 2 responses (init + dup id error), got %d: %s", len(lines), out.String())
		}
	})

	t.Run("L09: normal EOF with stalled stdout terminates within bounded drain budget", func(t *testing.T) {
		blockWrite := make(chan struct{})
		defer close(blockWrite)
		stalled := stalledWriter{block: blockWrite}

		done := make(chan error, 1)
		go func() {
			opts := serveOptions{toolTimeout: time.Second, eofDrainTimeout: 80 * time.Millisecond, writeShutdownTimeout: 40 * time.Millisecond}
			done <- serveStdio(context.Background(), aire.NewClient(), "v1", strings.NewReader(initReq+"\n"), stalled, opts)
		}()

		select {
		case err := <-done:
			if err == nil {
				t.Fatal("expected bounded drain timeout error on stalled stdout EOF")
			}
		case <-time.After(time.Second):
			t.Fatal("L09 regression: serveStdio hung on stalled stdout after stdin EOF")
		}
	})

	t.Run("SIGTERM exits cleanly even on stalled stdout", func(t *testing.T) {
		blockWrite := make(chan struct{})
		defer close(blockWrite)
		stalled := stalledWriter{block: blockWrite}
		ctx, cancel := context.WithCancel(context.Background())
		pr, pw := io.Pipe()
		defer pw.Close()

		done := make(chan error, 1)
		go func() {
			opts := serveOptions{toolTimeout: time.Second, eofDrainTimeout: time.Second, writeShutdownTimeout: 50 * time.Millisecond}
			done <- serveStdio(ctx, aire.NewClient(), "v1", pr, stalled, opts)
		}()

		_, _ = io.WriteString(pw, initReq+"\n")
		time.Sleep(30 * time.Millisecond)
		cancel()

		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("serveStdio hung on stalled stdout after context cancellation")
		}
	})
}

type stalledWriter struct {
	block chan struct{}
}

func (s stalledWriter) Write(p []byte) (int, error) {
	<-s.block
	return len(p), nil
}
