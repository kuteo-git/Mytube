package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Plugins: MCP servers the agent may ask, declared in data/agent-plugins.json.
//
//	{"plugins": [
//	  {"name": "household", "command": ["/path/python", "-I", "/path/household_mcp.py"]},
//	  {"name": "ha", "command": ["/path/python", "-I", "services/agent_plugins/http_bridge.py",
//	   "http://10.25.113.113:8123/api/mcp", "/path/data/plugins/ha.token"]}
//	]}
//
// A server on the LAN goes through http_bridge.py: macOS refuses this
// launchd-started binary the local network ("no route to host"), and allows
// the Python child. "url" + "tokenFile" connect directly, for a server on
// this machine.
//
// A tool that only reads runs at once. A tool that changes something (a
// light, a speaker) is kept as the turn's pending action, the answer asks
// the person, and it runs only when their next message says yes
// (confirm_action) — unless its plugin says "actsAtOnce", as the
// household's Home Assistant does: "bật đèn" turns the light on, as the R1
// does, with no "nhé?" (2026-12-20). Read-only is the server's own
// readOnlyHint, or the config's readOnly list for a server that marks
// nothing.
//
// The token file is read at connect time and is never logged or sent to the
// model; it lives under data/ with mode 0600.

const (
	pluginConnectBudget = 8 * time.Second
	// The tool list is asked again after this, so a plugin added or a server
	// restarted is found without restarting the gateway.
	pluginToolsFresh = 10 * time.Minute
	// pluginRetry is how soon a plugin that did not answer is tried again:
	// until then questions go on without it instead of each waiting out
	// its connect.
	pluginRetry = time.Minute
	// A plugin's answer read by the model is cut here.
	pluginTextLimit = 4000
)

type pluginConfig struct {
	Name      string   `json:"name"`
	Command   []string `json:"command,omitempty"`
	URL       string   `json:"url,omitempty"`
	TokenFile string   `json:"tokenFile,omitempty"`
	ReadOnly  []string `json:"readOnly,omitempty"`
	// ActsAtOnce runs a tool that changes something without asking first.
	ActsAtOnce bool `json:"actsAtOnce,omitempty"`
	Disabled   bool `json:"disabled,omitempty"`
	// DisabledTools are tools the agent is not given (Settings → Search).
	DisabledTools []string `json:"disabledTools,omitempty"`
}

type pluginsFile struct {
	Plugins []pluginConfig `json:"plugins"`
}

// pluginTool is one tool of one plugin, as the model sees it.
type pluginTool struct {
	plugin, tool string
	// wire is the name the model calls: "<plugin>_<tool>".
	wire        string
	description string
	schema      map[string]any
	readOnly    bool
	actsAtOnce  bool
	// hidden is a tool for the settings page, never the model's: the
	// plugin says so with _meta {"agent": false}.
	hidden bool
	// off is a tool switched off in Settings.
	off bool
}

// forAgent is a tool the model is given.
func (t pluginTool) forAgent() bool { return !t.hidden && !t.off }

// asks is a tool that changes something and waits for a yes first.
func (t pluginTool) asks() bool { return !t.readOnly && !t.actsAtOnce }

type pluginHub struct {
	configDir string
	logger    *slog.Logger

	mu       sync.Mutex
	sessions map[string]*mcp.ClientSession
	// tools is every connected plugin's tools, hidden and switched off
	// included; list hands the agent the rest.
	tools []pluginTool
	// failed is why a plugin did not answer when last asked.
	failed map[string]string
	// freshUntil is when the tools are listed again: sooner when a plugin
	// did not answer. Zero until the first listing and after a drop.
	freshUntil time.Time
}

func newPluginHub(configDir string, logger *slog.Logger) *pluginHub {
	return &pluginHub{configDir: configDir, logger: logger,
		sessions: map[string]*mcp.ClientSession{}, failed: map[string]string{}}
}

func (h *pluginHub) configPath() string { return filepath.Join(h.configDir, "agent-plugins.json") }

func (h *pluginHub) readConfig() pluginsFile {
	var f pluginsFile
	raw, err := os.ReadFile(h.configPath())
	if err != nil {
		return f
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		h.logger.Warn("agent plugins: unreadable config", "err", err)
	}
	return f
}

// allConfig is every plugin that can be started, switched on or not.
func (h *pluginHub) allConfig() []pluginConfig {
	var out []pluginConfig
	for _, p := range h.readConfig().Plugins {
		if p.Name != "" && (len(p.Command) > 0 || p.URL != "") {
			out = append(out, p)
		}
	}
	return out
}

// config is the plugins switched on.
func (h *pluginHub) config() []pluginConfig {
	var out []pluginConfig
	for _, p := range h.allConfig() {
		if !p.Disabled {
			out = append(out, p)
		}
	}
	return out
}

// update changes the config file and starts the named plugin again, so it
// reads its new arguments and the tools are listed afresh.
func (h *pluginHub) update(name string, change func(*pluginsFile) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	f := h.readConfig()
	if err := change(&f); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := h.configPath() + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, h.configPath()); err != nil {
		return err
	}
	if s, ok := h.sessions[name]; ok {
		_ = s.Close()
		delete(h.sessions, name)
	}
	h.freshUntil = time.Time{}
	return nil
}

// list is every plugin's tools, connecting to any not yet connected. A plugin
// that does not answer is left out of this question and tried again on the
// next.
func (h *pluginHub) list(ctx context.Context) []pluginTool {
	var out []pluginTool
	for _, t := range h.listAll(ctx) {
		if t.forAgent() {
			out = append(out, t)
		}
	}
	return out
}

// listAll is every connected plugin's tools, and why the others did not answer.
func (h *pluginHub) listAll(ctx context.Context) []pluginTool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if time.Now().Before(h.freshUntil) {
		return h.tools
	}
	var tools []pluginTool
	fresh := pluginToolsFresh
	for _, cfg := range h.config() {
		session, err := h.sessionLocked(ctx, cfg)
		if err != nil {
			h.logger.Warn("agent plugin unavailable", "plugin", cfg.Name, "err", err)
			h.failed[cfg.Name] = clip(err.Error(), 200)
			fresh = pluginRetry
			continue
		}
		listCtx, cancel := context.WithTimeout(ctx, pluginConnectBudget)
		res, err := session.ListTools(listCtx, &mcp.ListToolsParams{})
		cancel()
		if err != nil {
			h.logger.Warn("agent plugin tools", "plugin", cfg.Name, "err", err)
			h.failed[cfg.Name] = clip(err.Error(), 200)
			h.dropLocked(cfg.Name, session)
			fresh = pluginRetry
			continue
		}
		delete(h.failed, cfg.Name)
		for _, t := range res.Tools {
			tools = append(tools, pluginToolOf(cfg, t))
		}
	}
	h.tools, h.freshUntil = tools, time.Now().Add(fresh)
	return tools
}

func pluginToolOf(cfg pluginConfig, t *mcp.Tool) pluginTool {
	schema, _ := t.InputSchema.(map[string]any)
	if schema == nil {
		// The SDK may hand the schema back as raw JSON.
		if raw, err := json.Marshal(t.InputSchema); err == nil {
			_ = json.Unmarshal(raw, &schema)
		}
	}
	readOnly := slices.Contains(cfg.ReadOnly, t.Name) || (t.Annotations != nil && t.Annotations.ReadOnlyHint)
	return pluginTool{
		plugin: cfg.Name, tool: t.Name, wire: pluginWireName(cfg.Name, t.Name),
		description: t.Description, schema: schema, readOnly: readOnly,
		actsAtOnce: cfg.ActsAtOnce,
		hidden:     t.Meta["agent"] == false,
		off:        slices.Contains(cfg.DisabledTools, t.Name),
	}
}

var pluginNameUnsafe = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

// pluginWireName is a name every model's tool calling accepts: letters,
// digits, _ and -, at most 64.
func pluginWireName(plugin, tool string) string {
	name := pluginNameUnsafe.ReplaceAllString(plugin+"_"+tool, "_")
	if len(name) > 64 {
		name = name[:64]
	}
	return name
}

func (h *pluginHub) sessionLocked(ctx context.Context, cfg pluginConfig) (*mcp.ClientSession, error) {
	if s, ok := h.sessions[cfg.Name]; ok {
		return s, nil
	}
	var transport mcp.Transport
	switch {
	case len(cfg.Command) > 0:
		// Not tied to the request: the server outlives the question.
		transport = &mcp.CommandTransport{Command: exec.Command(cfg.Command[0], cfg.Command[1:]...)}
	default:
		client := &http.Client{Timeout: 30 * time.Second}
		if cfg.TokenFile != "" {
			raw, err := os.ReadFile(filepath.Join(h.configDir, cfg.TokenFile))
			if err != nil {
				return nil, fmt.Errorf("token file: %w", err)
			}
			client.Transport = bearer{token: strings.TrimSpace(string(raw)), next: http.DefaultTransport}
		}
		transport = &mcp.StreamableClientTransport{Endpoint: cfg.URL, HTTPClient: client, MaxRetries: -1}
	}
	connectCtx, cancel := context.WithTimeout(context.Background(), pluginConnectBudget)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "mytube-agent", Version: "1"}, nil)
	session, err := client.Connect(connectCtx, transport, nil)
	if err != nil {
		return nil, err
	}
	h.sessions[cfg.Name] = session
	return session, nil
}

// dropLocked closes a plugin's session after it failed, unless another
// request has already replaced it, and lists the tools again next time.
func (h *pluginHub) dropLocked(name string, failed *mcp.ClientSession) {
	if s, ok := h.sessions[name]; ok && s == failed {
		_ = s.Close()
		delete(h.sessions, name)
	}
	h.freshUntil = time.Time{}
}

// call runs one plugin tool and returns its words, cut to what the model reads.
func (h *pluginHub) call(ctx context.Context, t pluginTool, args json.RawMessage) (string, error) {
	text, err := h.callWhole(ctx, t, args)
	if err != nil {
		return "", err
	}
	return clip(text, pluginTextLimit), nil
}

// callWhole runs one plugin tool and returns all its words: the settings
// page reads a list longer than the model would.
func (h *pluginHub) callWhole(ctx context.Context, t pluginTool, args json.RawMessage) (string, error) {
	h.mu.Lock()
	cfg, ok := h.configNamed(t.plugin)
	var session *mcp.ClientSession
	var err error
	if ok {
		session, err = h.sessionLocked(ctx, cfg)
	}
	h.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("no plugin %q", t.plugin)
	}
	if err != nil {
		return "", err
	}
	var arguments map[string]any
	if len(args) > 0 {
		_ = json.Unmarshal(args, &arguments)
	}
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: t.tool, Arguments: arguments})
	if err != nil {
		h.mu.Lock()
		h.dropLocked(t.plugin, session)
		h.mu.Unlock()
		return "", err
	}
	var b strings.Builder
	for _, c := range res.Content {
		if text, ok := c.(*mcp.TextContent); ok {
			b.WriteString(text.Text)
			b.WriteByte('\n')
		}
	}
	out := strings.TrimSpace(b.String())
	if res.IsError {
		return "", fmt.Errorf("%s", clip(out, pluginTextLimit))
	}
	return out, nil
}

func (h *pluginHub) configNamed(name string) (pluginConfig, bool) {
	for _, c := range h.config() {
		if c.Name == name {
			return c, true
		}
	}
	return pluginConfig{}, false
}

type bearer struct {
	token string
	next  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(r)
}

// agentPending is a plugin action waiting for the person's yes.
type agentPending struct {
	Tool  string    `json:"tool"`
	Args  string    `json:"args"`
	Asked time.Time `json:"asked"`
}

// agentPendingLife is how long an action waits for a yes: a "có" days
// later starts another question.
const agentPendingLife = 5 * time.Minute

// pluginAgentTools turns plugin tools into the agent's tools. A tool that
// changes something returns its action as pending instead of running.
func pluginAgentTools(tools []pluginTool) []agentTool {
	out := make([]agentTool, 0, len(tools))
	for _, t := range tools {
		props, _ := t.schema["properties"].(map[string]any)
		if props == nil {
			props = map[string]any{}
		}
		var required []string
		if req, ok := t.schema["required"].([]any); ok {
			for _, r := range req {
				if s, ok := r.(string); ok {
					required = append(required, s)
				}
			}
		}
		description := t.description
		if t.asks() {
			description += " (Changes something at home: it runs only after the person says yes.)"
		}
		out = append(out, agentTool{
			name: t.wire, description: description, properties: props, required: required,
			looksAtHome: t.readOnly, changesHome: !t.readOnly,
			run: func(ctx context.Context, env agentEnv, args json.RawMessage) toolResult {
				if t.asks() {
					return toolResult{
						Text:    fmt.Sprintf("%s was NOT done yet: it changes something at home. Ask the person to confirm (yes or no) in one short sentence.", t.wire),
						Pending: &agentPending{Tool: t.wire, Args: string(args), Asked: env.q.Now},
					}
				}
				text, err := env.src.runPlugin(ctx, t.wire, args)
				if err != nil {
					return toolResult{Text: t.wire + " failed: " + clip(err.Error(), 200)}
				}
				return toolResult{Text: t.wire + " says:\n" + text}
			},
		})
	}
	return out
}

// confirmTool runs the actions the last turn asked about, when the
// person's message says yes. It takes them from the store first, so each
// runs once whatever happens to this turn.
func confirmTool(actions []agentPending) agentTool {
	var asked []string
	for _, p := range actions {
		asked = append(asked, p.Tool+" "+p.Args)
	}
	return agentTool{
		name: "confirm_action",
		description: fmt.Sprintf("The person said YES to what you asked about last turn (%s): run it now. "+
			"Only when their latest message agrees (\"ừ\", \"ok\", \"làm đi\", \"có\" on its own); never otherwise.", strings.Join(asked, "; ")),
		properties: map[string]any{},
		run: func(ctx context.Context, env agentEnv, _ json.RawMessage) toolResult {
			taken, ok := env.src.takePending()
			if !ok {
				return toolResult{Text: "Nothing is waiting for a yes any more: it was done already or asked too long ago. Ask again what they want."}
			}
			var said []string
			for _, p := range taken {
				text, err := env.src.runPlugin(ctx, p.Tool, json.RawMessage(p.Args))
				if err != nil {
					said = append(said, p.Tool+" failed: "+clip(err.Error(), 200))
					continue
				}
				said = append(said, p.Tool+" was done. It says:\n"+text)
			}
			return toolResult{Text: strings.Join(said, "\n")}
		},
	}
}

// pendingOf is the actions the last turn left waiting, if it was the last
// turn and asked less than agentPendingLife ago.
func pendingOf(records []agentRecord, now time.Time) ([]agentPending, bool) {
	if len(records) == 0 {
		return nil, false
	}
	actions := records[len(records)-1].Actions
	if len(actions) == 0 || now.Sub(actions[0].Asked) > agentPendingLife {
		return nil, false
	}
	return actions, true
}
