# calidad-aire-cli

Zero-dependency Go CLI and strictly read-only stdio MCP server for Spain's official **MITECO National Air Quality Network** (monitoring stations and latest published hourly `NO2`, `O3`, `PM10`, `PM2.5`, and `SO2` measurements via OGC GeoServer WFS 2.0.0 GeoJSON).

- **Keyless & read-only**: No API keys, accounts, cookies, local state, or background services. Uses only HTTP `GET` requests to `https://gis.miteco.gob.es/geoserver/evaluacionambiental/ows` with standard TLS verification.
- **Standalone Go binary**: `go.mod` has zero external Go dependencies (`CGO_ENABLED=0`), with embedded IANA timezone data (`time/tzdata`) for `Europe/Madrid` and `Atlantic/Canary`.
- **JSON-first data CLI + terminal-safe `--human` output**: Strips 7-bit ESC and 8-bit C1 CSI/OSC sequences, C0/C1 controls, and Unicode BiDi controls in `--human` mode, and escapes DEL/C1/BiDi/line-separator display controls on JSON stdout and stderr.
- **Hardened stdio MCP server (`calidad-aire mcp`)**: Five read-only tools (`readOnlyHint: true`, `destructiveHint: false`, `idempotentHint: true`, `openWorldHint: true`) with strict JSON-RPC 2.0 validation, bounded writer queue, finite EOF/SIGTERM shutdown, and CQL-injection-proof WFS filters.

## Install / Build

```bash
go install github.com/AbrahamCete/calidad-aire-cli/cmd/calidad-aire@latest
```

Or build from source:

```bash
CGO_ENABLED=0 go build -o calidad-aire ./cmd/calidad-aire
```

## CLI Usage

Output format by command:
- **JSON by default** (`--human` switches to tabular terminal output): `stations`, `station`, `readings`, `nearest`, `pollutants`, `version`.
- **Plain text**: bare `calidad-aire`, `-h`/`--help`, and `help [command]` (including `help help`).
- **JSON-RPC 2.0 over stdio**: `mcp`.

Integer limits (`--limit`) are parsed strictly in base 10 (no octal/hex prefixes such as `010` or `0x10`). Coordinates and `--radius-km` are validated as exact bounded decimals before `float64` conversion.

```bash
# List the 5 supported hourly pollutant layers
calidad-aire pollutants
calidad-aire pollutants --human

# List or filter Spain's MITECO monitoring stations
calidad-aire stations --limit 10
calidad-aire stations --ccaa Madrid --limit 20 --human
calidad-aire stations --municipio Madrid --limit 10
calidad-aire stations --search "Agüimes" --human

# Station details + latest published hourly readings across NO2, O3, PM10, PM2.5, SO2
calidad-aire station ES2100A
calidad-aire station Neda --human

# Latest published hourly readings for one pollutant (NO2, O3, PM10, PM25/PM2.5, SO2)
calidad-aire readings --pollutant NO2 --limit 5
calidad-aire readings --pollutant PM25 --municipio Madrid --limit 10 --human
calidad-aire readings --pollutant O3 --station ES2100A --limit 5
# Exact station codes absent from ca_red_estaciones fall back to a bounded direct WFS query
calidad-aire readings --pollutant NO2 --station ES2200A --limit 1

# Find nearest monitoring stations by WGS84 coordinates (full-precision Haversine ranking)
calidad-aire nearest --lat 40.4168 --lon -3.7038 --limit 3
calidad-aire nearest --lat 40.4168 --lon -3.7038 --radius-km 10 --human

# Run the read-only MCP server over stdio
calidad-aire mcp

# Version and help
calidad-aire version
calidad-aire help readings
calidad-aire help help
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

Closing stdin initiates a bounded shutdown drain (5 s total across in-flight workers and queued writes); unfinished calls may be canceled if they exceed the drain budget.

### Exposed Tools (all strictly read-only)

| Tool | Required arguments | Optional arguments | Description |
|---|---|---|---|
| `aire_list_stations` | — | `search`, `municipio`, `ccaa`, `limit` (`0` = all) | List/filter Spain's MITECO air quality stations (WGS84 / EPSG:4326) |
| `aire_station_detail` | `station` | — | Station metadata plus latest published hourly readings ordered by pollutant (NO2/O3/PM10/PM2.5/SO2) with `age_hours`/`stale` freshness indicators |
| `aire_latest_readings` | `pollutant` (`NO2`, `O3`, `PM10`, `PM25`, `SO2`) | `station`, `municipio`, `limit` (`1..500`) | Latest published hourly readings sorted newest first with `age_hours`/`stale` indicators (`station` and `municipio` are mutually exclusive; exact uncatalogued station codes fall back directly) |
| `aire_nearest_stations` | `lat`, `lon` | `radius_km`, `limit` (`1..100`) | Nearest stations by full-precision WGS84 Haversine distance |
| `aire_list_pollutants` | — | — | List the 5 supported MITECO WFS hourly pollutant layers |

## Exit Codes

| Code | Meaning |
|---|---|
| `0` | Success (including empty filter lists such as `stations --municipio nonexistent` or `nearest --radius-km 0.01`) |
| `1` | Upstream WFS error, HTTP 403/429 rate-limit, XML ExceptionReport, contradictory/malformed WFS response, network/timeout error, or stdout write/broken-pipe error |
| `2` | Invalid arguments, flags, pollutant code, out-of-range decimal coordinates/radius, non-base-10 limit, or invalid/empty `CALIDAD_AIRE_BASE_URL` |
| `3` | Failed entity resolution: station or municipality not found (`station`, `readings --station`, `readings --municipio`), or ambiguous station match (includes `candidates`) |

## Environment Variables

- `CALIDAD_AIRE_BASE_URL`: Optional loopback-only override for local testing. When present (even if empty or whitespace), it is strictly validated: accepts ASCII `localhost` (canonicalized to lowercase) or any loopback IP literal (`127.0.0.0/8`, `[::1]`, `[::ffff:127.0.0.1]`), disables `HTTP_PROXY`/`HTTPS_PROXY` on every hop, and requires loopback dial targets. Rejects remote hosts, credentials, queries, fragments, IPv6 zone IDs, and empty ports.
- `CALIDAD_AIRE_LIVE=1`: Enables opt-in live integration tests against `gis.miteco.gob.es` (`CALIDAD_AIRE_LIVE=1 go test -race -v -count=1 ./internal/aire`).

## Data Source, Normalization & Honest Scope

- **Official source**: MITECO GeoServer WFS 2.0.0 (`https://gis.miteco.gob.es/geoserver/evaluacionambiental/ows`), querying `evaluacionambiental:ca_red_estaciones` and `evaluacionambiental:ca_vestacion_lecturas_horarias_{NO2,O3,PM10,PM25,SO2}` with `outputFormat=application/json`, `srsName=EPSG:4326`, and `sortBy=fecha D`.
- **Standard TLS & documented WFS**: This CLI uses only the documented OGC WFS service over standard Go TLS verification (never `InsecureSkipVerify`). It does not call the separate undocumented `backend.ica.miteco.es` web endpoint (which failed certificate chain verification in local testing on 2026-12-17) and never fabricates official ICA index bands; it exposes raw upstream `wfs_legend` and `wfs_situation_code` fields honestly (and omits both with an explicit warning whenever `dato` is `null` so a missing reading is never paired with a positive legend).
- **Strict timestamp validation & reading freshness**: Every reading requires `fecha_date` with an explicit RFC 3339 timezone offset (`Z` or valid `±HH:MM` per RFC 3339 §5.6). Offset-less `fecha_date` values and missing/empty `fecha_date` rows are rejected as upstream errors instead of assuming UTC or falling back to offset-less `fecha`; when `fecha` is also present, it is cross-checked for consistency against `fecha_date`. Each reading includes `age_hours` and `stale` (`true` when older than 6 hours), and `station` / `readings` emit an explicit warning when returned latest readings are stale.
- **Data hygiene, INE timezone & coordinate provenance**: Binary Java byte-array artifacts from GeoServer (`gdb_geomattr_data: "[B@..."`) are scrubbed, numeric `cod_nacional` values in reading layers are zero-padded to 8 digits (`01022001`), and negative concentrations (`dato < 0`) are rejected as invalid upstream data (discarded with an explicit warning, or returning an upstream error if all rows are invalid). Province, CCAA, and IANA timezone (`Atlantic/Canary` for INE provinces `35` and `38`; `Europe/Madrid` for remaining valid INE provinces `01`–`52`) are derived strictly from the 2-digit INE province prefix of `cod_nacional`; if `cod_nacional` is missing or its prefix is unrecognized, `timezone` and `measured_at_local` are omitted with an explicit warning rather than defaulting to `Europe/Madrid`. Station coordinates come from `ca_red_estaciones` `shape` geometry; reading coordinates come from each reading's `shape` geometry (or `latitud_g`/`longitud_g` fallback) with explicit warnings emitted when geometry, attributes, or catalog coordinates diverge by more than 500 m.
- **Security**: Loopback override proxy isolation, strict 3-tuple same-origin redirect guard (without leaking redirect URLs), 16 MiB decompressed response cap, header-level 403/429 rejection with zero retries and sibling fan-out cancellation, bounded `Retry-After` sanitization, capped GeoServer XML `ExceptionReport` parsing, duplicate-key & schema validation on GeoJSON responses, and strict allowlist-validated `CQL_FILTER` generation.

## License

MIT — Copyright (c) 2026 AbrahamCete. See [LICENSE](LICENSE).
