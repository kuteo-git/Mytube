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

// Settings → Search on the web: the agent's plugins and their tools switched
// on and off, and the household's Home Assistant set as R1 Control sets it
// (address, token, the named devices), so nobody edits agent-plugins.json
// by hand.
//
// The Home Assistant plugin is a child process because macOS refuses the
// launchd-started gateway the local network; the device picker asks the
// plugin's own "entities" tool for that reason, never Home Assistant itself.

const (
	haPluginName   = "ha"
	haPluginScript = "ha_entities.py"
	haDevicesFile  = "ha-devices.txt"
	haTokenFile    = "plugins/ha.token"
	// The picker's list is long: 828 entities on the household's server.
	haEntitiesBudget = 20 * time.Second
)

type agentPluginToolDTO struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	ReadOnly    bool   `json:"readOnly"`
	Enabled     bool   `json:"enabled"`
}

type agentPluginDTO struct {
	Name      string               `json:"name"`
	Enabled   bool                 `json:"enabled"`
	Connected bool                 `json:"connected"`
	Error     string               `json:"error"`
	Tools     []agentPluginToolDTO `json:"tools"`
}

// agentPluginsDTO is every configured plugin with the tools it offers, the
// ones only the settings page uses left out.
func agentPluginsDTO(configs []pluginConfig, tools []pluginTool, failed map[string]string) []agentPluginDTO {
	out := make([]agentPluginDTO, 0, len(configs))
	for _, cfg := range configs {
		p := agentPluginDTO{Name: cfg.Name, Enabled: !cfg.Disabled, Tools: []agentPluginToolDTO{}}
		for _, t := range tools {
			if t.plugin != cfg.Name || t.hidden {
				continue
			}
			p.Connected = true
			p.Tools = append(p.Tools, agentPluginToolDTO{
				Name: t.tool, Description: firstSentence(t.description), ReadOnly: t.readOnly, Enabled: !t.off,
			})
		}
		if !p.Connected && p.Enabled {
			p.Error = failed[cfg.Name]
		}
		out = append(out, p)
	}
	return out
}

// firstSentence is a tool's description as a line under its switch.
func firstSentence(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if i := strings.Index(s, ". "); i > 0 {
		return s[:i+1]
	}
	return s
}

func (g *Gateway) handleAgentPlugins(w http.ResponseWriter, r *http.Request) {
	hub := g.pluginHub()
	tools := hub.listAll(r.Context())
	hub.mu.Lock()
	failed := make(map[string]string, len(hub.failed))
	for k, v := range hub.failed {
		failed[k] = v
	}
	hub.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"plugins": agentPluginsDTO(hub.allConfig(), tools, failed)})
}

func (g *Gateway) handleSaveAgentPlugin(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var in struct {
		Enabled       bool     `json:"enabled"`
		DisabledTools []string `json:"disabledTools"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request"})
		return
	}
	err := g.pluginHub().update(name, func(f *pluginsFile) error {
		i := slices.IndexFunc(f.Plugins, func(p pluginConfig) bool { return p.Name == name })
		if i < 0 {
			return errNoPlugin
		}
		f.Plugins[i].Disabled = !in.Enabled
		f.Plugins[i].DisabledTools = slices.Compact(slices.Sorted(slices.Values(in.DisabledTools)))
		return nil
	})
	if errors.Is(err, errNoPlugin) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such plugin"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	g.handleAgentPlugins(w, r)
}

var errNoPlugin = errors.New("no such plugin")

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
		location := strings.ReplaceAll(oneLine(d.Location), ",", " ")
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

// newHaPlugin is the Home Assistant plugin for a gateway that has none yet,
// started by the Python that starts the household's other plugin.
func (g *Gateway) newHaPlugin(configs []pluginConfig) pluginConfig {
	python := "python3"
	for _, c := range configs {
		if len(c.Command) > 0 && strings.Contains(filepath.Base(c.Command[0]), "python") {
			python = c.Command[0]
			break
		}
	}
	root, _ := filepath.Abs(filepath.Join(g.configDir, ".."))
	return pluginConfig{
		Name:       haPluginName,
		Command:    []string{python, "-I", filepath.Join(root, "services", "agent_plugins", haPluginScript)},
		ActsAtOnce: true,
	}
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

type haSettingsDTO struct {
	Configured bool       `json:"configured"`
	Enabled    bool       `json:"enabled"`
	URL        string     `json:"url"`
	HasToken   bool       `json:"hasToken"`
	TokenHint  string     `json:"tokenHint"`
	ActsAtOnce bool       `json:"actsAtOnce"`
	Devices    []haDevice `json:"devices"`
}

func (g *Gateway) haSettings() haSettingsDTO {
	out := haSettingsDTO{Devices: []haDevice{}}
	i := slices.IndexFunc(g.pluginHub().allConfig(), func(p pluginConfig) bool { return p.Name == haPluginName })
	if i < 0 {
		return out
	}
	cfg := g.pluginHub().allConfig()[i]
	args, ok := haArgsOf(cfg)
	if !ok {
		return out
	}
	args = g.haPaths(args)
	out.Configured, out.Enabled, out.URL, out.ActsAtOnce = true, !cfg.Disabled, args.url, cfg.ActsAtOnce
	if raw, err := os.ReadFile(args.tokenFile); err == nil {
		token := strings.TrimSpace(string(raw))
		out.HasToken, out.TokenHint = token != "", keyHint(token)
	}
	if raw, err := os.ReadFile(args.devicesFile); err == nil {
		out.Devices = parseHaDevices(string(raw))
	}
	return out
}

func (g *Gateway) handleGetHaSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, g.haSettings())
}

func (g *Gateway) handleSaveHaSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL        string     `json:"url"`
		Token      string     `json:"token"`
		ActsAtOnce bool       `json:"actsAtOnce"`
		Devices    []haDevice `json:"devices"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request"})
		return
	}
	url := strings.TrimRight(strings.TrimSpace(in.URL), "/")
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the address starts with http:// or https://"})
		return
	}
	err := g.pluginHub().update(haPluginName, func(f *pluginsFile) error {
		i := slices.IndexFunc(f.Plugins, func(p pluginConfig) bool { return p.Name == haPluginName })
		if i < 0 {
			f.Plugins = append(f.Plugins, g.newHaPlugin(f.Plugins))
			i = len(f.Plugins) - 1
		}
		args, ok := haArgsOf(f.Plugins[i])
		if !ok {
			return errors.New("the ha plugin does not run " + haPluginScript)
		}
		args = g.haPaths(args)
		args.url = url
		// An empty token keeps the stored one: it never leaves the server.
		if token := strings.TrimSpace(in.Token); token != "" {
			if err := os.MkdirAll(filepath.Dir(args.tokenFile), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(args.tokenFile, []byte(token+"\n"), 0o600); err != nil {
				return err
			}
		}
		if err := os.WriteFile(args.devicesFile, []byte(haDevicesText(in.Devices)), 0o600); err != nil {
			return err
		}
		f.Plugins[i] = withHaArgs(f.Plugins[i], args)
		f.Plugins[i].ActsAtOnce = in.ActsAtOnce
		return nil
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, g.haSettings())
}

// handleHaEntities is every entity of the household's Home Assistant, for
// the device picker, read by the plugin with the address and token typed
// (or the stored ones), so Test works before Save, as on R1 Control.
func (g *Gateway) handleHaEntities(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	args, _ := json.Marshal(map[string]string{"url": strings.TrimSpace(in.URL), "token": strings.TrimSpace(in.Token)})
	ctx, cancel := context.WithTimeout(r.Context(), haEntitiesBudget)
	defer cancel()
	started := time.Now()
	text, err := g.pluginHub().callWhole(ctx, pluginTool{plugin: haPluginName, tool: "entities"}, args)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": clip(err.Error(), 300)})
		return
	}
	var entities []map[string]any
	if err := json.Unmarshal([]byte(text), &entities); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": clip(text, 300)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entities": entities, "ms": time.Since(started).Milliseconds()})
}
