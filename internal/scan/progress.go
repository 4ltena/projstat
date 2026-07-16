package scan

import (
	"regexp"
	"strconv"
	"strings"
)

// ProgressInfo summarizes a .superpowers/sdd/progress.md ledger.
type ProgressInfo struct {
	Total        int
	Complete     int
	AllComplete  bool
	ReadyToMerge bool
}

var (
	// Ledgers in the workspace use both "Task 3: complete" and prose-first
	// forms such as "- [x] Task 3: parser — complete".
	taskLineRe        = regexp.MustCompile(`(?i)^(?:-\s*)?(?:\[[ x]\]\s*)?task\s+(\d+)\b`)
	taskStateRe       = regexp.MustCompile(`(?i)^(complete|in-progress|pending)\b`)
	taskSuffixStateRe = regexp.MustCompile(`(?i)(?:—|–|--)\s*(complete|in-progress|pending)\b`)
	mergeRe           = regexp.MustCompile(`(?i)ready to merge\s*=?\s*yes`)
)

// ParseProgress extracts task counts and flags from progress.md text.
// When a task number appears multiple times, the last occurrence wins.
func ParseProgress(text string) ProgressInfo {
	var info ProgressInfo
	states := map[int]string{} // task number -> latest state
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
			states[n] = strings.ToLower(state[1])
			continue
		}
		matches := taskSuffixStateRe.FindAllStringSubmatch(afterColon, -1)
		if len(matches) > 0 {
			states[n] = strings.ToLower(matches[len(matches)-1][1])
		}
	}
	info.Total = len(states)
	for _, st := range states {
		if st == "complete" {
			info.Complete++
		}
	}
	if strings.Contains(strings.ToUpper(text), "ALL TASKS COMPLETE") {
		info.AllComplete = true
	}
	if mergeRe.MatchString(text) {
		info.ReadyToMerge = true
	}
	return info
}
