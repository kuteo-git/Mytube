package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"
)

const (
	// serviceTextRunes is as much of an answer as the model reads.
	serviceTextRunes = 4000
	serviceBodyBytes = 2 << 20
	// serviceBudget fits the turn's own wait for a tool (agentToolBudget).
	serviceBudget    = 5 * time.Second
	serviceRedirects = 5
)

// serviceReply is a service's answer as words. Cut is whether it was longer
// than the model reads.
type serviceReply struct {
	Text string
	Cut  bool
}

// serviceFailure is why a service did not answer, worded by the page.
type serviceFailure struct {
	Code string `json:"code"`
	// Status is the HTTP status it answered with; 0 when it did not.
	Status int `json:"status,omitempty"`
	// Detail is the server's own words, or the blank it needs.
	Detail string `json:"detail,omitempty"`
}

func (f serviceFailure) Error() string {
	switch f.Code {
	case failStatus:
		return fmt.Sprintf("it answered %d: %s", f.Status, f.Detail)
	case failNeeds:
		return fmt.Sprintf("it needs %q", f.Detail)
	case failTimeout:
		return "it did not answer in time"
	case failPlugin:
		return "its plugin did not start: " + f.Detail
	}
	return "it could not be reached: " + f.Detail
}

const (
	failStatus      = "status"
	failTimeout     = "timeout"
	failUnreachable = "unreachable"
	failNeeds       = "needs"
	// failPlugin: it answers, and what reads it for the agent does not start.
	failPlugin = "plugin"
)

func failureOf(err error) serviceFailure {
	var f serviceFailure
	if errors.As(err, &f) {
		return f
	}
	var needs errServiceNeeds
	if errors.As(err, &needs) {
		return serviceFailure{Code: failNeeds, Detail: needs.blank}
	}
	return serviceFailure{Code: failUnreachable, Detail: clip(err.Error(), 200)}
}

// serviceClient asks services. next is the way out, http.DefaultTransport
// when nil.
type serviceClient struct{ next http.RoundTripper }

func (c serviceClient) ask(ctx context.Context, s agentService, args map[string]string) (serviceReply, error) {
	address, err := s.address(args)
	if err != nil {
		return serviceReply{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, serviceBudget)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return serviceReply{}, serviceFailure{Code: failUnreachable, Detail: "not a web address"}
	}
	// Some sites answer 403 to a client that is not a browser.
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Accept", "application/json, text/plain, text/html;q=0.9, */*;q=0.5")
	for _, p := range s.Headers {
		req.Header.Set(p.Name, p.Value)
	}
	client := http.Client{Transport: c.next, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) > serviceRedirects {
			return errors.New("too many redirects")
		}
		// Sent on by its own server, the request takes the keys nowhere else:
		// not in its headers, nor in the address it came from.
		next.Header.Del("Referer")
		if !sameOrigin(next.URL, req.URL) {
			for _, p := range s.Headers {
				next.Header.Del(p.Name)
			}
		}
		return nil
	}}
	hidden := func(text string) string {
		for _, secret := range s.secrets() {
			text = strings.NewReplacer(secret, "…", url.QueryEscape(secret), "…").Replace(text)
		}
		return text
	}
	resp, err := client.Do(req)
	if err != nil {
		// Its words carry the whole address, and the key in it.
		var at *url.Error
		if errors.As(err, &at) {
			err = at.Err
		}
		if ctx.Err() != nil {
			return serviceReply{}, serviceFailure{Code: failTimeout}
		}
		return serviceReply{}, serviceFailure{Code: failUnreachable, Detail: clip(hidden(err.Error()), 200)}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, serviceBodyBytes))
	if ctx.Err() != nil {
		return serviceReply{}, serviceFailure{Code: failTimeout}
	}
	if err != nil {
		return serviceReply{}, serviceFailure{Code: failUnreachable, Detail: "the answer broke off"}
	}
	text := hidden(readable(body, resp.Header.Get("Content-Type")))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return serviceReply{}, serviceFailure{Code: failStatus, Status: resp.StatusCode, Detail: clip(oneLine(text), 200)}
	}
	return serviceReply{Text: clip(text, serviceTextRunes), Cut: len([]rune(text)) > serviceTextRunes}, nil
}

// check asks a service with its blanks empty, to know whether it answers. One
// that answers it needs them does.
func (c serviceClient) check(ctx context.Context, s agentService) error {
	args := map[string]string{"date": time.Now().In(vietnamTime).Format(time.DateOnly)}
	_, err := c.ask(ctx, s, args)
	var f serviceFailure
	if errors.As(err, &f) && len(s.blanks()) > 0 && (f.Status == http.StatusBadRequest || f.Status == http.StatusUnprocessableEntity) {
		return nil
	}
	return err
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

// readable is an answer as words: JSON without its spaces, a page without its
// markup, anything else as it is.
func readable(body []byte, contentType string) string {
	if json.Valid(body) {
		var b bytes.Buffer
		if json.Compact(&b, body) == nil {
			return unescapedJSON(b.Bytes())
		}
	}
	kind := http.DetectContentType(body)
	decoded, err := charset.NewReader(bytes.NewReader(body), contentType)
	if err == nil {
		if all, err := io.ReadAll(decoded); err == nil {
			body = all
		}
	}
	if strings.Contains(contentType, "html") || strings.HasPrefix(kind, "text/html") {
		return pageText(body)
	}
	if !strings.HasPrefix(kind, "text/") {
		return "(" + kind + ", not words)"
	}
	return strings.TrimSpace(string(body))
}

// unescapedJSON writes "Âm" as Âm: Python's servers escape every
// Vietnamese letter, six characters for one.
func unescapedJSON(raw []byte) string {
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if !bytes.Contains(raw, []byte(`\u`)) || d.Decode(&v) != nil {
		return string(raw)
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if e.Encode(v) != nil {
		return string(raw)
	}
	return strings.TrimSpace(b.String())
}

// pageText is what a page says, without its menus and scripts; with its menus
// when that leaves nothing.
func pageText(body []byte) string {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return ""
	}
	if text := nodeText(doc, false); text != "" {
		return text
	}
	return nodeText(doc, true)
}

func nodeText(n *html.Node, menus bool) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			return
		}
		lines := false
		if n.Type == html.ElementNode {
			switch n.DataAtom {
			case atom.Script, atom.Style, atom.Noscript, atom.Svg, atom.Template, atom.Iframe:
				return
			case atom.Nav, atom.Header, atom.Footer:
				if !menus {
					return
				}
				lines = true
			case atom.Br, atom.P, atom.Div, atom.Li, atom.Tr, atom.H1, atom.H2, atom.H3, atom.H4, atom.Section, atom.Article, atom.Title, atom.Ul, atom.Table:
				lines = true
			case atom.Td, atom.Th, atom.Span, atom.A:
				b.WriteByte(' ')
			}
		}
		if lines {
			b.WriteByte('\n')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if lines {
			b.WriteByte('\n')
		}
	}
	walk(n)
	var out []string
	for line := range strings.SplitSeq(b.String(), "\n") {
		if line = oneLine(line); line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// lanTransport asks through a Python child what macOS refuses this binary:
// started by launchd, the gateway is told "no route to host" for every
// address of the house, and a Python it starts is not. A service on this
// machine or on the internet never needs it.
type lanTransport struct {
	next http.RoundTripper
	// command starts services/agent_plugins/lan_get.py.
	command []string
}

func (t lanTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(req)
	if !errors.Is(err, syscall.EHOSTUNREACH) || req.Method != http.MethodGet {
		return resp, err
	}
	headers := map[string]string{}
	for k := range req.Header {
		headers[k] = req.Header.Get(k)
	}
	// On its input, never its command line, which every program can read.
	ask, _ := json.Marshal(map[string]any{"url": req.URL.String(), "headers": headers, "limit": serviceBodyBytes})
	cmd := exec.CommandContext(req.Context(), t.command[0], t.command[1:]...)
	cmd.Stdin = bytes.NewReader(ask)
	out, runErr := cmd.Output()
	var got struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
		Error   string            `json:"error"`
	}
	if runErr != nil || json.Unmarshal(out, &got) != nil {
		return nil, err
	}
	if got.Error != "" {
		return nil, errors.New(got.Error)
	}
	body, _ := base64.StdEncoding.DecodeString(got.Body)
	header := http.Header{}
	for k, v := range got.Headers {
		header.Set(k, v)
	}
	return &http.Response{StatusCode: got.Status, Header: header, Body: io.NopCloser(bytes.NewReader(body)), Request: req}, nil
}
