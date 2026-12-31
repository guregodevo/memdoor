package ui

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

// WHAT THE SPINNER SAYS. A running tool is named by what it does and to
// what: "Reading model.go", "Editing rewind.go", "Searching for turnStarts".
// The tool's technical name ("Running read_file") said neither. A shell call
// that describes itself is shown in its own words.

// activityRoom is how many characters a spinner line gives the thing a tool
// works on.
const activityRoom = 60

// toolActivity is the spinner's line for one running tool.
func toolActivity(tool, input string) string {
	on := func(verb string, keys ...string) string {
		for _, k := range keys {
			if s := oneLine(stringField(input, k)); s != "" {
				return verb + " " + cutTo(s, activityRoom)
			}
		}
		return verb
	}
	file := func(verb string) string {
		for _, k := range []string{"file_path", "path"} {
			if s := stringField(input, k); s != "" {
				return verb + " " + cutTo(projectPath(s), activityRoom)
			}
		}
		return verb + " a file"
	}
	switch strings.ToLower(tool) {
	case "bash", "shell", "run", "run_command":
		if d := commandDescription(input); d != "" {
			return cutTo(d, activityRoom)
		}
		return on("Running", "command")
	case "read", "read_file", "jread":
		return file("Reading")
	case "ls":
		return file("Listing")
	case "fetch", "web_fetch":
		if u, err := url.Parse(stringField(input, "url")); err == nil && u.Host != "" {
			return "Fetching " + u.Host
		}
		return "Fetching a page"
	case "grep", "jgrep", "search":
		return on("Searching for", "pattern", "query")
	case "glob":
		return on("Finding files", "pattern")
	case "locate":
		return on("Locating", "query", "pattern")
	case "web_search":
		return on("Searching the web for", "query")
	case "session_search":
		return on("Searching past sessions for", "query")
	case "write", "write_file", "create_file":
		return file("Writing")
	case "apply_patch", "edit", "edit_file", "str_replace", "search_replace":
		if paths := patchTargets(unwrapPatch(input)); len(paths) > 0 {
			return "Editing " + cutTo(listed(paths), activityRoom)
		}
		return file("Editing")
	case "todo_write":
		return "Updating the plan"
	case "todo_read":
		return "Reading the plan"
	case "sessions_spawn":
		return "Starting a subagent"
	case "workflow":
		return on("Running the workflow", "name", "workflow")
	case "cron":
		return "Scheduling a check"
	case "ask_user_question":
		return "Asking you"
	case "memory", "recall":
		return "Recalling"
	case "jlogs":
		return "Reading the logs"
	}
	return "Running " + displayName(tool)
}

// toolsLabel is the line for the tools running now.
func (m Model) toolsLabel() string {
	if len(m.activeTools) != 1 {
		return fmt.Sprintf("Running %d tools", len(m.activeTools))
	}
	for name := range m.activeTools {
		return toolActivity(name, m.activeToolInputs[name])
	}
	return ""
}

// projectPath is a path as read from the project: relative to the window's
// directory when it is under it.
func projectPath(p string) string {
	if rel, err := filepath.Rel(SessionDir(), p); err == nil && filepath.IsAbs(p) && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return p
}

// listed names up to two paths and counts the rest.
func listed(paths []string) string {
	for i, p := range paths {
		paths[i] = projectPath(p)
	}
	if len(paths) > 2 {
		return fmt.Sprintf("%s, %s and %d more", paths[0], paths[1], len(paths)-2)
	}
	return strings.Join(paths, ", ")
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
