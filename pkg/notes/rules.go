package notes

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// RuleBook keeps a project's lasting rules in its instructions file
// (AGENTS.md), which the agent reads at every turn and the person reads and
// reviews in git. Notes end with the conversation; a rule told once for
// later ("always run tests with -race") must not. Left to the model, the
// rule went into notes, or the model said it would edit AGENTS.md and
// ended the turn without doing it (live 2026-09-29) — so the harness writes.
type RuleBook interface {
	// Add appends rule to the instructions file at path, under
	// RulesHeading; a rule the file already holds is not added twice.
	Add(path, rule string) error
	// Rules are the rules kept in the file at path, in order; none when the
	// file or the section is missing.
	Rules(path string) ([]string, error)
	// Replace puts rule where the first of old stands and removes the rest
	// of old, inside the RulesHeading section only. A rule the section
	// already holds stays where it is. With none of old found it adds rule.
	Replace(path string, old []string, rule string) error
}

// RulesHeading is the section the kept rules go under.
const RulesHeading = "## Rules kept by Memdoor"

type markdownRuleBook struct{ mu sync.Mutex }

// NewMarkdownRuleBook writes rules into a Markdown instructions file.
func NewMarkdownRuleBook() RuleBook { return &markdownRuleBook{} }

func (b *markdownRuleBook) Add(path, rule string) error {
	rule = strings.TrimSpace(rule)
	if path == "" {
		return errors.New("no instructions file to keep the rule in")
	}
	if rule == "" {
		return errors.New("an empty rule")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	text := string(raw)
	if strings.Contains(text, rule) {
		return nil
	}
	return writeRules(path, withRule(text, rule))
}

func (b *markdownRuleBook) Rules(path string) ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return RulesIn(string(raw)), nil
}

func (b *markdownRuleBook) Replace(path string, old []string, rule string) error {
	rule = strings.TrimSpace(rule)
	if path == "" {
		return errors.New("no instructions file to keep the rule in")
	}
	if rule == "" {
		return errors.New("an empty rule")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	text := string(raw)
	next := replaceRules(text, old, rule)
	if next == text {
		return nil
	}
	return writeRules(path, next)
}

// writeRules writes the file and makes its folder: .memdoor/ does not exist
// yet in a folder below the project's root.
func writeRules(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(text), 0o644)
}

// RulesIn are the rules under RulesHeading in an instructions file's text.
func RulesIn(text string) []string {
	start, end := rulesSection(text)
	var rules []string
	for _, item := range ruleItems(text[start:end]) {
		if r := ruleOf(item); r != "" {
			rules = append(rules, r)
		}
	}
	return rules
}

// rulesSection is where the RulesHeading section's body starts and ends in
// text; an empty range when there is none.
func rulesSection(text string) (start, end int) {
	at := strings.Index(text, RulesHeading)
	if at < 0 {
		return 0, 0
	}
	start = at + len(RulesHeading)
	if next := strings.Index(text[start:], "\n## "); next >= 0 {
		return start, start + next + 1
	}
	return start, len(text)
}

// ruleItems cuts a section's body into pieces that join back to it: each
// "- " item with its continuation lines, and what stands between items.
func ruleItems(body string) []string {
	var items []string
	inItem := false
	for _, line := range strings.SplitAfter(body, "\n") {
		blank := strings.TrimSpace(line) == ""
		starts := strings.HasPrefix(line, "- ")
		if len(items) == 0 || starts || (inItem && blank) {
			items = append(items, line)
		} else {
			items[len(items)-1] += line
		}
		inItem = starts || (inItem && !blank)
	}
	return items
}

// ruleOf is the rule an item holds, or "" when the piece is not an item.
func ruleOf(item string) string {
	if !strings.HasPrefix(item, "- ") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(item, "- "))
}

func replaceRules(text string, old []string, rule string) string {
	gone := map[string]bool{}
	for _, o := range old {
		if o = strings.TrimSpace(o); o != rule {
			gone[o] = true
		}
	}
	start, end := rulesSection(text)
	kept := false
	items := ruleItems(text[start:end])
	for _, item := range items {
		kept = kept || ruleOf(item) == rule
	}
	var body strings.Builder
	for _, item := range items {
		if r := ruleOf(item); r == "" || !gone[r] {
			body.WriteString(item)
			continue
		}
		if !kept {
			body.WriteString("- " + rule + "\n")
			kept = true
		}
	}
	if !kept {
		return withRule(text, rule)
	}
	return text[:start] + body.String() + text[end:]
}

// withRule is text with rule at the end of the RulesHeading section, the
// section added at the end when the file has none.
func withRule(text, rule string) string {
	line := "- " + rule + "\n"
	at := strings.Index(text, RulesHeading)
	if at < 0 {
		if text == "" {
			return RulesHeading + "\n\n" + line
		}
		return strings.TrimRight(text, "\n") + "\n\n" + RulesHeading + "\n\n" + line
	}
	end := len(text)
	if next := strings.Index(text[at+len(RulesHeading):], "\n## "); next >= 0 {
		end = at + len(RulesHeading) + next + 1
	}
	section := strings.TrimRight(text[:end], "\n") + "\n" + line
	if end == len(text) {
		return section
	}
	return section + "\n" + text[end:]
}
