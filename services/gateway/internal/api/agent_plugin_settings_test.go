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

func post[T any](t *testing.T, handler http.HandlerFunc, body string, want int, path ...string) T {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	if len(path) == 2 {
		req.SetPathValue(path[0], path[1])
	}
	handler(rec, req)
	if rec.Code != want {
		t.Fatalf("answered %d, want %d: %s", rec.Code, want, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "secret-token") {
		t.Fatalf("a key was sent back: %s", rec.Body)
	}
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

type faultAnswer struct {
	Fault serviceFault `json:"fault"`
}

// answered is Home Assistant's own part of the state: these tests' plugin has
// no Python to run.
func answered(f *serviceFailure) bool { return f == nil || f.Code == failPlugin }

// homeAssistant answers its API to one token only.
func homeAssistant(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/" || r.Header.Get("Authorization") != "Bearer secret-token-1234" {
			http.Error(w, "401: Unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"message":"API running."}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestHomeAssistantIsSetFromSettings(t *testing.T) {
	g := pluginsGateway(t, `{"plugins":[
		{"name":"household","command":["/venv/bin/python","-I","/x/household_mcp.py"]},
		{"name":"ha","command":["/venv/bin/python","-I","/x/ha_entities.py","http://old:8123"],"disabledTools":["control"]}]}`)
	home := homeAssistant(t)

	out := post[haSettingsDTO](t, g.handleSaveHaSettings, `{"url":"`+home.URL+`/","headers":"Authorization: Bearer secret-token-1234"}`, 200)
	if out.URL != home.URL || out.Headers != "Authorization: Bearer ••••1234" || !answered(out.Failure) || out.CheckedAt == "" || !out.Enabled {
		t.Fatalf("settings = %+v", out)
	}
	cfg := g.pluginHub().allConfig()[1]
	args, _ := haArgsOf(cfg)
	if args.url != home.URL || cfg.Command[0] != "/venv/bin/python" || !cfg.ActsAtOnce || cfg.DisabledTools != nil {
		t.Fatalf("config = %+v", cfg)
	}
	info, err := os.Stat(args.tokenFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("token file %v %v", info, err)
	}

	// The masked line keeps the value; another server is not given it.
	out = post[haSettingsDTO](t, g.handleSaveHaSettings, `{"url":"`+home.URL+`","headers":"Authorization: Bearer ••••1234\nX-Proxy: abc"}`, 200)
	if raw, _ := os.ReadFile(args.tokenFile); string(raw) != "Authorization: Bearer secret-token-1234\nX-Proxy: abc\n" || !answered(out.Failure) {
		t.Fatalf("kept %d bytes, %+v", len(raw), out)
	}
	if got := post[faultAnswer](t, g.handleSaveHaSettings, `{"url":"http://elsewhere:8123","headers":"Authorization: Bearer ••••1234"}`, 422); got.Fault.Code != faultMoved {
		t.Fatalf("fault = %+v", got)
	}

	devices := `{"devices":[{"location":"Nhà tắm","name":"Đèn nhà tắm","entityId":"switch.shower_toilet_top"}]}`
	if out = post[haSettingsDTO](t, g.handleSaveHaDevices, devices, 200); len(out.Devices) != 1 {
		t.Fatalf("devices = %+v", out.Devices)
	}
	if out = post[haSettingsDTO](t, g.handleSwitchHa, `{"enabled":false}`, 200); out.Enabled || len(g.pluginHub().config()) != 1 {
		t.Fatalf("switched off = %+v", out)
	}
	if out = post[haSettingsDTO](t, g.handleSwitchHa, `{"enabled":true}`, 200); !out.Enabled || len(out.Devices) != 1 {
		t.Fatalf("switched on = %+v", out)
	}

	type tried struct{ Failure *serviceFailure }
	if got := post[tried](t, g.handleTryHa, `{"url":"`+home.URL+`","headers":"Authorization: Bearer wrong"}`, 200); got.Failure == nil || got.Failure.Status != 401 {
		t.Fatalf("a wrong token = %+v", got.Failure)
	}
	if out = post[haSettingsDTO](t, g.handleCheckHa, ``, 200); !answered(out.Failure) {
		t.Fatalf("a token tried and not saved is the one kept: %+v", out.Failure)
	}
}

func TestATokenKeptAloneInItsFileIsAHeader(t *testing.T) {
	g := pluginsGateway(t, `{"plugins":[]}`)
	path := filepath.Join(g.configDir, "ha.token")
	if err := os.WriteFile(path, []byte("ey.a-b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := haHeaders(path); !slices.Equal(got, []servicePair{{"Authorization", "Bearer ey.a-b"}}) {
		t.Fatalf("headers = %+v", got)
	}
}

func TestHomeAssistantIsAddedWhenThereIsNone(t *testing.T) {
	g := pluginsGateway(t, `{"plugins":[{"name":"household","command":["/venv/bin/python","-I","/x/household_mcp.py"]}]}`)
	if got := post[faultAnswer](t, g.handleSaveHaDevices, `{"devices":[]}`, 422); got.Fault.Code != faultGone {
		t.Fatalf("devices before an address = %+v", got)
	}
	post[haSettingsDTO](t, g.handleSaveHaSettings, `{"url":"`+homeAssistant(t).URL+`","headers":"Authorization: Bearer secret-token-1234"}`, 200)
	configs := g.pluginHub().allConfig()
	if len(configs) != 2 || configs[1].Name != "ha" || configs[1].Command[0] != "/venv/bin/python" ||
		!strings.HasSuffix(configs[1].Command[2], "services/agent_plugins/ha_entities.py") || !configs[1].ActsAtOnce {
		t.Fatalf("configs = %+v", configs)
	}
	if got := post[faultAnswer](t, g.handleSaveHaSettings, `{"url":"ha:8123"}`, 422); got.Fault.Code != faultAddress {
		t.Fatalf("an address without http:// = %+v", got)
	}
	if got := post[faultAnswer](t, g.handleSaveHaSettings, `{"url":"http://ha:8123","headers":"X-A: b\nnonsense"}`, 422); got.Fault != (serviceFault{Code: faultHeader, Line: 2}) {
		t.Fatalf("a bad line = %+v", got)
	}
}

func TestAToolSwitchedOffIsNeverTheAgents(t *testing.T) {
	cfg := pluginConfig{Name: "notes", DisabledTools: []string{"erase"}}
	search := pluginToolOf(cfg, &mcp.Tool{Name: "search"})
	erase := pluginToolOf(cfg, &mcp.Tool{Name: "erase"})
	listing := pluginToolOf(pluginConfig{Name: "ha"}, &mcp.Tool{Name: "entities", Meta: mcp.Meta{"agent": false}})
	if !search.forAgent() || erase.forAgent() || listing.forAgent() {
		t.Fatalf("for the agent: search %v, erase %v, entities %v", search.forAgent(), erase.forAgent(), listing.forAgent())
	}
}

func TestAPluginListThatCannotBeReadIsNeverWrittenOver(t *testing.T) {
	broken := `{"plugins":[{"name":"notes","command":["notes"]},]}`
	g := pluginsGateway(t, broken)
	post[map[string]any](t, g.handleSaveHaSettings, `{"url":"http://127.0.0.1:1","headers":""}`, http.StatusInternalServerError)
	if raw, _ := os.ReadFile(filepath.Join(g.configDir, "agent-plugins.json")); string(raw) != broken {
		t.Fatalf("written over: %s", raw)
	}
}

func TestTheTokensFileIsTheOwnersAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ha.token")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeHaHeaders(path, []servicePair{{"Authorization", "Bearer x"}}); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode())
	}
}

// Home Assistant answers the gateway, and the plugin that reads it for the
// agent cannot start: "Connected" was a lie.
func TestAPluginThatCannotStartIsSaidOnThePage(t *testing.T) {
	ha := homeAssistant(t)
	g := pluginsGateway(t, `{"plugins":[{"name":"ha","command":["/nowhere/python","-I","ha_entities.py"]}]}`)
	post[map[string]any](t, g.handleSaveHaSettings, `{"url":"`+ha.URL+`","headers":"Authorization: Bearer secret-token-1234"}`, http.StatusOK)
	eventually(t, "the plugin's failure", func() bool {
		got := post[haSettingsDTO](t, g.handleCheckHa, `{}`, http.StatusOK)
		return got.Failure != nil && got.Failure.Code == failPlugin && got.Failure.Detail != ""
	})
}
