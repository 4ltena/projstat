package classify

import (
	"testing"

	"github.com/4ltena/projstat/internal/model"
)

const now = int64(1_750_000_000) // 固定の現在時刻
const day = int64(86400)

func TestClassify_Ladder(t *testing.T) {
	cases := []struct {
		name string
		s    model.Signals
		want model.Stage
		sub  string
	}{
		{"① idea", model.Signals{IsGitRepo: true, LastActivityUnix: now}, model.StagePlanning, SubIdea},
		{"② spec only", model.Signals{SpecCount: 2, LastActivityUnix: now}, model.StagePlanning, SubSpec},
		{"③ plan ready", model.Signals{SpecCount: 2, PlanCount: 1, LastActivityUnix: now}, model.StagePlanning, SubPlan},
		{"④ implementing", model.Signals{PlanCount: 1, HasProgress: true, TasksTotal: 9, TasksComplete: 3, OnFeatureBranch: true, LastActivityUnix: now}, model.StageCoding, SubImpl},
		{"⑤ pre-merge", model.Signals{PlanCount: 1, HasProgress: true, TasksTotal: 5, TasksComplete: 5, AllComplete: true, OnFeatureBranch: true, Branch: "feat/x", LastActivityUnix: now}, model.StageCoding, SubReview},
		{"⑥ done merged", model.Signals{PlanCount: 1, HasProgress: true, TasksTotal: 5, TasksComplete: 5, AllComplete: true, Branch: "main", HasCode: true, LastActivityUnix: now}, model.StageDone, SubDone},
		{"④ plan+code no sdd", model.Signals{PlanCount: 1, HasCode: true, LastActivityUnix: now}, model.StageCoding, SubImpl},
		{"④ spec+code no plan", model.Signals{SpecCount: 1, HasCode: true, LastActivityUnix: now}, model.StageCoding, SubImpl},
		{"⑥ mature idle no sp", model.Signals{IsGitRepo: true, HasCode: true, CommitCount: 50, HasReadme: true, LastActivityUnix: now - 60*day}, model.StageDone, SubDone},
		// 全タスク完了だが明示マーカー「ALL TASKS COMPLETE」が無いケース（実データの Game/lecshare 等）
		{"⑦ all-by-count merged active", model.Signals{HasProgress: true, TasksTotal: 9, TasksComplete: 9, ReadyToMerge: true, HasFinalfix: true, Branch: "main", HasCode: true, CommitCount: 28, LastActivityUnix: now, LastCommitUnix: now}, model.StageDone, SubMaint},
		{"⑤ all-by-count on feature", model.Signals{HasProgress: true, TasksTotal: 6, TasksComplete: 6, OnFeatureBranch: true, Branch: "feature/x", LastActivityUnix: now}, model.StageCoding, SubReview},
		// コード持ちは「① アイデア」にしない（設計: アイデアはコード無しの段階）
		{"④ code only no sp", model.Signals{HasCode: true, Lang: "node", LastActivityUnix: now}, model.StageCoding, SubImpl},
		{"⑥ code done-keyword no sp", model.Signals{HasCode: true, DoneKeyword: true, LastActivityUnix: now}, model.StageDone, SubDone},
	}
	for _, c := range cases {
		got := Classify(c.s, now)
		if got.Stage != c.want || got.SubStage != c.sub {
			t.Errorf("%s: got stage=%s sub=%q, want stage=%s sub=%q", c.name, got.Stage, got.SubStage, c.want, c.sub)
		}
	}
}
