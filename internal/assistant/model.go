// Package assistant is KubeBound's AI assistant: a chat with a model
// behind an OpenAI-compatible endpoint that can look things up in KubeBound and prepare actions as confirm cards.
// Every tool is a call to KubeBound's own API with the asking user's credentials, so it can see and do only what
// that user can; nothing is changed until the user presses Confirm in the browser.
package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"
)

// Config is stored in the settings table (key "assistant"); the API key only encrypted.
type Config struct {
	Enabled        bool   `json:"enabled"`
	Endpoint       string `json:"endpoint"` // e.g. https://llm.example.com/v1
	Model          string `json:"model"`
	KeyEnc         string `json:"keyEnc,omitempty"`
	TimeoutSeconds int    `json:"timeoutSeconds"` // per model call
}

// Validate checks what an admin entered.
func (c Config) Validate() error {
	if c.Endpoint == "" && !c.Enabled {
		return nil
	}
	if !strings.HasPrefix(c.Endpoint, "https://") && !strings.HasPrefix(c.Endpoint, "http://") {
		return errors.New("endpoint must start with https:// or http:// (for example https://llm.example.com/v1)")
	}
	if strings.TrimSpace(c.Model) == "" {
		return errors.New("model is required (the name the endpoint knows it by)")
	}
	if c.TimeoutSeconds < 5 || c.TimeoutSeconds > 600 {
		return errors.New("timeout must be between 5 and 600 seconds")
	}
	return nil
}

// Message is one chat message in the OpenAI format.
type Message struct {
	Role       string     `json:"role"` // system, user, assistant, tool
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall is the model asking to run one tool.
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// ToolDef describes one tool to the model.
type ToolDef struct {
	Type     string `json:"type"` // "function"
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

// MaxTokens caps one model reply, so a model that keeps writing is cut off instead of using the whole timeout.
const MaxTokens = 4096

// QuestionBudget is the time one question may take in all: three model calls' worth, at most 10 minutes.
func QuestionBudget(perCall time.Duration) time.Duration {
	return min(3*perCall, 10*time.Minute)
}

// Model talks to one OpenAI-compatible endpoint.
type Model struct {
	Endpoint, Name, Key string
	Timeout             time.Duration
	client              *http.Client
}

// NewModel builds a client whose connections refuse KubeBound's own machine and link-local addresses.
func NewModel(endpoint, name, key string, timeout time.Duration) *Model {
	return &Model{Endpoint: strings.TrimRight(endpoint, "/"), Name: name, Key: key, Timeout: timeout, client: guardedClient(false)}
}

// ErrBlockedAddress: the endpoint resolves to an address the assistant may not call.
var ErrBlockedAddress = errors.New("the endpoint is this machine (loopback) or a link-local address (e.g. cloud metadata); use the model server's own address")

// guardedClient checks the address actually dialled (after DNS), so a name cannot be re-pointed at a blocked
// address between a check and the call. allowLoopback is only for tests.
func guardedClient(allowLoopback bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip := net.ParseIP(host)
		if ip == nil {
			return ErrBlockedAddress
		}
		if blockedIP(ip, allowLoopback) {
			return ErrBlockedAddress
		}
		return nil
	}}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil // the model server is called directly
	transport.DialContext = dialer.DialContext
	return &http.Client{Transport: transport}
}

func blockedIP(ip net.IP, allowLoopback bool) bool {
	if ip.IsLoopback() || ip.IsUnspecified() {
		return !allowLoopback
	}
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast()
}

// Reply is the model's answer to one request.
type Reply struct {
	Content   string
	ToolCalls []ToolCall
}

// Complete sends the messages (and tools) and returns the first choice.
func (m *Model) Complete(ctx context.Context, messages []Message, tools []ToolDef) (Reply, error) {
	body := map[string]any{"model": m.Name, "messages": messages, "max_tokens": MaxTokens}
	if len(tools) > 0 {
		body["tools"] = tools
		body["tool_choice"] = "auto"
	}
	raw, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(ctx, m.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.Endpoint+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return Reply{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if m.Key != "" {
		req.Header.Set("Authorization", "Bearer "+m.Key)
	}
	resp, err := m.client.Do(req)
	if err != nil {
		if errors.Is(err, ErrBlockedAddress) {
			return Reply{}, ErrBlockedAddress
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return Reply{}, fmt.Errorf("the model did not answer within %s", m.Timeout)
		}
		return Reply{}, fmt.Errorf("model endpoint not reachable: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return Reply{}, fmt.Errorf("model endpoint answered %d: %s", resp.StatusCode, firstLine(string(data), 200))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content   *string    `json:"content"`
				ToolCalls []ToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &out); err != nil || len(out.Choices) == 0 {
		return Reply{}, fmt.Errorf("the endpoint's answer is not an OpenAI-style chat completion: %s", firstLine(string(data), 200))
	}
	msg := out.Choices[0].Message
	content := ""
	if msg.Content != nil {
		content = stripThinking(*msg.Content)
	}
	return Reply{Content: content, ToolCalls: msg.ToolCalls}, nil
}

// stripThinking removes a <think>…</think> block some models put in front of the answer.
func stripThinking(s string) string {
	if i := strings.Index(s, "</think>"); i >= 0 && strings.Contains(s[:i], "<think>") {
		s = s[i+len("</think>"):]
	}
	return strings.TrimSpace(s)
}

func firstLine(s string, limit int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > limit {
		s = s[:limit] + "…"
	}
	return s
}
