package gateway

import (
	"context"
	"testing"

	sharedctx "memdoor/pkg/shared/context"
)

// A task's model line carries the host preference the way /model does.
func TestATaskModelLineNamesTheHostPreference(t *testing.T) {
	cases := []struct{ in, id, sort, order, effort string }{
		{"openrouter:qwen/qwen3.8-27b", "openrouter:qwen/qwen3.8-27b", "", "", ""},
		{"openrouter:qwen/qwen3.8-27b throughput", "openrouter:qwen/qwen3.8-27b", "throughput", "", ""},
		{"qwen/qwen3.8-27b order cerebras,deepinfra", "qwen/qwen3.8-27b", "", "cerebras,deepinfra", ""},
		{"  qwen/qwen3.8-27b  Price order chutes ", "qwen/qwen3.8-27b", "price", "chutes", ""},
		{"openrouter:qwen/qwen3.8-27b throughput thinking off", "openrouter:qwen/qwen3.8-27b", "throughput", "", "off"},
		{"qwen/qwen3.8-27b effort High", "qwen/qwen3.8-27b", "", "", "high"},
		// The names a local runtime takes: memdoorllm maps minimal..high onto
		// Inkling's levels, and "none" is reasoning_effort's own word for off
		// (memdoor#412).
		{"qwen/qwen3.8-27b thinking minimal", "qwen/qwen3.8-27b", "", "", "minimal"},
		{"qwen/qwen3.8-27b thinking none", "qwen/qwen3.8-27b", "", "", "off"},
		{"qwen/qwen3.8-27b thinking sideways", "qwen/qwen3.8-27b", "", "", ""},
		{"openrouter:qwen/qwen3.8-27b thinking high order modal max_tokens 128000", "openrouter:qwen/qwen3.8-27b", "", "modal", "high"},
		{"", "", "", "", ""},
		// No id: the model that answers here, with the options.
		{"thinking off", "", "", "", "off"},
		{"Throughput thinking low", "", "throughput", "", "low"},
	}
	for _, c := range cases {
		m := parseTaskModel(c.in)
		if m.ID != c.id || m.Sort != c.sort || m.Order != c.order || m.Effort != c.effort {
			t.Errorf("parseTaskModel(%q) = %q %q %q %q, want %q %q %q %q", c.in, m.ID, m.Sort, m.Order, m.Effort, c.id, c.sort, c.order, c.effort)
		}
	}
}

func TestATaskModelLineCapsTheReply(t *testing.T) {
	if n := parseTaskModel("openrouter:qwen/qwen3.8-27b thinking high max_tokens 128000").MaxTokens; n != 128000 {
		t.Errorf("max_tokens = %d", n)
	}
	if n := parseTaskModel("qwen/qwen3.8-27b max_tokens lots").MaxTokens; n != 0 {
		t.Errorf("a non-number cap = %d, want 0", n)
	}
	// The task's number is sent as asked, above or below the gateway's
	// figure for the model; none named, the gateway's figure.
	if got := replyLimit(65536, 128000); got != 128000 {
		t.Errorf("asked above the listed figure: %d", got)
	}
	if got := replyLimit(235929, 16384); got != 16384 {
		t.Errorf("asked below: %d", got)
	}
	if got := replyLimit(65536, 0); got != 65536 {
		t.Errorf("none asked: %d", got)
	}
}

// A task's model line may set the sampling temperature, as GVS5H's harness
// does per role (0.2 to 0.4); a value out of range is ignored.
func TestATaskModelLineSetsTheTemperature(t *testing.T) {
	m := parseTaskModel("openrouter:qwen/qwen3.8-27b thinking high temperature 0.2 max_tokens 128000")
	if m.Temperature != 0.2 || m.MaxTokens != 128000 || m.Effort != "high" || m.ID != "openrouter:qwen/qwen3.8-27b" {
		t.Errorf("got %+v", m)
	}
	if m := parseTaskModel("temperature 0.4"); m.ID != "" || m.Temperature != 0.4 {
		t.Errorf("no id: %+v", m)
	}
	for _, bad := range []string{"qwen temperature hot", "qwen temperature 0", "qwen temperature 7"} {
		if m := parseTaskModel(bad); m.Temperature != 0 {
			t.Errorf("%q: temperature %v, want the default", bad, m.Temperature)
		}
	}
}

// A task's model line may set top_p and top_k, the sampling a model's own
// generation config names (Qwen3.8-27B: 0.95 and 20); out of range is ignored.
func TestATaskModelLineSetsTopPAndTopK(t *testing.T) {
	m := parseTaskModel("openrouter:qwen/qwen3.8-27b temperature 0.3 top_p 0.95 top_k 20 max_tokens 128000")
	if m.TopP != 0.95 || m.TopK != 20 || m.Temperature != 0.3 || m.MaxTokens != 128000 || m.ID != "openrouter:qwen/qwen3.8-27b" {
		t.Errorf("got %+v", m)
	}
	if m := parseTaskModel("top_k 40"); m.ID != "" || m.TopK != 40 {
		t.Errorf("no id: %+v", m)
	}
	for _, bad := range []string{"qwen top_p 0", "qwen top_p 1.5", "qwen top_p high", "qwen top_k 0", "qwen top_k -3", "qwen top_k 0.5"} {
		if m := parseTaskModel(bad); m.TopP != 0 || m.TopK != 0 {
			t.Errorf("%q: top_p %v top_k %d, want the defaults", bad, m.TopP, m.TopK)
		}
	}
}

// AN AGENT STEP TAKES ITS TEMPERATURE TOO: the model line's `temperature T`
// reached only llm tasks, and an agent step on a free model sampled at the
// host's default (2026-11-05). Mutation check: drop the SetMetadata in
// pinTaskModel, or withTaskTemperature's ctx value, and this fails.
func TestAnAgentStepTakesItsTemperature(t *testing.T) {
	step := &Session{ID: "workflow:w:p:fix", Metadata: map[string]interface{}{}}
	if err := pinTaskModel(step, "openrouter:nvidia/nemotron-3.5-lightning:free thinking off temperature 0.2", "greg"); err != nil {
		t.Fatal(err)
	}
	ctx := withTaskTemperature(context.Background(), step)
	if got, _ := ctx.Value(sharedctx.BuddyTemperatureKey).(float64); got != 0.2 {
		t.Fatalf("the turn's temperature = %v, want 0.2", got)
	}
	if e, _ := step.GetMetadataValue(sessionEffortKey); e != "off" {
		t.Fatalf("thinking off still applies: %v", e)
	}
	// None on the line: the agent's own temperature stays.
	plain := &Session{ID: "workflow:w:p:other", Metadata: map[string]interface{}{}}
	if err := pinTaskModel(plain, "openrouter:nvidia/nemotron-3.5-lightning:free", "greg"); err != nil {
		t.Fatal(err)
	}
	ctx = context.WithValue(context.Background(), sharedctx.BuddyTemperatureKey, 0.6)
	if got, _ := withTaskTemperature(ctx, plain).Value(sharedctx.BuddyTemperatureKey).(float64); got != 0.6 {
		t.Fatalf("no temperature on the line keeps the agent's: %v", got)
	}
}

// A step's line with no id sets options on the run's --model; a line with an
// id keeps its own model; no line takes the run's.
func TestAStepLineWithNoIDKeepsTheRunsModel(t *testing.T) {
	cases := []struct{ step, run, want string }{
		{"thinking medium", "openrouter:deepseek/deepseek-v4.1-flash", "openrouter:deepseek/deepseek-v4.1-flash thinking medium"},
		{"throughput thinking low", "qwen/qwen3.8-27b", "qwen/qwen3.8-27b throughput thinking low"},
		{"thinking off", "", "thinking off"},
		{"openrouter:qwen/qwen3.8-27b thinking off", "openrouter:deepseek/deepseek-v4.1-flash", "openrouter:qwen/qwen3.8-27b thinking off"},
		{"", "openrouter:deepseek/deepseek-v4.1-flash", "openrouter:deepseek/deepseek-v4.1-flash"},
		{"", "", ""},
	}
	for _, c := range cases {
		got := stepModel(c.step, c.run)
		if got != c.want {
			t.Errorf("stepModel(%q, %q) = %q, want %q", c.step, c.run, got, c.want)
		}
		if m := parseTaskModel(got); c.step == "thinking medium" && (m.ID != c.run || m.Effort != "medium") {
			t.Errorf("%q parses to id %q effort %q", got, m.ID, m.Effort)
		}
	}
}
