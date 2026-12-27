package ui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"memdoor/pkg/price"
)

// The picker: search opens the models, enter opens a model's hosts,
// shift+arrows reorder, s cycles how hosts are chosen, enter pins with
// exactly that preference.
func TestModelPickerFlow(t *testing.T) {
	var pinned []string
	hostsAsked := ""
	m := NewPage(PageConfig{Agent: "coder", Ops: Ops{
		ModelCatalog: func(q, provider string) ([]CatalogModel, error) {
			return []CatalogModel{{ID: "z-ai/glm-5.3", Name: "GLM 5.3", Context: 1310720, Band: "$$"}, {ID: "z-ai/glm-5.3-flash", Name: "GLM 5.3 Flash", Context: 1310720, Band: "$"}}, nil
		},
		ModelHosts: func(id string) ([]ModelHost, error) {
			hostsAsked = id
			return []ModelHost{{Slug: "baidu", Name: "Baidu", Tools: true, Band: "$$"}, {Slug: "morph", Name: "Morph", Tools: true, Band: "$$"}, {Slug: "together", Name: "Together", Tools: true, Band: "$$$", Excluded: true}}, nil
		},
		PinModel: func(id, sortBy, order string) (string, error) {
			pinned = []string{id, sortBy, order}
			return "pinned", nil
		},
	}})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = next.(Model)
	run := func(msg tea.Msg) tea.Cmd { n, c := m.Update(msg); m = n.(Model); return c }
	cmd := m.openModelSearch("glm", "")
	run(cmd())
	if m.routePicker == nil || m.routePicker.mode != pickerModels || len(m.routePicker.models) != 2 {
		t.Fatalf("the search opens the models: %+v", m.routePicker)
	}
	if v := m.View(); !strings.Contains(v, "z-ai/glm-5.3-flash") || !strings.Contains(v, "enter pins (OpenRouter: its hosts)") {
		t.Fatalf("the picker is drawn:\n%s", v)
	}
	run(tea.KeyMsg{Type: tea.KeyDown})
	if cmd = run(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil {
		t.Fatal("enter on a model fetches its hosts")
	}
	run(cmd())
	if hostsAsked != "z-ai/glm-5.3-flash" || m.routePicker.mode != pickerHosts || len(m.routePicker.hosts) != 3 {
		t.Fatalf("hosts of the chosen model: asked=%q %+v", hostsAsked, m.routePicker)
	}
	// Drag morph above baidu; the excluded host cannot be dragged.
	run(tea.KeyMsg{Type: tea.KeyDown})
	run(tea.KeyMsg{Type: tea.KeyShiftUp})
	if m.routePicker.hosts[0].Slug != "morph" || !m.routePicker.reordered || m.routePicker.index != 0 {
		t.Fatalf("shift+up moves the host up and follows it: %+v", m.routePicker.hosts)
	}
	run(tea.KeyMsg{Type: tea.KeyDown})
	run(tea.KeyMsg{Type: tea.KeyDown})
	run(tea.KeyMsg{Type: tea.KeyShiftUp})
	if m.routePicker.hosts[2].Slug != "together" {
		t.Fatal("a host the policy never uses stays where it is")
	}
	run(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	if v := m.View(); !strings.Contains(v, "your order") {
		t.Fatalf("a reordered list is 'your order':\n%s", v)
	}
	if cmd = run(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil {
		t.Fatal("enter pins")
	}
	run(cmd())
	if len(pinned) != 3 || pinned[0] != "z-ai/glm-5.3-flash" || pinned[1] != "throughput" || pinned[2] != "morph,baidu" {
		t.Fatalf("pinned with the picker's preference: %v", pinned)
	}
	if m.routePicker != nil {
		t.Fatal("the picker closes on pin")
	}
	// r resets; esc closes without pinning.
	run(m.openModelHosts("z-ai/glm-5.3")())
	run(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	run(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	run(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if m.routePicker.sortIdx != 0 {
		t.Fatal("r resets the preference")
	}
	pinned = nil
	run(tea.KeyMsg{Type: tea.KeyEsc})
	if m.routePicker != nil || pinned != nil {
		t.Fatal("esc closes without pinning")
	}
}

// A bare /model-search is a picker of providers (the maintainer, 2026-10-03: "the
// user doesn't know the provider name; it should be without inputting
// text"): enter opens a provider's models, esc there goes back, a provider
// not connected says how to connect it. The provider's models come back
// through provider= with no query: a query is matched against model names,
// and Anthropic's ids (claude-*) never contain "anthropic".
func TestProviderPickerThenAProvidersModels(t *testing.T) {
	searched := ""
	m := NewPage(PageConfig{Agent: "coder", Ops: Ops{
		ModelProviders: func() ([]ProviderSummary, error) {
			return []ProviderSummary{{ID: "anthropic", Name: "Anthropic", Models: 13}, {ID: "deepseek", Name: "DeepSeek", Connected: true, Models: 2}, {ID: "openrouter", Name: "OpenRouter", Connected: true, Active: true, Models: 380}}, nil
		},
		ModelCatalog: func(q, provider string) ([]CatalogModel, error) {
			searched = provider
			if q != "" || provider != "deepseek" {
				t.Fatalf("the provider picker asks for the provider's whole list: q=%q provider=%q", q, provider)
			}
			return []CatalogModel{{ID: "deepseek-flash", Provider: "deepseek", Name: "DeepSeek Flash", Context: 1048576}}, nil
		},
		Route: func(arg string) (string, error) { return "pinned " + arg, nil },
	}})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = next.(Model)
	run := func(msg tea.Msg) tea.Cmd { n, c := m.Update(msg); m = n.(Model); return c }
	cmd := m.openProviderPicker()
	run(cmd())
	if m.routePicker == nil || m.routePicker.mode != pickerProviders || len(m.routePicker.providers) != 3 || m.routePicker.index != 1 {
		t.Fatalf("the providers, cursor on the first connected: %+v", m.routePicker)
	}
	if v := m.View(); !strings.Contains(v, "Your providers") || !strings.Contains(v, "2 models") || !strings.Contains(v, "answering now") {
		t.Fatalf("drawn:\n%s", v)
	}
	// Enter on a provider that is not connected says how.
	run(tea.KeyMsg{Type: tea.KeyUp})
	run(tea.KeyMsg{Type: tea.KeyEnter})
	if m.routePicker != nil || !strings.Contains(m.messages[len(m.messages)-1].Content, "/connect anthropic") {
		t.Fatalf("not connected → /connect: %+v", m.messages[len(m.messages)-1].Content)
	}
	// Enter on a connected one opens its models; enter there pins provider:id.
	run(m.openProviderPicker()())
	if cmd = run(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil || searched != "" {
		t.Fatal("enter opens the provider's models")
	}
	run(cmd())
	if searched != "deepseek" || m.routePicker == nil || m.routePicker.mode != pickerModels || !m.routePicker.fromProviders || m.routePicker.provider != "deepseek" {
		t.Fatalf("the provider's whole list, from the providers picker: %q %+v", searched, m.routePicker)
	}
	if v := m.View(); !strings.Contains(v, "deepseek's models") || !strings.Contains(v, "esc back to providers") {
		t.Fatalf("drawn:\n%s", v)
	}
	if cmd = run(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil {
		t.Fatal("enter pins")
	}
	if r, ok := cmd().(routeResultMsg); !ok || r.summary != "pinned deepseek:deepseek-flash" {
		t.Fatalf("pinned under its provider: %+v", cmd())
	}
}

// A price is drawn in the currency its provider states: a euro figure with
// a dollar sign reads as a different price.
func TestThePriceCellKeepsTheCurrency(t *testing.T) {
	if got := priceCell(0.2, 0.6, "", false); got != "  $0.20 / $0.60  " {
		t.Fatalf("dollars as before: %q", got)
	}
	if got := priceCell(0.09, 0.28, price.EUR, false); got != "  €0.09 / €0.28  " {
		t.Fatalf("euros: %q", got)
	}
}

// /model <id> for an id OpenRouter does not serve and another provider
// lists pins it there (aimlapi:alibaba/qwen-plus, live 2026-11-09: "no model"
// while /model-search listed it); /model-search <id> lists it instead.
func TestAModelListedElsewhereIsPinnedOnItsProvider(t *testing.T) {
	var routed []string
	searched := ""
	m := NewPage(PageConfig{Agent: "coder", Ops: Ops{
		ModelHosts: func(id string) ([]ModelHost, error) {
			return nil, &ListedElsewhere{Provider: "aimlapi", ID: id}
		},
		ModelCatalog: func(q, provider string) ([]CatalogModel, error) {
			searched = q
			return []CatalogModel{{ID: q, Provider: "aimlapi", Name: "Qwen Plus"}}, nil
		},
		Route: func(arg string) (string, error) { routed = append(routed, arg); return "pinned " + arg, nil },
	}})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = next.(Model)
	run := func(msg tea.Msg) tea.Cmd { n, c := m.Update(msg); m = n.(Model); return c }

	cmd := m.openModelHosts("alibaba/qwen-plus")
	pin := run(cmd())
	if pin == nil || m.routePicker != nil {
		t.Fatalf("an id listed elsewhere closes the picker and pins: %+v", m.routePicker)
	}
	if r, ok := pin().(routeResultMsg); !ok || r.summary != "pinned aimlapi:alibaba/qwen-plus" {
		t.Fatalf("pinned under its provider: %+v", r)
	}

	routed = nil
	m.input.SetValue("/model-search alibaba/qwen-plus")
	cmd = run(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("/model-search <id> asks for the hosts")
	}
	search := run(cmd())
	if search == nil {
		t.Fatal("an id listed elsewhere opens the search")
	}
	run(search())
	if len(routed) != 0 || searched != "alibaba/qwen-plus" || m.routePicker == nil || m.routePicker.mode != pickerModels {
		t.Fatalf("/model-search lists it and pins nothing: routed=%v searched=%q %+v", routed, searched, m.routePicker)
	}
}

// A bare /model opens the models to scroll and pick from; enter pins the
// row under the cursor by the argument /model takes for it.
func TestBareModelPicksFromTheList(t *testing.T) {
	var routed []string
	m := NewPage(PageConfig{Agent: "coder", Ops: Ops{
		Route: func(arg string) (string, error) { routed = append(routed, arg); return "pinned", nil },
		ModelLadder: func() ([]LadderChoice, error) {
			return []LadderChoice{
				{Label: "deepseek · deepseek-flash", Pin: "1", Current: true, Reason: "pinned by you"},
				{Label: "chatgpt · gpt-6.2-sol", Pin: "2"},
			}, nil
		},
	}})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = next.(Model)
	run := func(msg tea.Msg) tea.Cmd { n, c := m.Update(msg); m = n.(Model); return c }
	cmd := m.runNetworkCmd([]string{"/model"})
	run(cmd())
	if m.routePicker == nil || m.routePicker.mode != pickerLadder || len(m.routePicker.ladder) != 2 {
		t.Fatalf("bare /model opens the list: %+v", m.routePicker)
	}
	if v := m.View(); !strings.Contains(v, "chatgpt · gpt-6.2-sol") || !strings.Contains(v, "enter pins for this conversation") {
		t.Fatalf("the list is drawn:\n%s", v)
	}
	run(tea.KeyMsg{Type: tea.KeyDown})
	cmd = run(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter pins the row")
	}
	run(cmd())
	if len(routed) != 1 || routed[0] != "2" {
		t.Fatalf("enter pins the row under the cursor: routed=%v", routed)
	}
}

// A bare /model with nothing to pick says so and opens no picker; a failed
// read says why; esc closes the list without pinning anything.
func TestBareModelNegativeCases(t *testing.T) {
	cases := []struct {
		name   string
		ladder func() ([]LadderChoice, error)
		want   string
	}{
		{"empty ladder", func() ([]LadderChoice, error) { return nil, nil }, "no model to pick"},
		{"read fails", func() ([]LadderChoice, error) { return nil, errors.New("gateway unreachable") }, "gateway unreachable"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			routed := 0
			m := NewPage(PageConfig{Agent: "coder", Ops: Ops{
				Route:       func(arg string) (string, error) { routed++; return "", nil },
				ModelLadder: c.ladder,
			}})
			next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			m = next.(Model)
			cmd := m.runNetworkCmd([]string{"/model"})
			n, _ := m.Update(cmd())
			m = n.(Model)
			if m.routePicker != nil {
				t.Fatalf("no picker opens: %+v", m.routePicker)
			}
			if !strings.Contains(m.View(), c.want) {
				t.Fatalf("the reason is said, want %q:\n%s", c.want, m.View())
			}
			if routed != 0 {
				t.Fatalf("nothing is pinned: routed %d times", routed)
			}
		})
	}
}

func TestBareModelEscPinsNothing(t *testing.T) {
	routed := 0
	m := NewPage(PageConfig{Agent: "coder", Ops: Ops{
		Route: func(arg string) (string, error) { routed++; return "", nil },
		ModelLadder: func() ([]LadderChoice, error) {
			return []LadderChoice{{Label: "a", Pin: "1", Current: true}, {Label: "b", Pin: "2"}}, nil
		},
	}})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = next.(Model)
	run := func(msg tea.Msg) tea.Cmd { n, c := m.Update(msg); m = n.(Model); return c }
	run(m.runNetworkCmd([]string{"/model"})())
	run(tea.KeyMsg{Type: tea.KeyDown})
	run(tea.KeyMsg{Type: tea.KeyEsc})
	if m.routePicker != nil || routed != 0 {
		t.Fatalf("esc closes and pins nothing: picker=%+v routed=%d", m.routePicker, routed)
	}
}

// Without the ladder op a bare /model keeps the text list it always printed.
func TestBareModelWithoutLadderKeepsTheText(t *testing.T) {
	asked := ""
	m := NewPage(PageConfig{Agent: "coder", Ops: Ops{
		Route: func(arg string) (string, error) { asked = arg; return "the ladder", nil },
	}})
	cmd := m.runNetworkCmd([]string{"/model"})
	if cmd == nil || m.routePicker != nil {
		t.Fatal("no picker without the op")
	}
	cmd()
	if asked != "" {
		t.Fatalf("a bare /model asks the route for the ladder: %q", asked)
	}
}
