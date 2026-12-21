package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Copied from the R1's ha_devices (2026-12-20), one row with a comma in its name.
const r1Devices = `Nhà tắm,Đèn nhà tắm,switch.shower_toilet_top
Phòng mẹ,đèn toilet phòng mẹ,light.mom_toilet_light
quạt của mẹ,Bấm vào đây, chỉnh tốc độ,fan.mom_room_fan
,không có gì
`

func TestR1ControlsListIsReadAndWrittenByItsColumns(t *testing.T) {
	devices := parseHaDevices(r1Devices)
	want := []haDevice{
		{"Nhà tắm", "Đèn nhà tắm", "switch.shower_toilet_top"},
		{"Phòng mẹ", "đèn toilet phòng mẹ", "light.mom_toilet_light"},
		{"quạt của mẹ", "Bấm vào đây, chỉnh tốc độ", "fan.mom_room_fan"},
	}
	if !slices.Equal(devices, want) {
		t.Fatalf("devices = %+v", devices)
	}
	if got := parseHaDevices(haDevicesText(devices)); !slices.Equal(got, want) {
		t.Fatalf("round trip = %+v", got)
	}
	written := haDevicesText([]haDevice{{"Phòng, khách", " Đèn  ngủ ", "switch.liv_light_2"}, {"x", "", "switch.a"}, {"x", "y", "nope"}})
	if written != "Phòng  khách,Đèn ngủ,switch.liv_light_2\n" {
		t.Fatalf("written = %q: a comma in a location moves the columns", written)
	}
}

func pluginsGateway(t *testing.T, plugins string) *Gateway {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agent-plugins.json"), []byte(plugins), 0o600); err != nil {
		t.Fatal(err)
	}
	return &Gateway{configDir: dir, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestHomeAssistantIsSetFromSettings(t *testing.T) {
	g := pluginsGateway(t, `{"plugins":[
		{"name":"household","command":["/venv/bin/python","-I","/x/household_mcp.py"]},
		{"name":"ha","command":["/venv/bin/python","-I","/x/ha_entities.py","http://old:8123"],"actsAtOnce":true}]}`)
	save := func(body string) haSettingsDTO {
		t.Helper()
		rec := httptest.NewRecorder()
		g.handleSaveHaSettings(rec, httptest.NewRequest(http.MethodPost, "/api/agent/ha", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("save = %d %s", rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "secret-token-1234") {
			t.Fatal("the token was sent back")
		}
		var out haSettingsDTO
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}

	out := save(`{"url":"http://10.25.113.113:8123/","token":"secret-token-1234","actsAtOnce":true,
		"devices":[{"location":"Nhà tắm","name":"Đèn nhà tắm","entityId":"switch.shower_toilet_top"}]}`)
	if out.URL != "http://10.25.113.113:8123" || !out.HasToken || out.TokenHint != "…1234" || len(out.Devices) != 1 {
		t.Fatalf("settings = %+v", out)
	}
	cfg := g.pluginHub().allConfig()[1]
	args, _ := haArgsOf(cfg)
	if args.url != "http://10.25.113.113:8123" || cfg.Command[0] != "/venv/bin/python" {
		t.Fatalf("command = %q", cfg.Command)
	}
	info, err := os.Stat(args.tokenFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("token file %v %v", info, err)
	}

	// An empty token keeps the stored one; asking first is a switch.
	out = save(`{"url":"http://10.25.113.113:8123","token":"","actsAtOnce":false,"devices":[]}`)
	if !out.HasToken || out.ActsAtOnce || len(out.Devices) != 0 {
		t.Fatalf("settings = %+v", out)
	}
	raw, _ := os.ReadFile(args.tokenFile)
	if strings.TrimSpace(string(raw)) != "secret-token-1234" {
		t.Fatal("an empty token replaced the stored one")
	}
}

func TestHomeAssistantIsAddedWhenThereIsNone(t *testing.T) {
	g := pluginsGateway(t, `{"plugins":[{"name":"household","command":["/venv/bin/python","-I","/x/household_mcp.py"]}]}`)
	rec := httptest.NewRecorder()
	g.handleSaveHaSettings(rec, httptest.NewRequest(http.MethodPost, "/api/agent/ha",
		strings.NewReader(`{"url":"http://ha:8123","token":"t","actsAtOnce":true,"devices":[]}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	configs := g.pluginHub().allConfig()
	if len(configs) != 2 || configs[1].Name != "ha" || configs[1].Command[0] != "/venv/bin/python" ||
		!strings.HasSuffix(configs[1].Command[2], "services/agent_plugins/ha_entities.py") {
		t.Fatalf("configs = %+v", configs)
	}
	if rec := httptest.NewRecorder(); true {
		g.handleSaveHaSettings(rec, httptest.NewRequest(http.MethodPost, "/api/agent/ha", strings.NewReader(`{"url":"ha:8123"}`)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("an address without http:// = %d", rec.Code)
		}
	}
}

func TestAToolSwitchedOffIsNeverTheAgents(t *testing.T) {
	cfg := pluginConfig{Name: "household", DisabledTools: []string{"lunar_date"}}
	weather := pluginToolOf(cfg, &mcp.Tool{Name: "weather", Description: "The weather. Today or the week."})
	lunar := pluginToolOf(cfg, &mcp.Tool{Name: "lunar_date"})
	listing := pluginToolOf(pluginConfig{Name: "ha"}, &mcp.Tool{Name: "entities", Meta: mcp.Meta{"agent": false}})
	if !weather.forAgent() || lunar.forAgent() || listing.forAgent() {
		t.Fatalf("for the agent: weather %v, lunar %v, entities %v", weather.forAgent(), lunar.forAgent(), listing.forAgent())
	}

	plugins := agentPluginsDTO(
		[]pluginConfig{cfg, {Name: "ha"}, {Name: "off", Disabled: true}},
		[]pluginTool{weather, lunar, listing},
		map[string]string{"ha": "no route to host", "off": "stale"},
	)
	household := plugins[0]
	if !household.Connected || len(household.Tools) != 2 || !household.Tools[0].Enabled || household.Tools[1].Enabled ||
		household.Tools[0].Description != "The weather." {
		t.Fatalf("household = %+v", household)
	}
	if plugins[1].Connected || plugins[1].Error != "no route to host" || len(plugins[1].Tools) != 0 {
		t.Fatalf("ha = %+v: entities is the settings page's, and the failure is said", plugins[1])
	}
	if plugins[2].Enabled || plugins[2].Error != "" {
		t.Fatalf("a plugin switched off = %+v", plugins[2])
	}
}

func TestAPluginIsSwitchedFromSettings(t *testing.T) {
	g := pluginsGateway(t, `{"plugins":[{"name":"household","command":["python","h.py"]}]}`)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/agent/plugins/household",
		strings.NewReader(`{"enabled":false,"disabledTools":["weather","lunar_date","weather"]}`))
	req.SetPathValue("name", "household")
	g.handleSaveAgentPlugin(rec, req)
	cfg := g.pluginHub().allConfig()[0]
	if !cfg.Disabled || !slices.Equal(cfg.DisabledTools, []string{"lunar_date", "weather"}) {
		t.Fatalf("config = %+v (%d %s)", cfg, rec.Code, rec.Body)
	}
	if len(g.pluginHub().config()) != 0 {
		t.Fatal("a plugin switched off is still started")
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/agent/plugins/nope", strings.NewReader(`{"enabled":true}`))
	req.SetPathValue("name", "nope")
	g.handleSaveAgentPlugin(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("no such plugin = %d", rec.Code)
	}
}
