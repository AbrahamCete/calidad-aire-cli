# calidad-aire-cli

Zero-dependency Go CLI and strictly read-only stdio MCP server for Spain's official **MITECO National Air Quality Network** (775 monitoring stations and live hourly `NO2`, `O3`, `PM10`, `PM2.5`, and `SO2` measurements via OGC GeoServer WFS 2.0.0 GeoJSON).

- **Keyless & read-only**: No API keys, accounts, cookies, local state, or background services. Uses only HTTP `GET` requests to `https://gis.miteco.gob.es/geoserver/evaluacionambiental/ows`.
- **Standalone Go binary**: `go.mod` has zero external Go dependencies (`CGO_ENABLED=0`), with embedded IANA timezone data (`time/tzdata`) for `Europe/Madrid` and `Atlantic/Canary`.
- **JSON-first CLI + terminal-safe `--human` output**: Strips ANSI CSI/OSC/ESC sequences, C0/C1 controls, and Unicode BiDi controls from human output.
- **Hardened stdio MCP server (`calidad-aire mcp`)**: Five read-only tools (`readOnlyHint: true`, `destructiveHint: false`, `idempotentHint: true`, `openWorldHint: true`) with strict JSON-RPC 2.0 validation, bounded writer queue, SIGTERM-safe shutdown, and CQL-injection-proof WFS filters.

## Install / Build

```bash
go install github.com/AbrahamCete/calidad-aire-cli/cmd/calidad-aire@latest
```

Or build from source:

```bash
CGO_ENABLED=0 go build -o calidad-aire ./cmd/calidad-aire
```

## CLI Usage

All commands output structured JSON by default. Pass `--human` for terminal-safe tabular output.

```bash
# List the 5 supported hourly pollutant layers
calidad-aire pollutants
calidad-aire pollutants --human

# List or filter Spain's 775 MITECO monitoring stations
calidad-aire stations --limit 10
calidad-aire stations --ccaa Madrid --limit 20 --human
calidad-aire stations --municipio Madrid --limit 10
calidad-aire stations --search "Agüimes" --human

# Station details + latest available hourly readings across NO2, O3, PM10, PM2.5, SO2
calidad-aire station ES2100A
calidad-aire station ES0126A --human

# Latest hourly readings for one pollutant (NO2, O3, PM10, PM25/PM2.5, SO2)
calidad-aire readings --pollutant NO2 --limit 5
calidad-aire readings --pollutant PM25 --municipio Madrid --limit 10 --human
calidad-aire readings --pollutant O3 --station ES2100A --limit 5

# Find nearest monitoring stations by WGS84 coordinates (Haversine distance)
calidad-aire nearest --lat 40.4168 --lon -3.7038 --limit 3
calidad-aire nearest --lat 40.4168 --lon -3.7038 --radius-km 10 --human

# Run the read-only MCP server over stdio
calidad-aire mcp

# Version and help
calidad-aire version
calidad-aire help readings
```

## MCP Server (`calidad-aire mcp`)

Configure your MCP host to spawn the binary over stdio:

```json
{
  "mcpServers": {
    "calidad-aire": {
      "command": "calidad-aire",
      "args": ["mcp"]
    }
  }
}
```

### Exposed Tools (all strictly read-only)

| Tool | Required arguments | Optional arguments | Description |
|---|---|---|---|
| `aire_list_stations` | — | `search`, `municipio`, `ccaa`, `limit` (`0` = all) | List/filter Spain's MITECO air quality stations (WGS84 / EPSG:4326) |
| `aire_station_detail` | `station` | — | Station metadata plus latest available hourly readings across NO2/O3/PM10/PM2.5/SO2 |
| `aire_latest_readings` | `pollutant` (`NO2`, `O3`, `PM10`, `PM25`, `SO2`) | `station`, `municipio`, `limit` (`1..500`) | Latest hourly readings sorted newest first (`station` and `municipio` are mutually exclusive) |
| `aire_nearest_stations` | `lat`, `lon` | `radius_km`, `limit` (`1..100`) | Nearest stations by WGS84 great-circle distance (Haversine) |
| `aire_list_pollutants` | — | — | List the 5 supported MITECO WFS hourly pollutant layers |

## Exit Codes

| Code | Meaning |
|---|---|
| `0` | Success |
| `1` | Upstream WFS error, HTTP 403/429 rate-limit, XML ExceptionReport, network/timeout error, malformed payload, or stdout write failure |
| `2` | Invalid arguments, flags, pollutant code, coordinates, or invalid `CALIDAD_AIRE_BASE_URL` |
| `3` | Station or municipality not found, or ambiguous station match (includes `candidates`) |

## Environment Variables

- `CALIDAD_AIRE_BASE_URL`: Optional loopback-only override for local testing (`localhost`, `127.0.0.1`, or `[::1]` only; rejects remote hosts, credentials, queries, fragments, zone IDs, and empty ports).
- `CALIDAD_AIRE_LIVE=1`: Enables opt-in live integration tests against `gis.miteco.gob.es` (`CALIDAD_AIRE_LIVE=1 go test -race -v -count=1 ./internal/aire`).

## Data Source, Normalization & Honest Scope

- **Official source**: MITECO GeoServer WFS 2.0.0 (`https://gis.miteco.gob.es/geoserver/evaluacionambiental/ows`), querying `evaluacionambiental:ca_red_estaciones` and `evaluacionambiental:ca_vestacion_lecturas_horarias_{NO2,O3,PM10,PM25,SO2}` with `outputFormat=application/json`, `srsName=EPSG:4326`, and `sortBy=fecha D`.
- **Why not `backend.ica.miteco.es`**: The separate ICA web backend uses an undocumented pseudo-SQL endpoint behind an FNMT CA certificate chain not trusted by standard Linux/macOS root stores. This tool never uses `InsecureSkipVerify` and never fabricates official ICA index bands; it exposes raw upstream `wfs_legend` and `wfs_situation_code` fields honestly.
- **Data hygiene**: Binary Java byte-array artifacts from GeoServer (`gdb_geomattr_data: "[B@..."`) are scrubbed. Numeric `cod_nacional` values in reading layers are zero-padded to 8 digits to match station records (`01022001`). Province, CCAA, and IANA timezone (`Atlantic/Canary` for INE provinces `35` and `38`; `Europe/Madrid` elsewhere) are deterministically derived from the official 2-digit INE province prefix of `cod_nacional`.
- **Security**: Strict 3-tuple same-origin redirect guard (without leaking redirect URLs), 16 MiB decompressed response cap, header-level 403/429 rejection with zero retries, bounded `Retry-After` on 503, GeoServer XML `ExceptionReport` parsing, and strict allowlist-validated `CQL_FILTER` generation.

## License

MIT — Copyright (c) 2026 AbrahamCete. See [LICENSE](LICENSE).
