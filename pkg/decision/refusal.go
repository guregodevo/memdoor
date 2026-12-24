package decision

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Refusal is a provider standing down: its key or model was refused, and it
// is not asked again before Until.
type Refusal struct {
	Why   string    `json:"why"`
	Until time.Time `json:"until"`
}

// Refusing is a Provider that says when it is standing down and why, for
// status displays (issue #484: "decisions: off" named no cause).
type Refusing interface {
	Refusal() (Refusal, bool)
}

// ProviderRefusal is one provider's refusal, by the provider's id.
type ProviderRefusal struct {
	ID string
	Refusal
}

// Refusals lists what a Service's providers were refused, in their order.
type Refusals interface {
	Refusals() []ProviderRefusal
}

func (s *service) Refusals() []ProviderRefusal {
	var out []ProviderRefusal
	for _, p := range s.order {
		if r, ok := p.(Refusing); ok {
			if ref, refused := r.Refusal(); refused {
				out = append(out, ProviderRefusal{ID: p.ID(), Refusal: ref})
			}
		}
	}
	return out
}

// refusalWhyMax bounds the provider's own words in a refusal.
const refusalWhyMax = 200

// RefusalWhy is a refusal in words: the status, then what the provider said
// (its error message when the body is the usual JSON, else the body), on one
// line and bounded. The provider's words are what tell a person what to do:
// "Free tier users do not have access to this model. Buy credit at …".
func RefusalWhy(code int, raw []byte) string {
	msg := strings.TrimSpace(string(raw))
	var body struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(raw, &body) == nil {
		var obj struct {
			Message string `json:"message"`
		}
		var text string
		switch {
		case json.Unmarshal(body.Error, &obj) == nil && obj.Message != "":
			msg = obj.Message
		case json.Unmarshal(body.Error, &text) == nil && text != "":
			msg = text
		case body.Message != "":
			msg = body.Message
		}
	}
	msg = strings.Join(strings.Fields(msg), " ")
	if len(msg) > refusalWhyMax {
		msg = strings.ToValidUTF8(msg[:refusalWhyMax], "") + "…"
	}
	if msg == "" {
		return fmt.Sprintf("HTTP %d", code)
	}
	return fmt.Sprintf("HTTP %d: %s", code, msg)
}
