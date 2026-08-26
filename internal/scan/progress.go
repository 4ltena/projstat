package scan

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/4ltena/projstat/internal/model"
)

// MaxTaskRows bounds how many individual rows a ledger contributes to the
// board. Counts stay exact past the cap; only the rows are dropped.
const MaxTaskRows = 200

// ProgressInfo summarizes a .superpowers/sdd/progress.md ledger.
type ProgressInfo struct {
	Total          int
	Complete       int
	AllComplete    bool
	ReadyToMerge   bool
	Tasks          []model.Task
	TasksTruncated bool
}

var (
	// Ledgers in the workspace use both "Task 3: complete" and prose-first
	// forms such as "- [x] Task 3: parser — complete".
	taskLineRe        = regexp.MustCompile(`(?i)^(?:-\s*)?(?:\[[ x]\]\s*)?task\s+(\d+)\b`)
	taskStateRe       = regexp.MustCompile(`(?i)^(complete|in-progress|pending)\b`)
	taskSuffixStateRe = regexp.MustCompile(`(?i)(?:—|–|--)\s*(complete|in-progress|pending)\b`)
	mergeRe           = regexp.MustCompile(`(?i)ready to merge\s*=?\s*yes`)
)

type taskEntry struct {
	title string
	state string
}

// ParseProgress extracts task counts, rows and flags from progress.md text.
// When a task number appears multiple times, the last occurrence wins.
func ParseProgress(text string) ProgressInfo {
	var info ProgressInfo
	entries := map[int]taskEntry{} // task number -> latest entry
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		m := taskLineRe.FindStringSubmatchIndex(line)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(line[m[2]:m[3]])
		rest := line[m[1]:]
		colon := strings.Index(rest, ":")
		if colon < 0 {
			continue
		}
		afterColon := strings.TrimSpace(rest[colon+1:])
		if state := taskStateRe.FindStringSubmatch(afterColon); state != nil {
			entries[n] = taskEntry{state: strings.ToLower(state[1])}
			continue
		}
		matches := taskSuffixStateRe.FindAllStringSubmatch(afterColon, -1)
		if len(matches) > 0 {
			last := matches[len(matches)-1]
			entries[n] = taskEntry{
				title: trimStateSuffix(afterColon, last[0]),
				state: strings.ToLower(last[1]),
			}
		}
	}

	info.Total = len(entries)
	numbers := make([]int, 0, len(entries))
	for n, e := range entries {
		if e.state == "complete" {
			info.Complete++
		}
		numbers = append(numbers, n)
	}
	sort.Ints(numbers)
	if len(numbers) > MaxTaskRows {
		numbers = numbers[:MaxTaskRows]
		info.TasksTruncated = true
	}
	for _, n := range numbers {
		e := entries[n]
		info.Tasks = append(info.Tasks, model.Task{Number: n, Title: e.title, State: e.state})
	}

	if strings.Contains(strings.ToUpper(text), "ALL TASKS COMPLETE") {
		info.AllComplete = true
	}
	if mergeRe.MatchString(text) {
		info.ReadyToMerge = true
	}
	return info
}

// trimStateSuffix removes the trailing "— complete" style marker so what is
// left is the title the ledger actually wrote.
func trimStateSuffix(afterColon, matched string) string {
	if i := strings.LastIndex(afterColon, matched); i >= 0 {
		return strings.TrimSpace(afterColon[:i])
	}
	return strings.TrimSpace(afterColon)
}
