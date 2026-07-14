package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/4ltena/projstat/internal/config"
)

func TestInferPicksTheProjectTheSessionWorkedOn(t *testing.T) {
	projects := []config.Project{
		{Path: "tools/projstat", Name: "projstat"},
		{Path: "products/nodia", Name: "nodia"},
	}
	b := []byte(strings.Repeat("edit /r/tools/projstat/internal/term/pty.go\n", 5) +
		"also glanced at /r/products/nodia/README.md\n")

	got := Infer(b, "/r", projects)
	if len(got) != 1 || got[0] != "tools/projstat" {
		t.Fatalf("Infer = %v, want [tools/projstat]", got)
	}
}

func TestInferRefusesThinEvidence(t *testing.T) {
	projects := []config.Project{{Path: "tools/projstat"}}
	b := []byte("I once mentioned /r/tools/projstat in passing.")
	if got := Infer(b, "/r", projects); len(got) != 0 {
		t.Errorf("Infer = %v, want none — one mention is not a conversation about the project", got)
	}
}

func TestFollowRenameFindsTheMovedProject(t *testing.T) {
	root := t.TempDir()
	// 現在の姿: web/portfolio は実在する
	if err := os.MkdirAll(filepath.Join(root, "web", "portfolio"), 0o700); err != nil {
		t.Fatal(err)
	}
	projects := []config.Project{{Path: "web/portfolio", Name: "portfolio"}}

	// 当時の姿: 対話は <root>/Webs/portfolio で開かれた。その後カテゴリが再編され、
	// このディレクトリは消えた。
	old := filepath.Join(root, "Webs", "portfolio")

	if got := FollowRename(old, root, projects); got != "web/portfolio" {
		t.Errorf("FollowRename = %q, want web/portfolio — the project moved, it did not vanish", got)
	}
}

func TestFollowRenameRefusesAnAmbiguousName(t *testing.T) {
	root := t.TempDir()
	projects := []config.Project{
		{Path: "a/shared", Name: "shared"},
		{Path: "b/shared", Name: "shared"},
	}
	old := filepath.Join(root, "old", "shared")
	if got := FollowRename(old, root, projects); got != "" {
		t.Errorf("FollowRename = %q, want \"\" — two projects carry that name", got)
	}
}

func TestFollowRenameRefusesALivingDirectory(t *testing.T) {
	root := t.TempDir()
	// このディレクトリは実在する。設定に無いだけで、移動したわけではない。
	live := filepath.Join(root, "scratch", "portfolio")
	if err := os.MkdirAll(live, 0o700); err != nil {
		t.Fatal(err)
	}
	projects := []config.Project{{Path: "web/portfolio", Name: "portfolio"}}
	if got := FollowRename(live, root, projects); got != "" {
		t.Errorf("FollowRename = %q, want \"\" — the directory is still there; nothing was renamed", got)
	}
}

func TestFollowRenameRefusesOutsideTheRoot(t *testing.T) {
	root := t.TempDir()
	projects := []config.Project{{Path: "web/portfolio", Name: "portfolio"}}
	if got := FollowRename("/somewhere/else/portfolio", root, projects); got != "" {
		t.Errorf("FollowRename = %q, want \"\"", got)
	}
}

func TestInferReturnsEveryProjectTheSessionTouched(t *testing.T) {
	// ルートで開かれた1つの対話が、mikuit のフォルダを整理し、projstat を作った。
	// 両方に出さなければ、片方のカードからは永久に見えない。
	projects := []config.Project{
		{Path: "tools/projstat"},
		{Path: "mikuit"},
		{Path: "products/nodia"},
	}
	b := []byte(strings.Repeat("/r/tools/projstat/main.go ", 10) +
		strings.Repeat("/r/mikuit/projects/x ", 6) +
		"/r/products/nodia/README.md ") // 1回だけ: MinMentions に届かない

	got := Infer(b, "/r", projects)
	if len(got) != 2 {
		t.Fatalf("Infer = %v, want two projects", got)
	}
	if got[0] != "tools/projstat" {
		t.Errorf("got[0] = %q, want the most-mentioned project first", got[0])
	}
	if got[1] != "mikuit" {
		t.Errorf("got[1] = %q, want mikuit", got[1])
	}
}

func TestInferDropsAProjectMerelyNameDropped(t *testing.T) {
	projects := []config.Project{{Path: "big"}, {Path: "tiny"}}
	// 40回 対 3回。tiny は MinMentions を満たすが、winner の 25% に届かない。
	b := []byte(strings.Repeat("/r/big/a ", 40) + strings.Repeat("/r/tiny/b ", 3))
	got := Infer(b, "/r", projects)
	if len(got) != 1 || got[0] != "big" {
		t.Errorf("Infer = %v, want [big] — a passing mention is not participation", got)
	}
}

func TestInferFollowsARenamedProjectMentionedInTheBody(t *testing.T) {
	// 当時の会話は projstat を <root>/projstat に作った。その後カテゴリ再編で
	// <root>/tools/projstat に移った。本文には旧パスしか出てこない。
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "tools", "projstat"), 0o700); err != nil {
		t.Fatal(err)
	}
	projects := []config.Project{{Path: "tools/projstat", Name: "projstat"}}

	old := filepath.Join(root, "projstat") // 現在は存在しない
	b := []byte(strings.Repeat(filepath.Join(old, "main.go")+"\n", 5))

	got := Infer(b, root, projects)
	if len(got) != 1 || got[0] != "tools/projstat" {
		t.Fatalf("Infer = %v, want [tools/projstat] — the old path names the project that moved there", got)
	}
}

func TestInferRespectsSegmentBoundariesForRenamedMentions(t *testing.T) {
	// web と web-app が両方設定・実在する状況。web-app への言及は web に点を入れてはならない
	// — CountMentions が担っていた境界規則は、書き換え後も生き残っていなければならない。
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "web"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "web-app"), 0o700); err != nil {
		t.Fatal(err)
	}
	projects := []config.Project{{Path: "web"}, {Path: "web-app"}}

	b := []byte(strings.Repeat(filepath.Join(root, "web-app", "x.go")+"\n", 5))

	got := Infer(b, root, projects)
	if len(got) != 1 || got[0] != "web-app" {
		t.Fatalf("Infer = %v, want [web-app] — a mention of web-app must never score for web", got)
	}
}

func TestInferIgnoresAMentionedPathThatStillExistsButIsUnconfigured(t *testing.T) {
	// scratch/portfolio は実在するが設定には無い。web/portfolio へのリネームでは
	// ない — 何も移動していないディレクトリを、名前が似ているからと言って
	// web/portfolio の得点にしてはならない。
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "web", "portfolio"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "scratch", "portfolio"), 0o700); err != nil {
		t.Fatal(err)
	}
	projects := []config.Project{{Path: "web/portfolio", Name: "portfolio"}}

	b := []byte(strings.Repeat(filepath.Join(root, "scratch", "portfolio", "notes.txt")+"\n", 5))

	got := Infer(b, root, projects)
	if len(got) != 0 {
		t.Errorf("Infer = %v, want none — scratch/portfolio exists on disk; nothing was renamed", got)
	}
}

func TestInferCapsTheNumberOfProjects(t *testing.T) {
	// 「全プロジェクトをまとめて」のような対話は、全部のカードに載ってはならない。
	var projects []config.Project
	var b []byte
	for _, k := range []string{"p1", "p2", "p3", "p4", "p5"} {
		projects = append(projects, config.Project{Path: k})
		b = append(b, []byte(strings.Repeat("/r/"+k+"/x ", 10))...)
	}
	if got := Infer(b, "/r", projects); len(got) != InferMax {
		t.Errorf("len(Infer) = %d, want %d", len(got), InferMax)
	}
}
