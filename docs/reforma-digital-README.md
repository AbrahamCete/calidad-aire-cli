# calidad-aire-cli

[calidad-aire-cli](https://github.com/AbrahamCete/calidad-aire-cli), de AbrahamCete (MIT): consulta
en tiempo real de la red nacional de calidad del aire del MITECO en España (775 estaciones de
medición y lecturas horarias de `NO2`, `O3`, `PM10`, `PM2.5` y `SO2`) a partir del servicio oficial
OGC GeoServer WFS 2.0.0 (`gis.miteco.gob.es`), con salida JSON y códigos de salida estables. Incluye
listado y filtrado de estaciones por texto, municipio o comunidad autónoma (`stations`), detalle de
estación con sus últimas lecturas horarias disponibles (`station`), consulta de últimas lecturas
horarias por contaminante (`readings`), búsqueda de estaciones más cercanas por coordenadas WGS84
mediante distancia Haversine (`nearest`), catálogo de contaminantes soportados (`pollutants`) y
servidor MCP (`mcp`). Produce binarios autónomos de Go (`CGO_ENABLED=0`) sin dependencias externas
de Go para Linux, macOS y Windows (enlazado estático en Linux; bibliotecas estándar del SO en
macOS/Windows); para usarlo en local, sigue su README.

No necesita cuenta ni clave de API y no guarda sesiones, cookies ni ficheros en la máquina. Solo lee
mediante peticiones HTTP `GET`: ninguna orden modifica nada. Tampoco instala servicios en segundo
plano ni abre navegadores, bloquea redirecciones que cambien de esquema, host o puerto, y nunca
desactiva la verificación TLS (`InsecureSkipVerify`) ni intenta saltarse protecciones anti-bot.

`calidad-aire mcp` sirve un servidor MCP por stdio con cinco herramientas de solo lectura
(`readOnlyHint: true`, `destructiveHint: false`): `aire_list_stations`, `aire_station_detail`,
`aire_latest_readings`, `aire_nearest_stations` y `aire_list_pollutants`. Un agente lo arranca en
local con `{"command": "calidad-aire", "args": ["mcp"]}`.

## Límites y fuente de datos

- Usa el servicio público OGC GeoServer WFS 2.0.0 sin autenticación del MITECO en
  `https://gis.miteco.gob.es/geoserver/evaluacionambiental/ows` (`ca_red_estaciones` y
  `ca_vestacion_lecturas_horarias_{NO2,O3,PM10,PM25,SO2}` con `outputFormat=application/json`,
  `srsName=EPSG:4326` y `sortBy=fecha D`). `CALIDAD_AIRE_BASE_URL` está restringido a `localhost`
  ASCII o IPs loopback (`127.0.0.1`, `[::1]`) sin credenciales, query, fragmento ni puerto vacío,
  únicamente para pruebas locales.
- **No llama a `backend.ica.miteco.es` ni fabrica bandas ICA**: el backend auxiliar de la web ICA
  utiliza una cadena de certificación FNMT no presente en los almacenes estándar de CA y consultas
  no documentadas. Esta herramienta solo usa el WFS oficial con TLS estándar y devuelve de forma
  transparente los campos `wfs_legend` y `wfs_situation_code` emitidos por GeoServer sin inventar
  clasificaciones ICA adicionales.
- **Higiene de datos y normalización**: elimina artefactos binarios de GeoServer
  (`gdb_geomattr_data: "[B@..."`), completa con ceros a la izquierda los códigos nacionales
  numéricos de 7 dígitos en lecturas (por ejemplo `1022001` a `01022001`) para enlazarlos con el
  catálogo de estaciones, y deriva la provincia, la comunidad autónoma y la zona horaria IANA
  (`Atlantic/Canary` para las provincias INE `35` y `38`; `Europe/Madrid` para el resto) a partir
  del prefijo oficial INE de 2 dígitos de `cod_nacional`.
- Las fechas de lectura se parsean desde `fecha_date` (ISO UTC) con respaldo en `fecha`
  (`YYYY/MM/DD HH:MM:SS`) y se emiten en RFC 3339 tanto en UTC (`measured_at_utc`) como en la zona
  horaria IANA de la estación (`measured_at_local`).
- Los filtros `CQL_FILTER` enviados a GeoServer solo aceptan códigos de estación validados mediante
  lista blanca estricta (`[A-Za-z0-9_-]`) y comillas escapadas, impidiendo inyección CQL. Los
  informes XML `ExceptionReport` de GeoServer se analizan de forma acotada sin volcar XML crudo.
- Limita las respuestas descomprimidas a 16 MiB, reintenta como máximo una vez ante errores
  transitorios `5xx`/red respetando `Retry-After` en 503 dentro del presupuesto, y se detiene sin
  reintentar ante `403` o `429`.
- Los datos proceden del Ministerio para la Transición Ecológica y el Reto Demográfico — MITECO
  (`gis.miteco.gob.es`).

## Solapes

No se ha encontrado otro servidor ni CLI nacional de calidad del aire del MITECO en `packages/` ni
en `clis/`.

## Al mover `upstream/`

`upstream/` tiene calidad-aire-cli en el último commit revisado. Lo que instala cada persona lo
decide su README, así que fusionar una PR que mueve `upstream/` no cambia nada para quien la usa.
Al revisar un bump de Dependabot, comprueba que `listTools()` y `handleToolCall()` en
`internal/mcp/server.go`, junto con los métodos y el host en `internal/aire/client.go`, mantienen
solo consultas de solo lectura y que `go.mod` sigue sin dependencias externas.
