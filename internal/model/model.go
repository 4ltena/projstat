// Package model defines the shared types passed between scan, classify, and server.
package model

type Stage string

const (
	StagePlanning Stage = "planning"
	StageCoding   Stage = "coding"
	StageDone     Stage = "done"
)

// DocInfo mirrors what the current-state document says. It lives here rather
// than in currentdoc so model stays a leaf package.
type DocInfo struct {
	Source      string   `json:"source,omitempty"`
	NextAction  []string `json:"nextAction,omitempty"`
	UpdatedUnix int64    `json:"updatedUnix,omitempty"`
	// HasVerification is collected ahead of a consumer: nothing in the tree
	// reads it yet.
	HasVerification bool `json:"hasVerification,omitempty"`
}

// Signals is the raw evidence collected for one project.
type Signals struct {
	SpecCount     int    `json:"specCount"`
	PlanCount     int    `json:"planCount"`
	LatestSpec    string `json:"latestSpec"` // "YYYY-MM-DD" or ""
	LatestPlan    string `json:"latestPlan"`
	HasProgress   bool   `json:"hasProgress"`
	TasksTotal    int    `json:"tasksTotal"`
	TasksComplete int    `json:"tasksComplete"`
	AllComplete   bool   `json:"allComplete"`
	ReadyToMerge  bool   `json:"readyToMerge"`
	Tasks         []Task `json:"tasks,omitempty"`
	// TasksSource is "progress" or "plan". Collected ahead of a consumer:
	// nothing in the tree reads it yet.
	TasksSource     string `json:"tasksSource,omitempty"`
	TasksTruncated  bool   `json:"tasksTruncated,omitempty"`
	HasFinalfix     bool   `json:"hasFinalfix"`
	IsGitRepo       bool   `json:"isGitRepo"`
	CommitCount     int    `json:"commitCount"`
	LastCommitUnix  int64  `json:"lastCommitUnix"`
	Branch          string `json:"branch"`
	OnFeatureBranch bool   `json:"onFeatureBranch"`
	Dirty           bool   `json:"dirty"`
	Ahead           int    `json:"ahead"`
	// Behind is collected ahead of a consumer: nothing in the tree reads it
	// yet.
	Behind      int  `json:"behind"`
	HasUpstream bool `json:"hasUpstream"`
	// DivergenceUnknown is true when HasUpstream is true but the upstream's
	// remote-tracking ref is gone, so Ahead/Behind are unreadable rather than
	// zero. See scan.ParseStatusV2.
	DivergenceUnknown bool    `json:"divergenceUnknown"`
	HasCode           bool    `json:"hasCode"`
	Lang              string  `json:"lang"`
	HasReadme         bool    `json:"hasReadme"`
	DoneKeyword       bool    `json:"doneKeyword"`
	LastActivityUnix  int64   `json:"lastActivityUnix"`
	Doc               DocInfo `json:"doc"`
}

// Result is the classifier output for one project.
type Result struct {
	Stage    Stage  `json:"stage"`
	SubStage string `json:"subStage"`
}

// Project is the full record served to the UI.
type Project struct {
	Path     string  `json:"path"`
	Name     string  `json:"name"`
	Category string  `json:"category"`
	Stage    Stage   `json:"stage"`
	SubStage string  `json:"subStage"`
	Summary  string  `json:"summary"`
	Signals  Signals `json:"signals"`

	// Live reports that a Claude Code session is currently open in this project.
	// It is a decoration only: the event layer must never move Stage or SubStage,
	// which the scan layer alone owns.
	Live bool `json:"live"`
}
