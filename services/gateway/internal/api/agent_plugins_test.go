package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestFakePlugin is not a test: it is the plugin the tests below start, this
// binary run again as an MCP server on stdin and stdout.
func TestFakePlugin(t *testing.T) {
	name := os.Getenv("MYTUBE_FAKE_PLUGIN")
	if name == "" {
		t.Skip("started by the tests below")
	}
	server := mcp.NewServer(&mcp.Implementation{Name: name, Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "tool"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: name + " answers"}}}, nil, nil
	})
	_ = server.Run(context.Background(), &mcp.StdioTransport{})
	os.Exit(0)
}

// fakePlugin is a plugin's config line, ready after that many seconds.
func fakePlugin(name string, seconds float64) string {
	return fmt.Sprintf(`{"name":%q,"command":["/bin/sh","-c","sleep %v; MYTUBE_FAKE_PLUGIN=%s exec '%s' -test.run='^TestFakePlugin$'"]}`,
		name, seconds, name, os.Args[0])
}

func hubOf(t *testing.T, plugins string) *pluginHub {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agent-plugins.json"), []byte(`{"plugins":[`+plugins+`]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newPluginHub(dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, s := range h.sessions {
			_ = s.Close()
		}
	})
	return h
}

func wires(tools []pluginTool) []string {
	var out []string
	for _, t := range tools {
		out = append(out, t.wire)
	}
	slices.Sort(out)
	return out
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal(what)
}

// 2026-12-26: two plugins slow to start on a busy disk held every question
// for 26 seconds, and the television gave up at ten.
func TestAQuestionDoesNotWaitForASlowPlugin(t *testing.T) {
	h := hubOf(t, fakePlugin("slow", 4)+","+fakePlugin("quick", 0))
	started := time.Now()
	first := wires(h.list(t.Context()))
	if took := time.Since(started); took > 2*time.Second {
		t.Fatalf("the question waited %v for a plugin", took)
	}
	if !slices.Equal(first, []string{"quick_tool"}) {
		t.Fatalf("tools = %v: the plugin that answered is left out for the one that did not", first)
	}
	eventually(t, "the slow plugin is never offered", func() bool {
		return slices.Equal(wires(h.list(t.Context())), []string{"quick_tool", "slow_tool"})
	})
}

func TestToolsAlreadyKnownAreOfferedWhileTheyAreListedAgain(t *testing.T) {
	h := hubOf(t, fakePlugin("home", 0))
	eventually(t, "the plugin is never offered", func() bool { return len(h.list(t.Context())) == 1 })
	h.mu.Lock()
	session := h.sessions["home"]
	h.mu.Unlock()
	h.drop("home", session)
	started := time.Now()
	if got := wires(h.list(t.Context())); !slices.Equal(got, []string{"home_tool"}) {
		t.Fatalf("tools = %v after a plugin was dropped", got)
	}
	if took := time.Since(started); took > 200*time.Millisecond {
		t.Fatalf("waited %v for tools already known", took)
	}
	text, err := h.call(t.Context(), h.list(t.Context())[0], nil)
	if err != nil || text != "home answers" {
		t.Fatalf("call = %q %v: the plugin is started again for it", text, err)
	}
}

func TestAPluginSwitchedOffWhileStartingIsNeverOffered(t *testing.T) {
	h := hubOf(t, fakePlugin("home", 1.5))
	h.list(t.Context())
	if err := h.update("home", func(f *pluginsFile) error { f.Plugins[0].Disabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if got := h.list(t.Context()); len(got) != 0 {
		t.Fatalf("tools = %v", wires(got))
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.sessions) != 0 {
		t.Fatal("a plugin switched off was kept running")
	}
}

func TestAPluginThatCannotStartIsSaidAndTriedAgain(t *testing.T) {
	h := hubOf(t, `{"name":"broken","command":["/nonexistent/plugin"]},`+fakePlugin("home", 0))
	eventually(t, "the plugin beside it is never offered", func() bool {
		return slices.Equal(wires(h.list(t.Context())), []string{"home_tool"})
	})
	eventually(t, "nothing says why it is missing", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.failed["broken"] != ""
	})
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failed["broken"] == "" || time.Until(h.freshUntil) > pluginRetry {
		t.Fatalf("failed = %v, listed again in %v", h.failed, time.Until(h.freshUntil))
	}
}

// slowListing takes a while to say which plugins there are.
type slowListing struct{ *fakeTools }

func (s slowListing) plugins(context.Context) []pluginTool {
	time.Sleep(300 * time.Millisecond)
	return nil
}

type budgetBrain struct {
	*fakeBrain
	left time.Duration
}

func (b *budgetBrain) choose(ctx context.Context, m []chatMessage, s []toolSchema) (toolReply, error) {
	end, _ := ctx.Deadline()
	b.left = time.Until(end)
	return b.fakeBrain.choose(ctx, m, s)
}

func TestTheModelsBudgetStartsAfterThePluginsAreListed(t *testing.T) {
	brain := &budgetBrain{fakeBrain: &fakeBrain{}}
	runAgentV2(t.Context(), agentQuestion{Question: "nhạc gì hay", Now: time.Now()}, slowListing{&fakeTools{}}, brain, func(agentEvent) {})
	if brain.left < agentChooseBudget-200*time.Millisecond {
		t.Fatalf("the model was left %v of %v", brain.left, agentChooseBudget)
	}
}
