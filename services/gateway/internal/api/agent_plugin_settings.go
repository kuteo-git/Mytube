package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Settings → Search → Smart home control on the web: the household's Home
// Assistant, its address, its headers and the named devices, the only ones
// the agent may read or change, so nobody edits agent-plugins.json by hand.
//
// The Home Assistant plugin is a child process because macOS refuses the
// launchd-started gateway the local network; the device picker asks the
// plugin's own "entities" tool for that reason, never Home Assistant itself.

const (
	haPluginName   = "ha"
	haPluginScript = "ha_entities.py"
	haDevicesFile  = "ha-devices.txt"
	haTokenFile    = "plugins/ha.token"
	// haStateName is no service's id, which holds no "-".
	haStateName = "home-assistant"
	// The picker's list is long: 828 entities on the household's server.
	haEntitiesBudget = 20 * time.Second
)

// haDevice is one of the household's named devices, a line of R1 Control's
// list: "location,name,entity_id".
type haDevice struct {
	Location string `json:"location"`
	Name     string `json:"name"`
	EntityID string `json:"entityId"`
}

// parseHaDevices reads R1 Control's list. The entity is after the last comma
// and the location before the first, so a name may hold commas.
func parseHaDevices(text string) []haDevice {
	out := []haDevice{}
	for _, row := range strings.Split(text, "\n") {
		row = strings.TrimSpace(row)
		cut := strings.LastIndex(row, ",")
		if cut < 0 {
			continue
		}
		entity := strings.TrimSpace(row[cut+1:])
		location, name, _ := strings.Cut(row[:cut], ",")
		if !strings.Contains(entity, ".") || strings.TrimSpace(name) == "" {
			continue
		}
		out = append(out, haDevice{Location: strings.TrimSpace(location), Name: strings.TrimSpace(name), EntityID: entity})
	}
	return out
}

// haDevicesText writes the list back, a device without an entity or a name
// left out and a comma in a location (which would move the columns) dropped.
func haDevicesText(devices []haDevice) string {
	var b strings.Builder
	for _, d := range devices {
		entity, name := strings.TrimSpace(d.EntityID), oneLine(d.Name)
		if !strings.Contains(entity, ".") || name == "" || strings.Contains(entity, ",") {
			continue
		}
		location := oneLine(strings.ReplaceAll(d.Location, ",", " "))
		b.WriteString(location + "," + name + "," + entity + "\n")
	}
	return b.String()
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// haArgs is where the Home Assistant plugin's command names its address,
// token file and device list: the three arguments after its script.
type haArgs struct {
	url, tokenFile, devicesFile string
}

func haArgsOf(cfg pluginConfig) (haArgs, bool) {
	at := slices.IndexFunc(cfg.Command, func(a string) bool { return filepath.Base(a) == haPluginScript })
	if at < 0 {
		return haArgs{}, false
	}
	arg := func(i int) string {
		if at+i < len(cfg.Command) {
			return cfg.Command[at+i]
		}
		return ""
	}
	return haArgs{url: arg(1), tokenFile: arg(2), devicesFile: arg(3)}, true
}

// withHaArgs is cfg's command with the three arguments set, the script and
// whatever starts it kept.
func withHaArgs(cfg pluginConfig, a haArgs) pluginConfig {
	at := slices.IndexFunc(cfg.Command, func(x string) bool { return filepath.Base(x) == haPluginScript })
	cfg.Command = append(slices.Clone(cfg.Command[:at+1]), a.url, a.tokenFile, a.devicesFile)
	return cfg
}

// pythonPlugin is the command that starts one of services/agent_plugins,
// with their own Python (docs/SETUP.md §9), or the one that starts the
// household's other plugins.
func (g *Gateway) pythonPlugin(configs []pluginConfig, script string) []string {
	root, _ := filepath.Abs(filepath.Join(g.configDir, ".."))
	dir := filepath.Join(root, "services", "agent_plugins")
	python := filepath.Join(dir, ".venv", "bin", "python")
	if _, err := os.Stat(python); err == nil {
		return []string{python, "-I", filepath.Join(dir, script)}
	}
	python = "python3"
	for _, c := range configs {
		if len(c.Command) > 0 && strings.Contains(filepath.Base(c.Command[0]), "python") {
			python = c.Command[0]
			break
		}
	}
	return []string{python, "-I", filepath.Join(dir, script)}
}

func (g *Gateway) haPaths(a haArgs) haArgs {
	dir, _ := filepath.Abs(g.configDir)
	if a.tokenFile == "" {
		a.tokenFile = filepath.Join(dir, haTokenFile)
	}
	if a.devicesFile == "" {
		a.devicesFile = filepath.Join(dir, haDevicesFile)
	}
	return a
}

// haHome is the Home Assistant plugin as it is set, or as it would start for
// a gateway that has none yet.
func (g *Gateway) haHome(configs []pluginConfig) (cfg pluginConfig, args haArgs, set bool) {
	i := slices.IndexFunc(configs, func(p pluginConfig) bool { return p.Name == haPluginName })
	if i >= 0 {
		cfg = configs[i]
	} else {
		cfg = pluginConfig{Name: haPluginName, Command: g.pythonPlugin(configs, haPluginScript), ActsAtOnce: true}
	}
	args, set = haArgsOf(cfg)
	return cfg, g.haPaths(args), set && args.url != ""
}

// haHeaders reads the token file: a token alone, as R1 Control and the first
// gateways wrote it, or a header a line.
func haHeaders(path string) []servicePair {
	raw, _ := os.ReadFile(path)
	text := strings.TrimSpace(string(raw))
	if text != "" && !strings.ContainsAny(text, ":\n") {
		return []servicePair{{Name: "Authorization", Value: "Bearer " + text}}
	}
	pairs, _ := headersOf(text)
	return pairs
}

func writeHaHeaders(path string, pairs []servicePair) error {
	var b strings.Builder
	for _, p := range pairs {
		b.WriteString(p.Name + ": " + p.Value + "\n")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeKept(path, []byte(b.String()))
}

type haSettingsDTO struct {
	Configured bool       `json:"configured"`
	Enabled    bool       `json:"enabled"`
	URL        string     `json:"url"`
	Headers    string     `json:"headers"`
	Devices    []haDevice `json:"devices"`
	// CheckedAt is empty until Home Assistant was asked once.
	CheckedAt string          `json:"checkedAt"`
	Failure   *serviceFailure `json:"failure"`
}

func (g *Gateway) haSettings() haSettingsDTO {
	cfg, args, set := g.haHome(g.pluginHub().allConfig())
	out := haSettingsDTO{Devices: []haDevice{}, Configured: set, Enabled: set && !cfg.Disabled}
	if !set {
		return out
	}
	out.URL, out.Headers = args.url, headersText(haHeaders(args.tokenFile))
	if raw, err := os.ReadFile(args.devicesFile); err == nil {
		out.Devices = parseHaDevices(string(raw))
	}
	if state := g.services().state(haStateName); !state.At.IsZero() {
		out.CheckedAt, out.Failure = state.At.UTC().Format(time.RFC3339), state.Failure
		// It answers the gateway, and the plugin that reads it for the agent
		// has not started.
		if why := g.pluginHub().failure(haPluginName); why != "" && out.Failure == nil {
			out.Failure = &serviceFailure{Code: failPlugin, Detail: why}
		}
	}
	return out
}

func (g *Gateway) handleGetHaSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, g.haSettings())
}

// haAddress is where Home Assistant is and what is sent with every request.
type haAddress struct {
	url     string
	headers []servicePair
}

// service is Home Assistant as something to ask whether it answers: its API's
// own first page, which wants the token and says nothing else.
func (a haAddress) service() agentService {
	return agentService{ID: haStateName, Name: "Home Assistant", URL: a.url + "/api/", Headers: a.headers}
}

// haAddressOf is what the page typed, the masked values put back.
func (g *Gateway) haAddressOf(address, headers string) (haAddress, error) {
	out := haAddress{url: strings.TrimRight(strings.TrimSpace(address), "/")}
	origin, ok := serviceOrigin(out.url)
	if !ok {
		return out, serviceFault{Code: faultAddress}
	}
	typed, err := headersOf(headers)
	if err != nil {
		return out, err
	}
	_, args, _ := g.haHome(g.pluginHub().allConfig())
	var kept bool
	if out.headers, kept, err = unmasked(typed, haHeaders(args.tokenFile)); err != nil {
		return out, err
	}
	if was, _ := serviceOrigin(args.url); kept && was != origin {
		return out, serviceFault{Code: faultMoved}
	}
	return out, nil
}

type haAddressDTO struct {
	URL     string `json:"url"`
	Headers string `json:"headers"`
}

func (g *Gateway) typedHaAddress(w http.ResponseWriter, r *http.Request) (haAddress, bool) {
	var in haAddressDTO
	if !readServiceDTO(w, r, &in) {
		return haAddress{}, false
	}
	at, err := g.haAddressOf(in.URL, in.Headers)
	if err != nil {
		g.refuseService(w, err)
		return at, false
	}
	return at, true
}

func (g *Gateway) handleSaveHaSettings(w http.ResponseWriter, r *http.Request) {
	at, ok := g.typedHaAddress(w, r)
	if !ok {
		return
	}
	err := g.pluginHub().update(haPluginName, func(f *pluginsFile) error {
		cfg, args, _ := g.haHome(f.Plugins)
		if _, ok := haArgsOf(cfg); !ok {
			return errors.New("the ha plugin does not run " + haPluginScript)
		}
		args.url = at.url
		if err := writeHaHeaders(args.tokenFile, at.headers); err != nil {
			return err
		}
		cfg = withHaArgs(cfg, args)
		// The page has one switch for all of it, and says it acts at once.
		cfg.ActsAtOnce, cfg.DisabledTools = true, nil
		if i := slices.IndexFunc(f.Plugins, func(p pluginConfig) bool { return p.Name == haPluginName }); i >= 0 {
			f.Plugins[i] = cfg
		} else {
			f.Plugins = append(f.Plugins, cfg)
		}
		return nil
	})
	if err != nil {
		g.refuseService(w, err)
		return
	}
	g.checkService(r.Context(), g.serviceClient(), at.service())
	g.pluginHub().list(r.Context())
	writeJSON(w, http.StatusOK, g.haSettings())
}

// changeHa edits the plugin of a Home Assistant already set.
func (g *Gateway) changeHa(w http.ResponseWriter, change func(cfg *pluginConfig, args haArgs) error) {
	err := g.pluginHub().update(haPluginName, func(f *pluginsFile) error {
		_, args, set := g.haHome(f.Plugins)
		if !set {
			return serviceFault{Code: faultGone}
		}
		i := slices.IndexFunc(f.Plugins, func(p pluginConfig) bool { return p.Name == haPluginName })
		return change(&f.Plugins[i], args)
	})
	if err != nil {
		g.refuseService(w, err)
		return
	}
	writeJSON(w, http.StatusOK, g.haSettings())
}

func (g *Gateway) handleSaveHaDevices(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Devices []haDevice `json:"devices"`
	}
	if readServiceDTO(w, r, &in) {
		g.changeHa(w, func(cfg *pluginConfig, args haArgs) error {
			// A plugin set by hand may not name its list yet.
			*cfg = withHaArgs(*cfg, args)
			return writeKept(args.devicesFile, []byte(haDevicesText(in.Devices)))
		})
	}
}

func (g *Gateway) handleSwitchHa(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if readServiceDTO(w, r, &in) {
		g.changeHa(w, func(cfg *pluginConfig, _ haArgs) error {
			cfg.Disabled, cfg.DisabledTools = !in.Enabled, nil
			return nil
		})
	}
}

// handleCheckHa asks the Home Assistant that is set, unless it answered a
// moment ago.
func (g *Gateway) handleCheckHa(w http.ResponseWriter, r *http.Request) {
	_, args, set := g.haHome(g.pluginHub().allConfig())
	if set && time.Since(g.services().state(haStateName).At) > serviceStateFresh {
		at := haAddress{url: strings.TrimRight(args.url, "/"), headers: haHeaders(args.tokenFile)}
		g.checkService(r.Context(), g.serviceClient(), at.service())
	}
	g.pluginHub().list(r.Context())
	writeJSON(w, http.StatusOK, g.haSettings())
}

// handleTryHa asks the address typed, before it is saved.
func (g *Gateway) handleTryHa(w http.ResponseWriter, r *http.Request) {
	at, ok := g.typedHaAddress(w, r)
	if !ok {
		return
	}
	started := time.Now()
	out := map[string]any{"failure": nil}
	if err := g.serviceClient().check(r.Context(), at.service()); err != nil {
		out["failure"] = failureOf(err)
	}
	out["ms"] = time.Since(started).Milliseconds()
	writeJSON(w, http.StatusOK, out)
}

// handleHaEntities is every entity of the household's Home Assistant, for
// the device picker, read by the plugin with the address and headers typed,
// so devices can be looked at before Save, as on R1 Control.
func (g *Gateway) handleHaEntities(w http.ResponseWriter, r *http.Request) {
	at, ok := g.typedHaAddress(w, r)
	if !ok {
		return
	}
	headers := map[string]string{}
	for _, p := range at.headers {
		headers[p.Name] = p.Value
	}
	cfg, args, _ := g.haHome(g.pluginHub().allConfig())
	if args.url == "" {
		args.url = at.url
	}
	call, _ := json.Marshal(map[string]any{"url": at.url, "headers": headers})
	ctx, cancel := context.WithTimeout(r.Context(), haEntitiesBudget)
	defer cancel()
	text, err := g.pluginHub().callOn(ctx, withHaArgs(cfg, args), "entities", call)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": clip(err.Error(), 300)})
		return
	}
	var entities []map[string]any
	if err := json.Unmarshal([]byte(text), &entities); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": clip(text, 300)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entities": entities})
}
