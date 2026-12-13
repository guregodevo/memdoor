package providers

import (
	"context"
	"sync"

	sharedctx "memdoor/pkg/shared/context"
)

// Reasoning effort. With no reasoning parameter a model thinks as its host
// defaults, and GLM 5.3 Flash defaults to its maximum (omp's catalogue,
// classes/glm.kdl): 16-46K tokens of thinking before a plan or a first tool
// call were measured on it (2026-09-29/30). Every turn now carries an effort
// (turn_effort.go: the person's ctrl+t, else the decision model, else
// high), sent as OpenRouter's reasoning.effort.
//
// Only to a model whose catalogue entry lists "reasoning": requests also say
// require_parameters, so a parameter no host takes would leave no host.

var reasoningSupport func(model string) bool

// SetReasoningSupport wires the catalogue's answer to "does model take
// reasoning.effort".
func SetReasoningSupport(fn func(model string) bool) { reasoningSupport = fn }

// reasoningFor is the request's reasoning field for model, nil when none.
func reasoningFor(ctx context.Context, model string) map[string]any {
	effort, _ := ctx.Value(sharedctx.EffortKey).(string)
	if effort == "" || reasoningSupport == nil || !reasoningSupport(model) {
		return nil
	}
	// "off" is OpenRouter's enabled:false (Qwen's enable_thinking=false
	// on the hosts that take it): a step of a bench that must answer
	// within a host's output cap (2026-10-25: Qwen3.8-27B thought past
	// 32K tokens on a planning prompt and wrote nothing).
	if effort == "off" {
		return map[string]any{"enabled": false}
	}
	return map[string]any{"effort": effort}
}

// localReasoningEffort is reasoning_effort for a host that reads it and
// otherwise thinks by a default of its own: a local runtime (Ollama,
// llama.cpp, janis) and the company gateway standing in front of one.
//
// A named effort is sent as it is: "off" is "none" (Ollama's think=false,
// janis's level 0), and low | minimal | medium | high are the levels janis
// maps onto Inkling's seven and Ollama takes for gpt-oss. It used to be only
// "none" for off, so a step naming `thinking high` reached the runtime with
// no effort at all and got level 0 — 4,578 tokens on one LiveCodeBench
// problem where the effort asks 28,000 and more (memdoor#412).
//
// An effort the turn picked for ITSELF — the decision model's, or the
// default high — is not sent: a model with no thinking mode refuses an
// effort it is sent, and the runtime's own default is then the honest
// answer. A 4B on a CPU runner thought 1,300 tokens at 2.6 a second in one
// call of a review (2026-10-27) for exactly that reason.
func localReasoningEffort(ctx context.Context) string {
	effort, _ := ctx.Value(sharedctx.EffortKey).(string)
	switch effort {
	case "":
		return ""
	case "off":
		return "none"
	}
	if named, _ := ctx.Value(sharedctx.EffortNamedKey).(bool); !named {
		return ""
	}
	return effort
}

// noThinkingModels holds the local models that refused reasoning_effort
// ("does not support thinking", Ollama, 2026-12-10), keyed by base URL and
// model. Such a model is sent no effort from then on, and the request that
// was refused is asked again without one.
var noThinkingModels sync.Map

// noThinkingRefusal is the 400 a local runtime answers when a model has no
// thinking mode and an effort was sent.
const noThinkingRefusal = "does not support thinking"

func noThinking(baseURL, model string) bool {
	_, ok := noThinkingModels.Load(baseURL + "|" + model)
	return ok
}

func markNoThinking(baseURL, model string) {
	noThinkingModels.Store(baseURL+"|"+model, true)
}
