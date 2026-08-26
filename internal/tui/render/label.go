package render

import (
	"github.com/4ltena/projstat/internal/classify"
	"github.com/4ltena/projstat/internal/health"
)

// subStageLabels maps the classifier's Japanese constants to the board's
// English labels.
//
// The mapping lives here rather than in classify because the classifier's
// constant values are what the web UI, the JSON API and PROGRESS.md all
// already show. Renaming them there would break every one of those.
var subStageLabels = map[string]string{
	classify.SubIdea:   "1 Idea",
	classify.SubSpec:   "2 Spec",
	classify.SubPlan:   "3 Plan",
	classify.SubImpl:   "4 Impl",
	classify.SubReview: "5 Review",
	classify.SubDone:   "6 Done",
	classify.SubMaint:  "7 Maint",
}

// SubStageLabel is the English label for a classifier sub-stage.
func SubStageLabel(jp string) string {
	if en, ok := subStageLabels[jp]; ok {
		return en
	}
	return "?"
}

// HealthMark is a single column standing in for a health level, so a list can
// carry it without spending width on words.
func HealthMark(l health.Level) string {
	switch l {
	case health.OffTrack:
		return "!"
	case health.AtRisk:
		return "~"
	case health.OnTrack:
		return "+"
	case health.Dormant:
		return "."
	default:
		return "?"
	}
}
