package gateway

import (
	"memdoor/gateway/providers"
	"memdoor/pkg/decision"
	"memdoor/pkg/decision/systemone"
)

// autoDecisionModel picks the decision provider; there is no setting.
//
// THE PERSON'S OWN KEY FIRST (the maintainer, 2026-10-03: "Jev at user key by default",
// "jev decision model is not pro"). A decision key, or the OpenRouter key they
// code with, judges on their own account. Never through the broker: no seat
// supplies a key (the maintainer, 2026-10-04: "Pro seat never offer key. It's always
// with user key"). On a company's vendor
// key a decision key the gateway was given explicitly judges, else a
// connected provider that serves a decision model, the engine's own first
// (connectedDecisionProviders), and last the coding OpenRouter key
// (newDecisionService's resolver).
//
// "" when none: decisions stay off and every consumer behaves as it did before
// the feature existed.
func autoDecisionModel(direct decision.Provider, codingKey bool) string {
	vendor := providers.VendorMode()
	switch {
	case direct != nil && direct.Ready() && !(codingKey && vendor):
		return systemone.ProviderID
	}
	return ""
}
