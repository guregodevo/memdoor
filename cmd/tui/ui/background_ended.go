package ui

import (
	"fmt"
	"strings"
)

// backgroundEndedMsg is a command a shell call left running in the background
// saying it has ended: the call's input and how it ended ("exit 0", "exit 2",
// "signal: killed"). Issue #461.
type backgroundEndedMsg struct {
	input string
	how   string
}

// ruleKeptMsg is a rule the gateway kept after its turn was interrupted or
// failed (gateway/keep_rules.go): the line to show.
type ruleKeptMsg struct{ line string }

// backgroundEndedLine is the one line the window writes for it. The command
// is named by its description when the call gave one.
func backgroundEndedLine(input, how string) string {
	name := commandDescription(input)
	if name == "" {
		name = strings.Join(strings.Fields(stringField(input, "command")), " ")
	}
	name = cutTo(name, 80)
	var code int
	switch _, err := fmt.Sscanf(how, "exit %d", &code); {
	case err != nil:
		return fmt.Sprintf("Background command %q ended (%s)", name, how)
	case code == 0:
		return fmt.Sprintf("Background command %q completed (exit code 0)", name)
	default:
		return fmt.Sprintf("Background command %q failed (exit code %d)", name, code)
	}
}
