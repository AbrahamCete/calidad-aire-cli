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

	t.Run("initialize, tools/list, and all 5 read-only tools", func(t *testing.T) {
		resps := runSession(t, client, []string{
			initReq,
			`{"jsonrpc":"2.0","id":2,"method":"ping","params":{"_meta":{"progressToken":"tok-1"}}}`,
			`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{}}`,
			`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"aire_list_pollutants","arguments":{}}}`,
			`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"aire_list_stations","arguments":{"municipio":"Madrid","limit":5}}}`,
			`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"aire_station_detail","arguments":{"station":"ES0126A"}}}`,
			`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"aire_latest_readings","arguments":{"pollutant":"NO2","station":"ES0126A","limit":3}}}`,
			`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"aire_nearest_stations","arguments":{"lat":40.4168,"lon":-3.7038,"radius_km":20,"limit":2}}}`,
		}, defaultServeOptions())

		if len(resps) != 8 {
			t.Fatalf("expected 8 responses, got %d", len(resps))
		}
		byID := map[string]rawRPCResp{}
		for _, r := range resps {
			byID[string(r.ID)] = r
		}
		// Verify serverInfo.
		if !strings.Contains(string(byID["1"].Result), `"calidad-aire-cli"`) {
			t.Fatalf("unexpected initialize result: %s", string(byID["1"].Result))
		}
		// Verify 5 tools and read-only annotations.
		var listRes struct {
			Tools []toolDefinition `json:"tools"`
		}
		if err := json.Unmarshal(byID["3"].Result, &listRes); err != nil {
			t.Fatalf("unmarshal tools/list: %v", err)
		}
		if len(listRes.Tools) != 5 {
			t.Fatalf("expected 5 tools, got %d", len(listRes.Tools))
		}
		for _, td := range listRes.Tools {
			if !td.Annotations.ReadOnlyHint || td.Annotations.DestructiveHint || !td.Annotations.IdempotentHint || !td.Annotations.OpenWorldHint {
				t.Fatalf("tool %s has unexpected annotations: %+v", td.Name, td.Annotations)
			}
		}
		// Verify all 5 tool calls succeeded without isError.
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

	t.Run("strict validation and protocol hardening", func(t *testing.T) {
		resps := runSession(t, client, []string{
			// Uninitialized tools/list rejected.
			`{"jsonrpc":"2.0","id":0,"method":"tools/list"}`,
			initReq,
			// Duplicate initialize rejected.
			`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"c","version":"1"}}}`,
			// Duplicate key in params rejected.
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"aire_list_pollutants","arguments":{},"name":"aire_list_pollutants"}}`,
			// Duplicate key in extension field rejected.
			`{"jsonrpc":"2.0","id":4,"method":"ping","ext":{"a":1,"a":2}}`,
			// Invalid _meta.progressToken rejected.
			`{"jsonrpc":"2.0","id":5,"method":"ping","params":{"_meta":{"progressToken":{}}}}`,
			// Fractional integer limit rejected.
			`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"aire_list_stations","arguments":{"limit":2.5}}}`,
			// String coordinate rejected.
			`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"aire_nearest_stations","arguments":{"lat":"40.4","lon":-3.7}}}`,
			// Invalid pollutant enum rejected.
			`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"aire_latest_readings","arguments":{"pollutant":"CO"}}}`,
			// Non-RFC8259 whitespace (NBSP) rejected as parse error.
			"\u00a0" + `{"jsonrpc":"2.0","id":9,"method":"ping"}`,
			// Ambiguous station returns tool error isError=true.
			`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"aire_station_detail","arguments":{"station":"Madrid"}}}`,
		}, defaultServeOptions())

		byID := map[string]rawRPCResp{}
		var parseErrCount int
		for _, r := range resps {
			if string(r.ID) == "null" && r.Error != nil && r.Error.Code == -32700 {
				parseErrCount++
			}
			byID[string(r.ID)] = r
		}
		if byID["0"].Error == nil || byID["0"].Error.Code != -32600 {
			t.Fatalf("expected -32600 for uninitialized tools/list, got %+v", byID["0"])
		}
		if byID["2"].Error == nil || byID["2"].Error.Code != -32600 {
			t.Fatalf("expected -32600 for duplicate initialize, got %+v", byID["2"])
		}
		for _, id := range []string{"3", "5", "6", "7", "8"} {
			if byID[id].Error == nil || byID[id].Error.Code != -32602 {
				t.Fatalf("id %s expected -32602, got %+v", id, byID[id])
			}
		}
		if parseErrCount < 1 {
			t.Fatalf("expected -32700 parse error for NBSP whitespace, resps=%+v", resps)
		}
		var ambRes toolCallResult
		if err := json.Unmarshal(byID["10"].Result, &ambRes); err != nil || !ambRes.IsError || !strings.Contains(ambRes.Content[0].Text, "ambiguous_station") {
			t.Fatalf("expected ambiguous_station tool error, got %+v", byID["10"])
		}
	})
}

func TestMCPTimeoutCancelCollisionAndStalledStdout(t *testing.T) {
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
		// Send duplicate in-flight ID 77 while 77 is still active.
		_, _ = io.WriteString(pw, `{"jsonrpc":"2.0","id":77,"method":"ping"}`+"\n")
		// Cancel in-flight request 77.
		_, _ = io.WriteString(pw, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":77,"reason":"user canceled"}}`+"\n")
		_ = pw.Close()

		if err := <-done; err != nil {
			t.Fatalf("serveStdio error: %v", err)
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		// Expect initialize response + duplicate-id error response ONLY (canceled 77 suppressed!).
		if len(lines) != 2 {
			t.Fatalf("expected 2 responses (init + dup id error, canceled suppressed), got %d: %s", len(lines), out.String())
		}
		if !strings.Contains(lines[1], "duplicate in-flight request id") {
			t.Fatalf("expected duplicate in-flight error, got %s", lines[1])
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
