package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// webResult is one hit of the router's web search, as much as the answer
// reads of it.
type webResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
}

// chatClient is the agent's way out to the model and the web: an interface so
// the agent is tested without either.
type chatClient interface {
	complete(ctx context.Context, cfg translateConfig, messages []chatMessage, maxTokens int) (string, error)
	search(ctx context.Context, cfg translateConfig, query string) ([]webResult, error)
	// choose is one call that may answer with tool calls.
	choose(ctx context.Context, cfg translateConfig, messages []chatMessage, tools []toolSchema, think, maxTokens int) (toolReply, error)
	// stream is one call whose answer arrives in pieces, each handed to
	// onDelta as it comes. It returns the model that answered.
	stream(ctx context.Context, cfg translateConfig, messages []chatMessage, think, maxTokens int, onDelta func(string)) (string, error)
}

// toolSchema is one tool as the OpenAI chat API declares it.
type toolSchema struct {
	Type     string       `json:"type"`
	Function toolFunction `json:"function"`
}

type toolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// toolCall is one call the model asked for, its arguments as JSON.
type toolCall struct {
	Name string
	Args string
}

// toolReply is a choose call's answer: words, calls, or both.
type toolReply struct {
	Content string
	Calls   []toolCall
	// The model that answered: the combo falls back to one that may not
	// call tools.
	Model string
}

// modelBody is a chat request's common fields. think > 0 lets the model think
// with that many tokens: a thinking model takes no temperature and needs the
// budget on top of the answer's.
func modelBody(cfg translateConfig, messages []chatMessage, think, maxTokens int) map[string]any {
	body := map[string]any{"model": cfg.Model, "messages": messages, "max_tokens": maxTokens}
	if think > 0 {
		body["thinking"] = map[string]any{"type": "enabled", "budget_tokens": think}
		body["max_tokens"] = maxTokens + think
		return body
	}
	body["temperature"] = 0.3
	// Haiku 5.5 thinks unless told not to, and spent the whole budget on it:
	// an empty answer every time. DeepSeek, the combo's fallback, ignores it.
	body["thinking"] = map[string]string{"type": "disabled"}
	return body
}

type httpChat struct{ client *http.Client }

// chatClient has no timeout of its own: every call is made under a context
// that carries the agent's budget for that step.
func (g *Gateway) chatClient() chatClient { return httpChat{client: g.streamClient} }

// providerRequest is a JSON POST to the provider's path.
func providerRequest(ctx context.Context, cfg translateConfig, path string, body any) (*http.Request, error) {
	url := providerURL(cfg.BaseURL, path)
	if url == "" {
		return nil, fmt.Errorf("no base url")
	}
	blob, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(blob))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	return req, nil
}

func (h httpChat) post(ctx context.Context, cfg translateConfig, path string, body any, out any) error {
	req, err := providerRequest(ctx, cfg, path, body)
	if err != nil {
		return err
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned %d: %s", path, resp.StatusCode, strings.TrimSpace(string(raw[:min(len(raw), 200)])))
	}
	return json.Unmarshal(raw, out)
}

func (h httpChat) complete(ctx context.Context, cfg translateConfig, messages []chatMessage, maxTokens int) (string, error) {
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := h.post(ctx, cfg, "chat/completions", modelBody(cfg, messages, 0, maxTokens), &out); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("the model returned no choice")
	}
	return out.Choices[0].Message.Content, nil
}

// search asks the router's web search. Only the plain web kind: OmniRoute's
// free fallback (duckduckgo-free) refuses `search_type: news` outright.
func (h httpChat) search(ctx context.Context, cfg translateConfig, query string) ([]webResult, error) {
	var out struct {
		Results []webResult `json:"results"`
	}
	if err := h.post(ctx, cfg, "search", map[string]any{"query": query, "max_results": 6}, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

func (h httpChat) choose(ctx context.Context, cfg translateConfig, messages []chatMessage, tools []toolSchema, think, maxTokens int) (toolReply, error) {
	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	body := modelBody(cfg, messages, think, maxTokens)
	body["tools"] = tools
	body["tool_choice"] = "auto"
	body["stream"] = false
	if err := h.post(ctx, cfg, "chat/completions", body, &out); err != nil {
		return toolReply{}, err
	}
	if len(out.Choices) == 0 {
		return toolReply{}, fmt.Errorf("the model returned no choice")
	}
	m := out.Choices[0].Message
	reply := toolReply{Content: strings.TrimSpace(m.Content), Model: out.Model}
	for _, c := range m.ToolCalls {
		reply.Calls = append(reply.Calls, toolCall{Name: c.Function.Name, Args: c.Function.Arguments})
	}
	return reply, nil
}

// stream reads the router's server-sent events: one "data:" line per piece,
// "data: [DONE]" at the end.
func (h httpChat) stream(ctx context.Context, cfg translateConfig, messages []chatMessage, think, maxTokens int, onDelta func(string)) (string, error) {
	body := modelBody(cfg, messages, think, maxTokens)
	body["stream"] = true
	req, err := providerRequest(ctx, cfg, "chat/completions", body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := h.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 400))
		return "", fmt.Errorf("chat/completions returned %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return readEvents(resp.Body, onDelta)
}

// readEvents hands each piece of a streamed answer to onDelta.
func readEvents(r io.Reader, onDelta func(string)) (string, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	model := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			return model, nil
		}
		var piece struct {
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(data), &piece) != nil {
			continue
		}
		if piece.Error != nil {
			return model, fmt.Errorf("stream error: %s", piece.Error.Message)
		}
		if piece.Model != "" {
			model = piece.Model
		}
		for _, c := range piece.Choices {
			if c.Delta.Content != "" {
				onDelta(c.Delta.Content)
			}
		}
	}
	return model, scanner.Err()
}
