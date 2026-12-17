package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/AbrahamCete/calidad-aire-cli/internal/aire"
)

const defaultCommandTimeout = 25 * time.Second

// App encapsulates CLI dependencies for testable execution.
type App struct {
	Version string
	Client  *aire.Client
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	RunMCP  func(ctx context.Context, client *aire.Client, in io.Reader, out io.Writer) error
}

// Run executes the CLI command and returns a stable exit code (0/1/2/3).
func (a *App) Run(ctx context.Context, args []string) int {
	if a.Client == nil {
		a.Client = aire.NewClient()
	}
	if a.Version == "" {
		a.Version = "dev"
	}

	if len(args) == 0 {
		if err := writeUsage(a.Stdout); err != nil {
			return writeError(a.Stderr, false, err)
		}
		return ExitOK
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "-h", "--help":
		if len(rest) > 0 {
			return writeError(a.Stderr, EffectiveHumanFlag(rest), &aire.ValidationError{Message: fmt.Sprintf("unexpected argument %q for %s", rest[0], cmd)})
		}
		if err := writeUsage(a.Stdout); err != nil {
			return writeError(a.Stderr, false, err)
		}
		return ExitOK
	case "help":
		return a.runHelp(rest)
	case "version", "--version":
		return a.runVersion(rest)
	case "pollutants":
		return a.runPollutants(rest)
	case "stations":
		return a.runStations(ctx, rest)
	case "station":
		return a.runStation(ctx, rest)
	case "readings":
		return a.runReadings(ctx, rest)
	case "nearest":
		return a.runNearest(ctx, rest)
	case "mcp":
		return a.runMCP(ctx, rest)
	default:
		return writeError(a.Stderr, EffectiveHumanFlag(args), &aire.ValidationError{Message: fmt.Sprintf("unknown command %q (run 'calidad-aire help' for usage)", cmd)})
	}
}

func (a *App) runHelp(args []string) int {
	if len(args) == 0 {
		if err := writeUsage(a.Stdout); err != nil {
			return writeError(a.Stderr, false, err)
		}
		return ExitOK
	}
	if len(args) > 1 {
		return writeError(a.Stderr, EffectiveHumanFlag(args), &aire.ValidationError{Message: "help accepts at most one command name"})
	}
	if strings.HasPrefix(args[0], "-") {
		return writeError(a.Stderr, EffectiveHumanFlag(args), &aire.ValidationError{Message: fmt.Sprintf("unknown flag %q for help", args[0])})
	}
	text, ok := commandHelpText(args[0])
	if !ok {
		return writeError(a.Stderr, false, &aire.ValidationError{Message: fmt.Sprintf("unknown help topic %q", args[0])})
	}
	if _, err := io.WriteString(a.Stdout, text); err != nil {
		return writeError(a.Stderr, false, err)
	}
	return ExitOK
}

func (a *App) runVersion(args []string) int {
	humanHint := EffectiveHumanFlag(args)
	fs := newFlagSet("version")
	var human bool
	fs.BoolVar(&human, "human", false, "human-readable output")
	pos, err := parseFlags(fs, args, map[string]bool{"--human": true, "-human": true}, nil, nil)
	if err != nil {
		return writeError(a.Stderr, humanHint, err)
	}
	if len(pos) > 0 {
		return writeError(a.Stderr, human, &aire.ValidationError{Message: fmt.Sprintf("unexpected argument %q", pos[0])})
	}
	if human {
		if _, err := fmt.Fprintf(a.Stdout, "calidad-aire-cli %s\n", sanitizeText(a.Version)); err != nil {
			return writeError(a.Stderr, true, err)
		}
		return ExitOK
	}
	if err := writeJSON(a.Stdout, map[string]string{"name": "calidad-aire-cli", "version": a.Version}); err != nil {
		return writeError(a.Stderr, false, err)
	}
	return ExitOK
}

func (a *App) runPollutants(args []string) int {
	humanHint := EffectiveHumanFlag(args)
	fs := newFlagSet("pollutants")
	var human bool
	fs.BoolVar(&human, "human", false, "human-readable output")
	pos, err := parseFlags(fs, args, map[string]bool{"--human": true, "-human": true}, nil, nil)
	if err != nil {
		return writeError(a.Stderr, humanHint, err)
	}
	if len(pos) > 0 {
		return writeError(a.Stderr, human, &aire.ValidationError{Message: fmt.Sprintf("unexpected argument %q", pos[0])})
	}
	res := a.Client.Pollutants()
	if human {
		if err := renderPollutantsHuman(a.Stdout, res); err != nil {
			return writeError(a.Stderr, true, err)
		}
		return ExitOK
	}
	if err := writeJSON(a.Stdout, res); err != nil {
		return writeError(a.Stderr, false, err)
	}
	return ExitOK
}

func (a *App) runMCP(ctx context.Context, args []string) int {
	if len(args) > 0 {
		return writeError(a.Stderr, EffectiveHumanFlag(args), &aire.ValidationError{Message: fmt.Sprintf("mcp does not accept arguments (got %q)", args[0])})
	}
	if a.RunMCP == nil {
		return writeError(a.Stderr, false, fmt.Errorf("MCP server runner is not configured"))
	}
	if err := a.RunMCP(ctx, a.Client, a.Stdin, a.Stdout); err != nil {
		return writeError(a.Stderr, false, err)
	}
	return ExitOK
}

func (a *App) runStations(ctx context.Context, args []string) int {
	humanHint := EffectiveHumanFlag(args)
	fs := newFlagSet("stations")
	var (
		search    string
		municipio string
		ccaa      string
		limit     int
		human     bool
		timeout   time.Duration
	)
	fs.StringVar(&search, "search", "", "accent-insensitive filter by code, name, municipality, province, or CCAA")
	fs.StringVar(&municipio, "municipio", "", "filter by municipality name")
	fs.StringVar(&ccaa, "ccaa", "", "filter by Autonomous Community (CCAA)")
	fs.IntVar(&limit, "limit", 50, "maximum stations to return (0 for all)")
	fs.BoolVar(&human, "human", false, "human-readable output")
	fs.DurationVar(&timeout, "timeout", defaultCommandTimeout, "request timeout")

	boolFlags := map[string]bool{"--human": true, "-human": true}
	valFlags := map[string]bool{
		"--search": true, "-search": true,
		"--municipio": true, "-municipio": true,
		"--ccaa": true, "-ccaa": true,
		"--limit": true, "-limit": true,
		"--timeout": true, "-timeout": true,
	}
	numFlags := map[string]bool{"--limit": true, "-limit": true}
	pos, err := parseFlags(fs, args, boolFlags, valFlags, numFlags)
	if err != nil {
		return writeError(a.Stderr, humanHint, err)
	}
	if timeout <= 0 {
		return writeError(a.Stderr, human, &aire.ValidationError{Message: "--timeout must be greater than 0"})
	}
	if err := rejectExplicitEmptyFlags(fs, map[string]bool{"search": true, "municipio": true, "ccaa": true}); err != nil {
		return writeError(a.Stderr, human, err)
	}
	if len(pos) > 0 {
		return writeError(a.Stderr, human, &aire.ValidationError{Message: fmt.Sprintf("stations does not accept positional arguments (got %q; use --search)", pos[0])})
	}
	opts := aire.StationFilterOptions{
		Search:       search,
		Municipality: municipio,
		CCAA:         ccaa,
		Limit:        limit,
	}
	if err := aire.ValidateStationFilterOptions(opts); err != nil {
		return writeError(a.Stderr, human, err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := a.Client.Stations(reqCtx, opts)
	if err != nil {
		return writeError(a.Stderr, human, err)
	}
	if human {
		if err := renderStationsHuman(a.Stdout, res); err != nil {
			return writeError(a.Stderr, true, err)
		}
		return ExitOK
	}
	if err := writeJSON(a.Stdout, res); err != nil {
		return writeError(a.Stderr, false, err)
	}
	return ExitOK
}

func (a *App) runStation(ctx context.Context, args []string) int {
	humanHint := EffectiveHumanFlag(args)
	fs := newFlagSet("station")
	var (
		human   bool
		timeout time.Duration
	)
	fs.BoolVar(&human, "human", false, "human-readable output")
	fs.DurationVar(&timeout, "timeout", defaultCommandTimeout, "request timeout")

	boolFlags := map[string]bool{"--human": true, "-human": true}
	valFlags := map[string]bool{"--timeout": true, "-timeout": true}
	pos, err := parseFlags(fs, args, boolFlags, valFlags, nil)
	if err != nil {
		return writeError(a.Stderr, humanHint, err)
	}
	if timeout <= 0 {
		return writeError(a.Stderr, human, &aire.ValidationError{Message: "--timeout must be greater than 0"})
	}
	if len(pos) != 1 {
		return writeError(a.Stderr, human, &aire.ValidationError{Message: "station requires exactly one <code_or_name> argument"})
	}
	if err := aire.ValidateStationQuery(pos[0]); err != nil {
		return writeError(a.Stderr, human, err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := a.Client.StationDetail(reqCtx, pos[0])
	if err != nil {
		return writeError(a.Stderr, human, err)
	}
	if human {
		if err := renderStationDetailHuman(a.Stdout, res); err != nil {
			return writeError(a.Stderr, true, err)
		}
		return ExitOK
	}
	if err := writeJSON(a.Stdout, res); err != nil {
		return writeError(a.Stderr, false, err)
	}
	return ExitOK
}

func (a *App) runReadings(ctx context.Context, args []string) int {
	humanHint := EffectiveHumanFlag(args)
	fs := newFlagSet("readings")
	var (
		pollutant string
		station   string
		municipio string
		limit     int
		human     bool
		timeout   time.Duration
	)
	fs.StringVar(&pollutant, "pollutant", "", "pollutant code: NO2, O3, PM10, PM25 (or PM2.5), SO2")
	fs.StringVar(&station, "station", "", "filter by station European code, national code, or name")
	fs.StringVar(&municipio, "municipio", "", "filter by municipality name")
	fs.IntVar(&limit, "limit", 20, "maximum readings to return (1-500)")
	fs.BoolVar(&human, "human", false, "human-readable output")
	fs.DurationVar(&timeout, "timeout", defaultCommandTimeout, "request timeout")

	boolFlags := map[string]bool{"--human": true, "-human": true}
	valFlags := map[string]bool{
		"--pollutant": true, "-pollutant": true,
		"--station": true, "-station": true,
		"--municipio": true, "-municipio": true,
		"--limit": true, "-limit": true,
		"--timeout": true, "-timeout": true,
	}
	numFlags := map[string]bool{"--limit": true, "-limit": true}
	pos, err := parseFlags(fs, args, boolFlags, valFlags, numFlags)
	if err != nil {
		return writeError(a.Stderr, humanHint, err)
	}
	if timeout <= 0 {
		return writeError(a.Stderr, human, &aire.ValidationError{Message: "--timeout must be greater than 0"})
	}
	if len(pos) > 0 {
		return writeError(a.Stderr, human, &aire.ValidationError{Message: fmt.Sprintf("readings does not accept positional arguments (got %q)", pos[0])})
	}
	if err := rejectExplicitEmptyFlags(fs, map[string]bool{"pollutant": true, "station": true, "municipio": true}); err != nil {
		return writeError(a.Stderr, human, err)
	}
	if strings.TrimSpace(pollutant) == "" {
		return writeError(a.Stderr, human, &aire.ValidationError{Message: "--pollutant is required (NO2, O3, PM10, PM25, or SO2)"})
	}
	if limit <= 0 {
		return writeError(a.Stderr, human, &aire.ValidationError{Message: "--limit must be between 1 and 500"})
	}
	opts := aire.ReadingsOptions{
		Pollutant:    pollutant,
		Station:      station,
		Municipality: municipio,
		Limit:        limit,
	}
	if _, err := aire.ValidateReadingsOptions(opts); err != nil {
		return writeError(a.Stderr, human, err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := a.Client.Readings(reqCtx, opts)
	if err != nil {
		return writeError(a.Stderr, human, err)
	}
	if human {
		if err := renderReadingsHuman(a.Stdout, res); err != nil {
			return writeError(a.Stderr, true, err)
		}
		return ExitOK
	}
	if err := writeJSON(a.Stdout, res); err != nil {
		return writeError(a.Stderr, false, err)
	}
	return ExitOK
}

func (a *App) runNearest(ctx context.Context, args []string) int {
	humanHint := EffectiveHumanFlag(args)
	fs := newFlagSet("nearest")
	var (
		lat      float64
		lon      float64
		radiusKM float64
		limit    int
		human    bool
		timeout  time.Duration
	)
	fs.Float64Var(&lat, "lat", 0, "WGS84 latitude in degrees (-90 to 90)")
	fs.Float64Var(&lon, "lon", 0, "WGS84 longitude in degrees (-180 to 180)")
	fs.Float64Var(&radiusKM, "radius-km", 0, "optional maximum search radius in km")
	fs.IntVar(&limit, "limit", 5, "maximum stations to return (1-100)")
	fs.BoolVar(&human, "human", false, "human-readable output")
	fs.DurationVar(&timeout, "timeout", defaultCommandTimeout, "request timeout")

	boolFlags := map[string]bool{"--human": true, "-human": true}
	valFlags := map[string]bool{
		"--lat": true, "-lat": true,
		"--lon": true, "-lon": true,
		"--radius-km": true, "-radius-km": true,
		"--limit": true, "-limit": true,
		"--timeout": true, "-timeout": true,
	}
	numFlags := map[string]bool{
		"--lat": true, "-lat": true,
		"--lon": true, "-lon": true,
		"--radius-km": true, "-radius-km": true,
		"--limit": true, "-limit": true,
	}
	pos, err := parseFlags(fs, args, boolFlags, valFlags, numFlags)
	if err != nil {
		return writeError(a.Stderr, humanHint, err)
	}
	if timeout <= 0 {
		return writeError(a.Stderr, human, &aire.ValidationError{Message: "--timeout must be greater than 0"})
	}
	if len(pos) > 0 {
		return writeError(a.Stderr, human, &aire.ValidationError{Message: fmt.Sprintf("nearest does not accept positional arguments (got %q)", pos[0])})
	}

	var hasLat, hasLon, hasRadius bool
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "lat":
			hasLat = true
		case "lon":
			hasLon = true
		case "radius-km":
			hasRadius = true
		}
	})
	if !hasLat || !hasLon {
		return writeError(a.Stderr, human, &aire.ValidationError{Message: "--lat and --lon are required"})
	}
	if limit <= 0 {
		return writeError(a.Stderr, human, &aire.ValidationError{Message: "--limit must be between 1 and 100"})
	}
	opts := aire.NearestOptions{
		Lat:   lat,
		Lon:   lon,
		Limit: limit,
	}
	if hasRadius {
		r := radiusKM
		opts.RadiusKM = &r
	}
	if err := aire.ValidateNearestOptions(opts); err != nil {
		return writeError(a.Stderr, human, err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := a.Client.NearestStations(reqCtx, opts)
	if err != nil {
		return writeError(a.Stderr, human, err)
	}
	if human {
		if err := renderNearestHuman(a.Stdout, res); err != nil {
			return writeError(a.Stderr, true, err)
		}
		return ExitOK
	}
	if err := writeJSON(a.Stdout, res); err != nil {
		return writeError(a.Stderr, false, err)
	}
	return ExitOK
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func rejectExplicitEmptyFlags(fs *flag.FlagSet, names map[string]bool) error {
	var foundErr error
	fs.Visit(func(f *flag.Flag) {
		if foundErr != nil {
			return
		}
		if names[f.Name] && strings.TrimSpace(f.Value.String()) == "" {
			foundErr = &aire.ValidationError{Message: fmt.Sprintf("--%s must not be empty", f.Name)}
		}
	})
	return foundErr
}

// EffectiveHumanFlag mirrors Go's flag bool parsing (strconv.ParseBool, respecting "--")
// so parse-error and early-env-error formatting match success formatting identically.
func EffectiveHumanFlag(args []string) bool {
	human := false
	for _, tok := range args {
		if tok == "--" {
			break
		}
		if tok == "--human" || tok == "-human" {
			human = true
			continue
		}
		if strings.HasPrefix(tok, "--human=") || strings.HasPrefix(tok, "-human=") {
			idx := strings.IndexByte(tok, '=')
			if v, err := strconv.ParseBool(tok[idx+1:]); err == nil {
				human = v
			}
		}
	}
	return human
}

func isSignedNumberLiteral(s string) bool {
	if len(s) < 2 || s[0] != '-' {
		return false
	}
	c := s[1]
	if !((c >= '0' && c <= '9') || c == '.') {
		return false
	}
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

// parseFlags allows flags and positional arguments in any order, strictly enforces "--",
// accepts signed negative numbers for numeric flags (e.g. --lon -3.7038), and rejects
// option-looking tokens after value-taking flags.
func parseFlags(fs *flag.FlagSet, args []string, boolFlags, valFlags, numFlags map[string]bool) ([]string, error) {
	var flagArgs []string
	var posArgs []string

	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--" {
			posArgs = append(posArgs, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(tok, "-") || tok == "-" {
			posArgs = append(posArgs, tok)
			continue
		}
		if tok == "-h" || tok == "--help" {
			return nil, &aire.ValidationError{Message: fmt.Sprintf("run 'calidad-aire help %s' for command usage", fs.Name())}
		}
		if strings.Contains(tok, "=") {
			flagArgs = append(flagArgs, tok)
			continue
		}
		if boolFlags[tok] {
			flagArgs = append(flagArgs, tok)
			continue
		}
		if valFlags[tok] {
			if i+1 >= len(args) {
				return nil, &aire.ValidationError{Message: fmt.Sprintf("flag %s requires a value", tok)}
			}
			next := args[i+1]
			if next == "--" || (strings.HasPrefix(next, "-") && next != "-" && !(numFlags[tok] && isSignedNumberLiteral(next))) {
				return nil, &aire.ValidationError{Message: fmt.Sprintf("flag %s requires a value (got option %q; pass %s=%s for a literal leading dash)", tok, next, tok, next)}
			}
			flagArgs = append(flagArgs, tok, next)
			i++
			continue
		}
		return nil, &aire.ValidationError{Message: fmt.Sprintf("unknown flag %q", tok)}
	}

	if err := fs.Parse(flagArgs); err != nil {
		return nil, &aire.ValidationError{Message: err.Error()}
	}
	posArgs = append(posArgs, fs.Args()...)
	return posArgs, nil
}

func writeUsage(w io.Writer) error {
	const usage = `calidad-aire — Spain MITECO Air Quality CLI & read-only stdio MCP server

Usage:
  calidad-aire <command> [arguments] [flags]

Commands:
  stations                        List and filter Spain's MITECO air quality stations
  station <code_or_name>          Show station details and latest available hourly readings
  readings --pollutant <code...>  Fetch latest hourly readings (NO2, O3, PM10, PM25, SO2)
  nearest --lat <y> --lon <x>     Find closest monitoring stations by WGS84 coordinates
  pollutants                      List supported MITECO WFS hourly pollutant layers
  mcp                             Run read-only JSON-RPC 2.0 MCP server over stdio
  version                         Print CLI version
  help [command]                  Show general or per-command help

Common flags:
  --human                         Terminal-safe human output (default: JSON)
  --timeout <duration>            Request timeout (default: 25s)

Exit codes:
  0  Success
  1  Upstream, network, rate-limit (403/429), malformed/XML response, or stdout write error
  2  Invalid arguments, flags, pollutant, coordinates, or invalid CALIDAD_AIRE_BASE_URL
  3  Station or municipality not found, or ambiguous station match
`
	_, err := io.WriteString(w, usage)
	return err
}

func commandHelpText(cmd string) (string, bool) {
	switch cmd {
	case "stations":
		return "Usage: calidad-aire stations [--search <text>] [--municipio <name>] [--ccaa <name>] [--limit 50] [--human] [--timeout 25s]\n" +
			"List Spain's MITECO air quality stations from WFS layer evaluacionambiental:ca_red_estaciones (WGS84 / EPSG:4326).\n" +
			"Use --limit 0 to return all matching stations.\n", true
	case "station":
		return "Usage: calidad-aire station <code_or_name> [--human] [--timeout 25s]\n" +
			"Resolve one station by European code (e.g. ES2100A), 8-digit national code, or name, and fetch its latest\n" +
			"hourly readings across NO2, O3, PM10, PM2.5, and SO2.\n", true
	case "readings":
		return "Usage: calidad-aire readings --pollutant <NO2|O3|PM10|PM25|SO2> [--station <code_or_name> | --municipio <name>] [--limit 20] [--human] [--timeout 25s]\n" +
			"Fetch latest hourly readings from MITECO GeoServer WFS sorted newest first. PM2.5 is accepted as an alias for PM25.\n", true
	case "nearest":
		return "Usage: calidad-aire nearest --lat <lat> --lon <lon> [--radius-km <km>] [--limit 5] [--human] [--timeout 25s]\n" +
			"Find the closest MITECO monitoring stations using Haversine great-circle distance over WGS84 coordinates.\n", true
	case "pollutants":
		return "Usage: calidad-aire pollutants [--human]\n" +
			"List the 5 supported MITECO GeoServer WFS hourly pollutant layers (NO2, O3, PM10, PM25, SO2).\n", true
	case "mcp":
		return "Usage: calidad-aire mcp\n" +
			"Run the strictly read-only JSON-RPC 2.0 MCP server over stdin/stdout.\n", true
	case "version":
		return "Usage: calidad-aire version [--human]\n" +
			"Print the CLI version.\n", true
	default:
		return "", false
	}
}
