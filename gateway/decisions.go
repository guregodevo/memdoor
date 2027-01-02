package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"memdoor/gateway/logs"
	"memdoor/gateway/providers"
	"memdoor/pkg/decision"
	"memdoor/pkg/decision/gemini"
	openaidecisions "memdoor/pkg/decision/openai"
	"memdoor/pkg/decision/systemone"
	"memdoor/pkg/message"
	"memdoor/pkg/shared"
	"memdoor/tools"
)

// Decision models, the OpenClaw way: providers sit behind one service,
// consumers call one Evaluate and handle "unavailable" themselves. Nothing
// here ever turns a missing decision model into a chat completion. There is
// no switch (the maintainer, 2026-09-29: "remove the toggle on and off"). JEV IS NOT
// PRO (the maintainer, 2026-10-03: "Jev at user key by default", "jev decision model is
// not pro"): a decision key, or the person's own OpenRouter key, judges —
// never a seat through the broker (no seat supplies a key, 2026-10-04) — and
// otherwise nothing is judged (newDecisionService).
//
//	decision_message_gate   on — let a configured model decide which agent
//	                        answers a channel message nobody @mentioned
//	decision_gate_threshold P(respond) an agent needs to take the turn (0.8)
//
// The System One provider (hosted Jev or a local Kev server) is configured
// from the environment: MEMDOOR_SYSTEMONE_URL (default api.typesafe.ai),
// MEMDOOR_SYSTEMONE_API_KEY or TYPESAFE_API_KEY, MEMDOOR_SYSTEMONE_MODEL.
const (
	settingDecisionGate      = "decision_message_gate"
	settingDecisionThreshold = "decision_gate_threshold"
	defaultGateThreshold     = 0.8

	envSystemOneURL   = "MEMDOOR_SYSTEMONE_URL"
	envSystemOneKey   = "MEMDOOR_SYSTEMONE_API_KEY"
	envTypeSafeKey    = "TYPESAFE_API_KEY"
	envSystemOneModel = "MEMDOOR_SYSTEMONE_MODEL"
)

// dlog is resolved per call: the global logger does not exist at package init.
func dlog() *logs.EventLogger { return logs.New("Decisions") }

// newWorkspaceSettingReader is THE reader for workspace_settings rows (tool
// guards, decision model, gate): one query, one place.
func newWorkspaceSettingReader(db *sql.DB) func(key string) string {
	return func(key string) string {
		var v string
		_ = db.QueryRow(`SELECT value FROM workspace_settings WHERE workspace_id = '' AND key = ?`, key).Scan(&v)
		return v
	}
}

// newDecisionService routes every decision, whatever the feature, to the first
// provider of one list that is ready: a local runtime that judges
// (localJudges), the decision provider the person chose
// (chosenDecisionProvider), then the connected ones in decisionOrder. One that
// refuses its key stands down (RefusalHold) and the next judges.
func newDecisionService(read func(key string) string) (decision.Service, error) {
	chosen := chosenDecisionProvider()
	provs := localJudges(chosen)
	if chosen != nil {
		provs = append(provs, chosen)
	}
	provs = append(provs, connectedDecisionProviders()...)
	if len(provs) == 0 {
		dlog().Info("no decision model: no connected provider serves one. `memdoor connect typesafe`, or a key for OpenAI, Gemini, OpenRouter, AI/ML API, EUrouter, Baseten, LLM Gateway or Vercel AI Gateway turns it on")
	}
	resolve := func(string) string {
		for _, p := range provs {
			if p.Ready() {
				return p.ID()
			}
		}
		if len(provs) > 0 {
			return provs[0].ID()
		}
		return ""
	}
	return decision.NewService(resolve, provs...)
}

// decisionOrder is the connected providers in the order they are asked: those
// that serve Jev first (the maintainer, 2026-12-26: "the first that have jev",
// "same for any decisions"), the engine's own ahead in each group. The
// questions are written and measured on Jev. On a company's own AI gateway Jev
// has no precedence and the OpenRouter key is last.
func decisionOrder() []providers.Provider {
	re := providers.ActiveRemoteEngine()
	company := re != nil && (re.Vendor == providers.VendorGateway || re.Vendor == providers.VendorGatewayChat)
	later := func(p providers.Provider) bool {
		if company {
			return p.API == providers.APIOpenRouter
		}
		return !p.ServesJev()
	}
	list := providers.DecisionCapable()
	sort.SliceStable(list, func(i, j int) bool { return !later(list[i]) && later(list[j]) })
	return list
}

// connectedDecisionProviders builds a decision provider for each connected
// provider that serves a decision model, in decisionOrder, under its own id.
// The one chosenDecisionProvider builds is left out.
func connectedDecisionProviders() []decision.Provider {
	chosen, _ := providers.DecisionProvider()
	re := providers.ActiveRemoteEngine()
	var out []decision.Provider
	for _, p := range decisionOrder() {
		if p.ID == chosen.ID {
			continue
		}
		// A free account (byok_free_tier.go) has no credit for the decision
		// model: every judged read would be one refused call more.
		if p.API == providers.APIOpenRouter && re != nil && re.FreeTier {
			dlog().Info("no decision model on a free OpenRouter account: it judges once the account has credit")
			continue
		}
		route, _ := p.Decisions()
		var (
			c        decision.Provider
			endpoint string
			err      error
		)
		switch route.Wire {
		case providers.DecisionWireGemini:
			var g *gemini.Client
			if g, err = gemini.New(gemini.Config{APIKey: p.Key, Model: route.Model, Logger: dlog()}); err == nil {
				c, endpoint = g, g.Endpoint()
			}
		case providers.DecisionWireOpenAI:
			var o *openaidecisions.Client
			if o, err = openaidecisions.New(openaidecisions.Config{ProviderID: p.ID, BaseURL: route.Base, APIKey: p.Key, Model: route.Model, Logger: dlog()}); err == nil {
				c, endpoint = o, o.Endpoint()
			}
		case providers.DecisionWireSystemOne:
			var s *systemone.Client
			if s, err = systemone.New(systemone.Config{ProviderID: p.ID, BaseURL: route.Base, APIKey: p.Key, Model: route.Model, HTTPClient: noRedirectDecisionClient(), Logger: dlog()}); err == nil {
				c, endpoint = s, s.Endpoint()
			}
		default:
			continue
		}
		if err != nil {
			dlog().Warn("decision provider not registered", slog.String("provider", p.ID), slog.String("error", err.Error()))
			continue
		}
		model := route.Model
		if model == "" {
			model = gemini.DefaultModel
		}
		dlog().Info("decision provider registered", slog.String("provider", p.ID), slog.String("endpoint", endpoint), slog.String("model", model))
		if s, ok := c.(interface{ SetModel(string) }); ok && listDecisionModels != nil {
			go confirmDecisionModel(p, route.Model, s)
		}
		out = append(out, c)
	}
	return out
}

// listDecisionModels reads the decision models a provider's own list names;
// a var so the package's tests reach no network.
var listDecisionModels = providers.DecisionModels

// decisionModelListTimeout bounds that one read. It runs beside the first
// turns, never in front of them.
const decisionModelListTimeout = 10 * time.Second

// confirmDecisionModel checks the built-in decision model against the
// provider's own list (#484: a model id is data, the constant is the
// fallback). A list that names decision models and not the built-in one means
// the provider renamed or retired it: the first one it lists is asked
// instead. No list, an unreadable one, or one that marks no decision model
// leaves the built-in id.
func confirmDecisionModel(p providers.Provider, builtIn string, c interface{ SetModel(string) }) {
	ctx, cancel := context.WithTimeout(context.Background(), decisionModelListTimeout)
	defer cancel()
	ids, err := listDecisionModels(ctx, p)
	if err != nil || len(ids) == 0 {
		return
	}
	for _, id := range ids {
		if id == builtIn {
			return
		}
	}
	c.SetModel(ids[0])
	dlog().Warn("the decision model is not in the provider's list; asking the first it lists",
		slog.String("provider", p.ID), slog.String("was", builtIn), slog.String("now", ids[0]))
}

// noRedirectDecisionClient answers a redirect as it is instead of following
// it: a decisions request carries the provider's key and its source header,
// and neither goes to another host (#407, AI/ML API's rule for its key).
func noRedirectDecisionClient() *http.Client {
	return &http.Client{
		Timeout:       decision.DefaultTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// chosenDecisionProvider is the decision endpoint the person named, asked
// before every other: `memdoor connect typesafe`, a local runtime's decisions,
// MEMDOOR_SYSTEMONE_API_KEY or TYPESAFE_API_KEY, or MEMDOOR_SYSTEMONE_URL
// alone for a keyless local server. Nil when none is.
func chosenDecisionProvider() decision.Provider {
	base, model := os.Getenv(envSystemOneURL), os.Getenv(envSystemOneModel)
	dp, ok := providers.DecisionProvider()
	if !ok && base == "" {
		return nil
	}
	route, _ := dp.Decisions()
	if base == "" {
		base = route.Base
	}
	if model == "" {
		model = route.Model
	}
	c, err := systemone.New(systemone.Config{BaseURL: base, APIKey: dp.Key, Model: model, Logger: dlog()})
	if err != nil {
		dlog().Warn("System One provider not registered", slog.String("error", err.Error()))
		return nil
	}
	dlog().Info("System One decision provider registered", slog.String("endpoint", c.Endpoint()), slog.String("model", model))
	return c
}

// wireDecisions builds the service, installs it for the HTTP route and the
// decision tools (jgrep, decision_evaluate), and attaches the message gate.
func (s *Server) wireDecisions(db *sql.DB, messageService *message.Service) {
	// Kept as a closure so a provider connected later (memdoor connect local
	// on a memdoorllm, connect typesafe) judges at once, without a gateway start.
	s.rewireDecisions = func() { s.installDecisions(db, messageService) }
	s.rewireDecisions()
}

func (s *Server) installDecisions(db *sql.DB, messageService *message.Service) {
	read := newWorkspaceSettingReader(db)
	svc, err := newDecisionService(read)
	if err != nil {
		dlog().Error("Decision service not wired", slog.String("error", err.Error()))
		return
	}
	s.decisions = svc
	// jgrep and decision_evaluate are standard tools; they read the service
	// installed here and fall back (plain grep / "unavailable") without a model.
	tools.SetDecisionService(svc)
	s.agent.SetToolRouter(&toolRouter{svc: svc, read: read})
	s.agent.SetTurnVerdict(&turnVerdict{svc: svc, read: read})
	keeper := &ruleKeeper{svc: svc, read: read, reword: s.agent.rewordRule, book: tools.ProjectRules()}
	s.agent.SetRuleKeeper(keeper)
	s.agent.SetNextMessage(&nextMessage{svc: svc, read: read, write: s.agent.writeNextMessage})
	s.agent.SetConsolidation(&consolidation{svc: svc, read: read, write: s.agent.writeLearned, rules: keeper})
	s.taskDecider = newTaskDecider(svc, read)
	s.agent.SetEffortJudge(&effortJudge{svc: svc})
	// The result review's neighbours, each behind the methods it needs; a nil
	// neighbour means the review judges but cannot hand back.
	acc := &resultAcceptance{svc: svc, read: read, resolve: s.resolveAgentConfig}
	if s.subagentRegistry != nil {
		acc.runs = s.subagentRegistry
	}
	if s.queueManager != nil {
		acc.enqueue = s.queueManager
	}
	if s.sessions != nil {
		sessions := s.sessions
		acc.session = func(key string) (sessionMeta, error) {
			sess, err := sessions.GetSession(key)
			if err != nil {
				return nil, err
			}
			if sess == nil {
				return nil, fmt.Errorf("session %q not found", key)
			}
			return sess, nil
		}
	}
	s.acceptance = acc
	dlog().Info("Decision service installed for jgrep and decision_evaluate")
	// The gate is always attached and consults decision_message_gate per
	// message, so an admin can switch it on or off without a restart.
	messageService.SetMessageGate(&decisionMessageGate{svc: svc, read: read, ownChannel: s.isOwnChannel})
	dlog().Info("Message gate attached", slog.Bool("enabled", isOn(read(settingDecisionGate))))
}

// canJudge is false when the service already knows it has no decision model
// for agent.
func canJudge(svc decision.Service, agent string) bool {
	a, ok := svc.(decision.Availability)
	return !ok || a.Available(agent)
}

// probabilitySetting is a threshold setting in (0, 1], else its default.
func probabilitySetting(read func(key string) string, key string, def float64) float64 {
	if p, err := strconv.ParseFloat(strings.TrimSpace(read(key)), 64); err == nil && p > 0 && p <= 1 {
		return p
	}
	return def
}

func isOn(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "1", "true", "yes":
		return true
	}
	return false
}

// ---- message gate ----------------------------------------------------------

// decisionMessageGate asks the decision model one boolean per candidate
// agent: should this agent answer the latest message. The threshold is read
// per call so an admin can tune it without a restart.
type decisionMessageGate struct {
	svc  decision.Service
	read func(key string) string
	// ownChannel says whether a channel is the gateway's own workspace's:
	// only there is the decision model (the owner's key) asked. A sign-up's
	// every message spent the owner's decision calls until 2026-10-30, though
	// its turns are refused anyway (isOwnWorkspace). nil: asked everywhere.
	ownChannel func(ctx context.Context, channelID string) bool
}

func (g *decisionMessageGate) threshold() float64 {
	if v, err := strconv.ParseFloat(strings.TrimSpace(g.read(settingDecisionThreshold)), 64); err == nil && v > 0 && v < 1 {
		return v
	}
	return defaultGateThreshold
}

// ShouldRespond answers whether agentID should take a turn on msg. With
// decision_message_gate=shadow the question is asked and the verdict logged
// ("Message gate decision" shadow=true, would_reply) but nothing is decided:
// the gate collects the evidence for switching it on without changing who
// answers.
func (g *decisionMessageGate) ShouldRespond(ctx context.Context, agentID shared.ActorID, msg *message.Message, recent []*message.Message) (bool, bool) {
	mode := strings.ToLower(strings.TrimSpace(g.read(settingDecisionGate)))
	shadow := mode == "shadow"
	if !shadow && !isOn(mode) {
		return false, false
	}
	if g.ownChannel != nil && !g.ownChannel(ctx, msg.ChannelID) {
		return false, false
	}
	q, err := decision.Boolean(
		fmt.Sprintf("Should the agent %q reply to the latest message?", agentID.ID()),
		"The latest message asks for something this agent can do, or continues an exchange with it.",
		"The latest message is for another participant, is small talk between people, or needs no reply.",
	)
	if err != nil {
		return false, false
	}
	req := decision.Request{State: gateState(msg, recent), Questions: map[string]decision.Question{"reply": q}}
	res := g.svc.Evaluate(ctx, req, decision.Options{AgentID: agentID.ID(), Purpose: "message-gate", Timeout: 10 * time.Second})
	if !res.OK() {
		dlog().Debug("Message gate unavailable", slog.String("reason", string(res.Reason)), slog.String("detail", res.Detail))
		return false, false
	}
	p := res.Answers["reply"].ProbabilityTrue
	dlog().Info("Message gate decision",
		slog.String("agent_id", agentID.String()), slog.Float64("p_reply", p), slog.Float64("threshold", g.threshold()),
		slog.Bool("shadow", shadow), slog.Bool("would_reply", p >= g.threshold()),
		slog.String("message", clipHead(msg.Content.Text, 200)),
		slog.String("provider", res.Provider), slog.String("model", res.Model))
	if shadow {
		return false, false
	}
	return p >= g.threshold(), true
}

func gateState(msg *message.Message, recent []*message.Message) string {
	var b strings.Builder
	b.WriteString("Channel transcript, oldest first:\n")
	for _, m := range recent {
		if m.ID == msg.ID {
			continue
		}
		fmt.Fprintf(&b, "[%s]: %s\n", m.AuthorID.ID(), strings.TrimSpace(m.Content.Text))
	}
	fmt.Fprintf(&b, "\nLatest message:\n[%s]: %s\n", msg.AuthorID.ID(), strings.TrimSpace(msg.Content.Text))
	return b.String()
}

// ---- HTTP -------------------------------------------------------------------

// evaluateWire is POST /api/decisions/evaluate, in OpenClaw's shape: a state,
// a map of questions (type, instructions, criteria), optional options.
// Criteria: choice takes a {label: description} object or a list of labels;
// score takes an ordered list of level descriptions; boolean takes an optional
// {"true": ..., "false": ...} object.
type evaluateWire struct {
	State     string                  `json:"state"`
	Questions map[string]questionWire `json:"questions"`
	Options   struct {
		AgentID   string `json:"agentId"`
		Purpose   string `json:"purpose"`
		TimeoutMs int    `json:"timeoutMs"`
	} `json:"options"`
}

type questionWire struct {
	Type         string          `json:"type"`
	Instructions string          `json:"instructions"`
	Criteria     json.RawMessage `json:"criteria"`
}

func (w questionWire) toQuestion() (decision.Question, error) {
	kind, err := decision.ParseKind(w.Type)
	if err != nil {
		return decision.Question{}, err
	}
	switch kind {
	case decision.KindBoolean:
		var crit map[string]string
		if len(w.Criteria) > 0 {
			if err := json.Unmarshal(w.Criteria, &crit); err != nil {
				return decision.Question{}, fmt.Errorf("boolean criteria must be an object: %w", err)
			}
		}
		return decision.Boolean(w.Instructions, crit["true"], crit["false"])
	case decision.KindScore:
		var levels []string
		if err := json.Unmarshal(w.Criteria, &levels); err != nil {
			return decision.Question{}, fmt.Errorf("score criteria must be a list of levels: %w", err)
		}
		return decision.Score(w.Instructions, levels)
	}
	var labels []string
	if err := json.Unmarshal(w.Criteria, &labels); err == nil {
		return decision.Choice(w.Instructions, decision.Labels(labels...))
	}
	var described map[string]string
	if err := json.Unmarshal(w.Criteria, &described); err != nil {
		return decision.Question{}, fmt.Errorf("choice criteria must be a list of labels or a {label: description} object: %w", err)
	}
	keys := make([]string, 0, len(described))
	for k := range described {
		keys = append(keys, k)
	}
	sort.Strings(keys) // JSON objects carry no order; make the display order deterministic
	opts := make([]decision.Option, len(keys))
	for i, k := range keys {
		opts[i] = decision.Option{Label: k, Description: described[k]}
	}
	return decision.Choice(w.Instructions, opts)
}

// handleDecisionsEvaluate handles POST /api/decisions/evaluate. Any
// authenticated actor may ask; the answer is whatever the workspace's decision
// model says, or an unavailable status with its reason.
func (s *Server) handleDecisionsEvaluate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, `{"error": "POST only"}`, http.StatusMethodNotAllowed)
		return
	}
	// An evaluation spends the gateway's decision key: its own workspace's
	// (any sign-up could until 2026-10-30).
	if !s.gatewayMember(w, r) {
		return
	}
	var in evaluateWire
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, fmt.Sprintf(`{"error": %q}`, "invalid JSON: "+err.Error()), http.StatusBadRequest)
		return
	}
	req := decision.Request{State: in.State, Questions: map[string]decision.Question{}}
	for id, qw := range in.Questions {
		q, err := qw.toQuestion()
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error": %q}`, fmt.Sprintf("question %q: %v", id, err)), http.StatusBadRequest)
			return
		}
		req.Questions[id] = q
	}
	if err := req.Validate(); err != nil {
		http.Error(w, fmt.Sprintf(`{"error": %q}`, err.Error()), http.StatusBadRequest)
		return
	}
	if s.decisions == nil {
		_ = json.NewEncoder(w).Encode(tools.RenderDecisionResult(decision.Unavailable(decision.ReasonNotConfigured, "decision service not wired")))
		return
	}
	res := s.decisions.Evaluate(r.Context(), req, decision.Options{
		AgentID: in.Options.AgentID, Purpose: in.Options.Purpose, Timeout: time.Duration(in.Options.TimeoutMs) * time.Millisecond,
	})
	_ = json.NewEncoder(w).Encode(tools.RenderDecisionResult(res))
}
