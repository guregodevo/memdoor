// Package openai is the decision provider for the OpenAI Decisions wire
// (POST <base>/decisions): the input and an array of named questions go in
// one request, and typed answers come back in question order with no
// generated text. OpenAI serves it on gpt-6-luna; routers that speak the same
// wire (LLM Gateway, Vercel AI Gateway) serve other decision models on it.
// It runs on the key the person gave for that provider.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"memdoor/pkg/attribution"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"memdoor/pkg/decision"
)

const (
	path    = "/decisions"
	maxBody = 4 << 20

	// RefusalHold is how long a client whose key was refused stays not-ready,
	// so a key with no access is not asked again on every turn.
	RefusalHold = 10 * time.Minute
)

// Config is what a Client needs. BaseURL is the provider's API base
// (https://api.openai.com/v1); /decisions is appended. ProviderID is the
// connected provider this client judges for.
type Config struct {
	ProviderID string
	BaseURL    string
	APIKey     string
	Model      string
	HTTPClient *http.Client
	Logger     Logger
}

// Logger is the gateway's logger, duck-typed so this package imports none.
type Logger interface {
	Warn(msg string, args ...any)
}

// Client implements decision.Provider over the OpenAI Decisions wire.
type Client struct {
	id       string
	endpoint string
	key      string
	model    string
	httpc    *http.Client
	log      Logger

	mu         sync.Mutex
	refusedAt  time.Time
	refusedWhy string
}

// New fails fast on a missing id, key, model or base: none has a default,
// since each provider on this wire has its own.
func New(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.ProviderID) == "" {
		return nil, errors.New("openai decisions: no provider id")
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("openai decisions: no API key")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, errors.New("openai decisions: no model")
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if !strings.HasPrefix(base, "https://") && !strings.HasPrefix(base, "http://") {
		return nil, fmt.Errorf("openai decisions: invalid base URL %q", cfg.BaseURL)
	}
	httpc := cfg.HTTPClient
	if httpc == nil {
		httpc = &http.Client{Timeout: decision.DefaultTimeout}
	}
	return &Client{id: cfg.ProviderID, endpoint: base + path, key: cfg.APIKey, model: cfg.Model, httpc: httpc, log: cfg.Logger}, nil
}

func (c *Client) ID() string { return c.id }

// Endpoint is the full URL requests are posted to.
func (c *Client) Endpoint() string { return c.endpoint }

// Model is the model asked when a request names none.
func (c *Client) Model() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.model
}

// SetModel replaces the model asked when a request names none: the gateway
// sets the one the provider's own list names when the built-in id is gone.
func (c *Client) SetModel(model string) {
	if model == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.model = model
}

// Ready is network-free: a key, and not refused recently.
func (c *Client) Ready() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refusedAt.IsZero() || time.Since(c.refusedAt) > RefusalHold
}

// Refusal says the client is standing down, why, and until when.
func (c *Client) Refusal() (decision.Refusal, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refusedAt.IsZero() || time.Since(c.refusedAt) > RefusalHold {
		return decision.Refusal{}, false
	}
	return decision.Refusal{Why: c.refusedWhy, Until: c.refusedAt.Add(RefusalHold)}, true
}

func (c *Client) refused(why string) {
	c.mu.Lock()
	wasUp := c.refusedAt.IsZero() || time.Since(c.refusedAt) > RefusalHold
	c.refusedAt = time.Now()
	c.refusedWhy = why
	c.mu.Unlock()
	if wasUp && c.log != nil {
		c.log.Warn("decision model stood down: judged reads off until it is asked again",
			"endpoint", c.endpoint, "reason", why, "hold", RefusalHold.String())
	}
}

type wireChoice struct {
	Value       string `json:"value"`
	Description string `json:"description,omitempty"`
}

type wireLevel struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type wireQuestion struct {
	Type         string       `json:"type"`
	Name         string       `json:"name"`
	Instructions string       `json:"instructions"`
	Choices      []wireChoice `json:"choices,omitempty"`
	Levels       []wireLevel  `json:"levels,omitempty"`
}

type wireRequest struct {
	Model     string         `json:"model"`
	Input     string         `json:"input"`
	Questions []wireQuestion `json:"questions"`
}

type wireProbability struct {
	// Value is a choice's value (a string) or a level's position (a number).
	Value       json.RawMessage `json:"value"`
	Label       string          `json:"label"`
	Probability float64         `json:"probability"`
}

type wireAnswer struct {
	Type          string            `json:"type"`
	Name          string            `json:"name"`
	Probability   *float64          `json:"probability"`
	Choice        json.RawMessage   `json:"choice"`
	Score         *float64          `json:"score"`
	Confidence    float64           `json:"confidence"`
	Probabilities []wireProbability `json:"probabilities"`
}

type wireResponse struct {
	Answers []wireAnswer `json:"answers"`
}

// levelLabel is a rubric level's label on the wire: its own, else its
// position, since the wire requires one and a rubric may carry descriptions
// only.
func levelLabel(o decision.Option, i int) string {
	if o.Label != "" {
		return o.Label
	}
	return strconv.Itoa(i)
}

// toWire names each question by the caller's id, in a stable order.
func toWire(model string, req decision.Request, ids []string) wireRequest {
	w := wireRequest{Model: model, Input: req.State, Questions: make([]wireQuestion, 0, len(ids))}
	for _, id := range ids {
		q := req.Questions[id]
		wq := wireQuestion{Name: id, Instructions: q.Instructions}
		switch q.Kind {
		case decision.KindBoolean:
			wq.Type = "predicate"
			if q.TrueText != "" {
				wq.Instructions += "\nYes means: " + q.TrueText
			}
			if q.FalseText != "" {
				wq.Instructions += "\nNo means: " + q.FalseText
			}
		case decision.KindScore:
			wq.Type = "score"
			for i, o := range q.Options {
				wq.Levels = append(wq.Levels, wireLevel{Label: levelLabel(o, i), Description: o.Description})
			}
		default:
			wq.Type = "choice"
			for _, o := range q.Options {
				wq.Choices = append(wq.Choices, wireChoice{Value: o.Label, Description: o.Description})
			}
		}
		w.Questions = append(w.Questions, wq)
	}
	return w
}

// text reads a wire value that is a JSON string, or any other JSON scalar as
// its text (a choice's value may be a boolean).
func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return strings.TrimSpace(string(raw))
}

func fromWire(req decision.Request, ids []string, resp wireResponse) (map[string]decision.Answer, error) {
	byName := make(map[string]wireAnswer, len(resp.Answers))
	for i, a := range resp.Answers {
		name := a.Name
		if name == "" && i < len(ids) {
			name = ids[i] // answers come back in question order
		}
		byName[name] = a
	}
	out := make(map[string]decision.Answer, len(ids))
	for _, id := range ids {
		q := req.Questions[id]
		wa, ok := byName[id]
		if !ok {
			return nil, fmt.Errorf("no answer for %q", id)
		}
		if wa.Type == "refusal" {
			return nil, fmt.Errorf("question %q was refused", id)
		}
		a := decision.Answer{Kind: q.Kind, Confidence: wa.Confidence}
		switch q.Kind {
		case decision.KindBoolean:
			if wa.Probability == nil {
				return nil, fmt.Errorf("answer %q has no probability", id)
			}
			a.ProbabilityTrue = *wa.Probability
			a.Confidence = max(a.ProbabilityTrue, 1-a.ProbabilityTrue)
		case decision.KindScore:
			if wa.Score == nil && len(wa.Probabilities) == 0 {
				return nil, fmt.Errorf("answer %q has no score", id)
			}
			byLabel := make(map[string]float64, len(wa.Probabilities))
			for _, p := range wa.Probabilities {
				byLabel[p.Label] = p.Probability
			}
			// The position is recomputed from the distribution, zero-based in
			// rubric order: the wire's own score has its own base.
			a.ScoreProbabilities = make([]float64, len(q.Options))
			sum, weighted := 0.0, 0.0
			for i, o := range q.Options {
				p := byLabel[levelLabel(o, i)]
				a.ScoreProbabilities[i] = p
				sum += p
				weighted += float64(i) * p
			}
			switch {
			case sum > 0:
				a.Score = weighted / sum
			case wa.Score != nil:
				a.Score = *wa.Score
			}
		default:
			a.Choice = text(wa.Choice)
			if a.Choice == "" {
				return nil, fmt.Errorf("answer %q has no choice", id)
			}
			a.Probabilities = make(map[string]float64, len(wa.Probabilities))
			for _, p := range wa.Probabilities {
				a.Probabilities[text(p.Value)] = p.Probability
			}
		}
		out[id] = a
	}
	return out, nil
}

// Evaluate posts one request and classifies the HTTP outcome the way the
// decision service expects: 400/413/422 are the request's fault, 429/503/529
// are capacity, 401/402/403/404 stand the client down, a timeout is the
// deadline, anything else is a provider error.
func (c *Client) Evaluate(ctx context.Context, model string, req decision.Request) (decision.Result, error) {
	if model == "" {
		model = c.Model()
	}
	ids := make([]string, 0, len(req.Questions))
	for id := range req.Questions {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	body, err := json.Marshal(toWire(model, req, ids))
	if err != nil {
		return decision.Result{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return decision.Result{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	attribution.SetFor(httpReq.Header, c.Endpoint())
	httpReq.Header.Set("Authorization", "Bearer "+c.key)
	resp, err := c.httpc.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return decision.Unavailable(decision.ReasonDeadline, err.Error()), nil
		}
		return decision.Result{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	switch code := resp.StatusCode; {
	case code == http.StatusBadRequest || code == http.StatusRequestEntityTooLarge || code == http.StatusUnprocessableEntity:
		return decision.Unavailable(decision.ReasonUnsupportedInput, httpDetail(code, raw)), nil
	case code == http.StatusTooManyRequests || code == http.StatusServiceUnavailable || code == 529:
		return decision.Unavailable(decision.ReasonOverloaded, httpDetail(code, raw)), nil
	case code == http.StatusUnauthorized || code == http.StatusPaymentRequired || code == http.StatusForbidden || code == http.StatusNotFound:
		c.refused(decision.RefusalWhy(code, raw))
		return decision.Unavailable(decision.ReasonNotConfigured, httpDetail(code, raw)), nil
	case code/100 != 2:
		return decision.Unavailable(decision.ReasonProviderError, httpDetail(code, raw)), nil
	}
	var wr wireResponse
	if err := json.Unmarshal(raw, &wr); err != nil {
		return decision.Result{}, fmt.Errorf("openai decisions: bad response body: %w", err)
	}
	answers, err := fromWire(req, ids, wr)
	if err != nil {
		return decision.Result{}, fmt.Errorf("openai decisions: %w", err)
	}
	return decision.Result{Status: decision.StatusOK, Answers: answers, Provider: c.id, Model: model}, nil
}

func httpDetail(code int, raw []byte) string {
	msg := strings.TrimSpace(string(raw))
	if len(msg) > 300 {
		msg = msg[:300] + "…"
	}
	return fmt.Sprintf("HTTP %d %s", code, msg)
}
