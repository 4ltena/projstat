// Package classify turns collected Signals into a coarse stage, a detailed
// sub-stage, and a confidence level. Classify is a pure function.
package classify

import "github.com/4ltena/projstat/internal/model"

// Detailed sub-stage labels (①〜⑦).
const (
	SubIdea   = "① アイデア"
	SubSpec   = "② 企画書ドラフト"
	SubPlan   = "③ プラン確定"
	SubImpl   = "④ 実装中"
	SubReview = "⑤ 最終レビュー・マージ前"
	SubDone   = "⑥ 完成"
	SubMaint  = "⑦ 運用・メンテ"
)

const idleSeconds = int64(21 * 86400) // 21日でidle扱い

// Classify runs the stage rules, then raises the confidence floor for projects
// that clearly exist as real work.
func Classify(s model.Signals, nowUnix int64) model.Result {
	r := classifyBase(s, nowUnix)
	// 確信度フロア: 推測ベースで Low になっても、実体のあるコードを持つ／専用の
	// CLAUDE.md が整備されたプロジェクトは「実在する本物」とみなして Medium に
	// 引き上げる。これにより、既定で非表示になる Low には、コードも CLAUDE.md も
	// 無い（アイデア段階・欠損パス等の）真に手掛かりの無いものだけが残る。
	if r.Confidence == model.ConfLow && (s.HasCode || s.HasClaudeMd) {
		r.Confidence = model.ConfMedium
	}
	return r
}

// classifyBase evaluates done → coding → planning rules in priority order.
func classifyBase(s model.Signals, nowUnix int64) model.Result {
	hasSP := s.SpecCount > 0 || s.PlanCount > 0 || s.HasProgress // superpowers成果物の有無
	// allDone: 明示マーカー「ALL TASKS COMPLETE」が無くても、数え上げた全タスクが
	// complete なら完了扱いにする（実データには明示マーカー無しで全完了のものがある）。
	allDone := s.AllComplete || (s.TasksTotal > 0 && s.TasksComplete == s.TasksTotal)

	// --- DONE ---
	if s.HasProgress && allDone && !s.OnFeatureBranch && !s.Dirty {
		sub := SubDone
		if recentlyActive(s, nowUnix) && s.CommitCount > 0 {
			sub = SubMaint
		}
		return model.Result{Stage: model.StageDone, SubStage: sub, Confidence: model.ConfHigh}
	}
	// superpowers成果物なしのコード持ちプロジェクト: 完成の確かな手掛かりがあれば完成と推測。
	// 手掛かり = READMEの完成キーワード、または main 等で安定（feature/未コミットでない）かつ
	// 一定のコミット履歴がある。確信度は低。
	if !hasSP && s.HasCode {
		stableGit := s.IsGitRepo && !s.OnFeatureBranch && !s.Dirty && s.CommitCount >= 5
		if s.DoneKeyword || stableGit {
			return model.Result{Stage: model.StageDone, SubStage: SubDone, Confidence: model.ConfLow}
		}
	}

	// --- CODING ---
	if s.HasProgress && allDone && (s.OnFeatureBranch || s.Dirty) {
		return model.Result{Stage: model.StageCoding, SubStage: SubReview, Confidence: model.ConfHigh}
	}
	if s.HasProgress && !allDone {
		return model.Result{Stage: model.StageCoding, SubStage: SubImpl, Confidence: model.ConfHigh}
	}
	// A spec describes intended work, but code beside it proves implementation
	// has already started even when no separate plan document was written.
	if s.HasCode && (s.PlanCount > 0 || s.SpecCount > 0) {
		return model.Result{Stage: model.StageCoding, SubStage: SubImpl, Confidence: model.ConfMedium}
	}
	// コードはあるが superpowers成果物が無く、完成の手掛かりも無い → 進行中と推測（確信度低）。
	// 設計上「① アイデア」はコード無しの段階に限るため、コード持ちはここで coding に落とす。
	if !hasSP && s.HasCode {
		return model.Result{Stage: model.StageCoding, SubStage: SubImpl, Confidence: model.ConfLow}
	}

	// --- PLANNING ---
	if s.PlanCount > 0 {
		return model.Result{Stage: model.StagePlanning, SubStage: SubPlan, Confidence: model.ConfHigh}
	}
	if s.SpecCount > 0 {
		return model.Result{Stage: model.StagePlanning, SubStage: SubSpec, Confidence: model.ConfHigh}
	}
	// コード・spec・plan のいずれも無い → アイデア段階（確信度低）
	return model.Result{Stage: model.StagePlanning, SubStage: SubIdea, Confidence: model.ConfLow}
}

// DefaultSubStage returns the canonical detailed label for a coarse stage,
// used when a manual stage_override replaces the inferred classification.
func DefaultSubStage(stage model.Stage) string {
	switch stage {
	case model.StageDone:
		return SubDone
	case model.StageCoding:
		return SubImpl
	default:
		return SubIdea
	}
}

func recentlyActive(s model.Signals, nowUnix int64) bool {
	return s.LastCommitUnix > 0 && nowUnix-s.LastCommitUnix <= idleSeconds
}
