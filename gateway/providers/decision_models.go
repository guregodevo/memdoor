package providers

import (
	"context"
	"strings"
)

// DecisionModels is the decision models a provider's own model list names,
// in the list's order; none when the list does not mark them (issue #484: a
// model id is data from the provider's list, the constant in decisionRoutes
// is the fallback). Read on 2026-12-24:
//
//	Vercel AI Gateway   "type": "evaluation"
//	AI/ML API           "type": "internal/decisions"
//	EUrouter            "architecture.output_modalities": ["decisions"]
//	Baseten             an id under "decision-models/"
//
// OpenAI lists gpt-6-luna as any other model and LLM Gateway does not list
// typesafe/jev, so neither is read here.
func DecisionModels(ctx context.Context, p Provider) ([]string, error) {
	if _, ok := p.Decisions(); !ok {
		return nil, nil
	}
	switch p.ID {
	case VendorVercel, VendorAIMLAPI, VendorEURouter, "baseten":
	default:
		return nil, nil
	}
	var raw decisionModelList
	if err := getJSON(ctx, modelsURL(p.Base), bearer(p), &raw); err != nil {
		return nil, err
	}
	return raw.decisionModels(p.ID), nil
}

// decisionModelList is the part of a model list that marks a decision model.
type decisionModelList struct {
	Data []struct {
		ID           string `json:"id"`
		Type         string `json:"type"`
		Architecture struct {
			Output []string `json:"output_modalities"`
		} `json:"architecture"`
	} `json:"data"`
}

func (l decisionModelList) decisionModels(providerID string) []string {
	var out []string
	for _, d := range l.Data {
		decides := false
		switch providerID {
		case VendorVercel:
			decides = d.Type == "evaluation"
		case VendorAIMLAPI:
			decides = d.Type == "internal/decisions"
		case VendorEURouter:
			for _, o := range d.Architecture.Output {
				decides = decides || o == "decisions"
			}
		case "baseten":
			decides = strings.HasPrefix(d.ID, "decision-models/")
		}
		if decides && d.ID != "" {
			out = append(out, d.ID)
		}
	}
	return out
}
