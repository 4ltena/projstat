// Package model defines the shared types passed between scan, classify, and server.
package model

type Stage string

const (
	StagePlanning Stage = "planning"
	StageCoding   Stage = "coding"
	StageDone     Stage = "done"
)

type Confidence string

const (
	ConfHigh   Confidence = "high"
	ConfMedium Confidence = "medium"
	ConfLow    Confidence = "low"
)

// Signals is the raw evidence collected for one project.
type Signals struct {
	SpecCount        int    `json:"specCount"`
	PlanCount        int    `json:"planCount"`
	LatestSpec       string `json:"latestSpec"` // "YYYY-MM-DD" or ""
	LatestPlan       string `json:"latestPlan"`
	HasProgress      bool   `json:"hasProgress"`
	TasksTotal       int    `json:"tasksTotal"`
	TasksComplete    int    `json:"tasksComplete"`
	AllComplete      bool   `json:"allComplete"`
	ReadyToMerge     bool   `json:"readyToMerge"`
	HasFinalfix      bool   `json:"hasFinalfix"`
	IsGitRepo        bool   `json:"isGitRepo"`
	CommitCount      int    `json:"commitCount"`
	LastCommitUnix   int64  `json:"lastCommitUnix"`
	Branch           string `json:"branch"`
	OnFeatureBranch  bool   `json:"onFeatureBranch"`
	Dirty            bool   `json:"dirty"`
	HasCode          bool   `json:"hasCode"`
	Lang             string `json:"lang"`
	HasReadme        bool   `json:"hasReadme"`
	HasClaudeMd      bool   `json:"hasClaudeMd"`
	DoneKeyword      bool   `json:"doneKeyword"`
	LastActivityUnix int64  `json:"lastActivityUnix"`
}

// Result is the classifier output for one project.
type Result struct {
	Stage      Stage      `json:"stage"`
	SubStage   string     `json:"subStage"`
	Confidence Confidence `json:"confidence"`
}

// Project is the full record served to the UI.
type Project struct {
	Path       string     `json:"path"`
	Name       string     `json:"name"`
	Category   string     `json:"category"`
	Stage      Stage      `json:"stage"`
	SubStage   string     `json:"subStage"`
	Confidence Confidence `json:"confidence"`
	Summary    string     `json:"summary"`
	Signals    Signals    `json:"signals"`

	// Live reports that a Claude Code session is currently open in this project.
	// It is a decoration only: the event layer must never move Stage, SubStage
	// or Confidence, which the scan layer alone owns.
	Live bool `json:"live"`
}
