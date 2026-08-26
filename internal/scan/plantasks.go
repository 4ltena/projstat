package scan

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/4ltena/projstat/internal/model"
)

// planTaskRe matches the two shapes an implementation plan writes a task in:
// a heading ("## Task 3: title") and a checkbox ("- [ ] Task 3: title").
//
// It deliberately anchors on "Task" and refuses "Step", because plans nest
// steps under tasks and counting steps would report a plan with 7 tasks as
// having 40. Bold markers around the label are tolerated.
var planTaskRe = regexp.MustCompile(`(?i)^(?:#{2,4}\s+|-\s*\[([ x])\]\s*)\**\s*task\s+(\d+)\s*:\s*(.*)$`)

// fenceMarkerRe matches a fenced-code-block delimiter line (``` or ~~~,
// optionally followed by a language tag). It is used only to toggle whether
// ParsePlanTasks is currently inside a fence, never to extract a task from.
var fenceMarkerRe = regexp.MustCompile("^(```|~~~)")

// ParsePlanTasks reads task rows out of a docs/superpowers/plans/*.md body.
// The second return value reports whether MaxTaskRows cut the result short,
// matching the ledger path's ParseProgress so a later renderer can print
// "… more rows not shown" regardless of which source fed the board.
//
// This is the secondary source, used only when a project has no
// .superpowers/sdd/progress.md. Plans have no state vocabulary beyond the
// checkbox, so every heading-form task is reported as pending: claiming
// otherwise would show progress the file does not record.
//
// Lines inside fenced code blocks are skipped. This matters in practice, not
// just in theory: a real plan in this repo embeds a Skill document as a
// ```markdown sample, and that sample shows a worked ledger example line
// ("- [x] Task 4: ... — complete") to illustrate progress.md syntax. Without
// fence tracking, planTaskRe cannot tell that quoted example apart from a
// real task, and would put a task 4 on the board that this plan does not
// define, mark it complete, and disagree with the plan's actual task
// numbering (its real tasks are numbered from 23). If a fence is left
// unbalanced, the remainder of the document is treated as still inside it and
// ignored — missing a few real tasks is an acceptable trade against
// inventing a completed one that never existed.
func ParsePlanTasks(text string) ([]model.Task, bool) {
	entries := map[int]model.Task{}
	inFence := false
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if fenceMarkerRe.MatchString(line) {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		m := planTaskRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		n, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		state := "pending"
		if strings.EqualFold(m[1], "x") {
			state = "complete"
		}
		title := strings.TrimSpace(strings.Trim(strings.TrimSpace(m[3]), "*"))
		entries[n] = model.Task{Number: n, Title: title, State: state}
	}

	numbers := make([]int, 0, len(entries))
	for n := range entries {
		numbers = append(numbers, n)
	}
	sort.Ints(numbers)
	truncated := false
	if len(numbers) > MaxTaskRows {
		numbers = numbers[:MaxTaskRows]
		truncated = true
	}
	out := make([]model.Task, 0, len(numbers))
	for _, n := range numbers {
		out = append(out, entries[n])
	}
	return out, truncated
}
