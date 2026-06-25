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
	// Matches lines like "Task 3: complete", "- Task 3 (decompose): in-progress".
	taskLineRe = regexp.MustCompile(`(?i)^[-\s]*task\s+(\d+)\b[^:]*:\s*(complete|in-progress|pending)`)
	mergeRe    = regexp.MustCompile(`(?i)ready to merge\s*=?\s*yes`)
)

// ParseProgress extracts task counts and flags from progress.md text.
// When a task number appears multiple times, the last occurrence wins.
func ParseProgress(text string) ProgressInfo {
	var info ProgressInfo
	states := map[int]string{} // task number -> latest state
	for _, line := range strings.Split(text, "\n") {
		if m := taskLineRe.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			n, _ := strconv.Atoi(m[1])
			states[n] = strings.ToLower(m[2])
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
