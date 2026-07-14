package transcript

import (
	"strings"
	"testing"

	"github.com/4ltena/projstat/internal/config"
)

func TestCountMentionsRespectsSegmentBoundaries(t *testing.T) {
	// "web" と "web-app" が両方設定されている状況。素朴な部分文字列カウントだと
	// web-app への言及が web にも点を入れてしまう。
	b := []byte(`read /r/web-app/main.go and /r/web-app/go.mod, then /r/web/index.html`)

	if got := CountMentions(b, "/r/web"); got != 1 {
		t.Errorf(`CountMentions(_, "/r/web") = %d, want 1 (web-app must not count for web)`, got)
	}
	if got := CountMentions(b, "/r/web-app"); got != 2 {
		t.Errorf(`CountMentions(_, "/r/web-app") = %d, want 2`, got)
	}
}

func TestCountMentionsCountsATrailingPathAtEndOfToken(t *testing.T) {
	b := []byte(`cd /r/web && ls; cat "/r/web"`)
	if got := CountMentions(b, "/r/web"); got != 2 {
		t.Errorf("= %d, want 2 (a path may end at a space or a quote, not only at a slash)", got)
	}
}

func TestInferPicksTheProjectTheSessionWorkedOn(t *testing.T) {
	projects := []config.Project{
		{Path: "tools/projstat", Name: "projstat"},
		{Path: "products/nodia", Name: "nodia"},
	}
	b := []byte(strings.Repeat("edit /r/tools/projstat/internal/term/pty.go\n", 5) +
		"also glanced at /r/products/nodia/README.md\n")

	key, n := Infer(b, "/r", projects)
	if key != "tools/projstat" {
		t.Fatalf("key = %q, want tools/projstat", key)
	}
	if n < MinMentions {
		t.Errorf("n = %d, want >= %d", n, MinMentions)
	}
}

func TestInferRefusesThinEvidence(t *testing.T) {
	projects := []config.Project{{Path: "tools/projstat"}}
	b := []byte("I once mentioned /r/tools/projstat in passing.")
	if key, _ := Infer(b, "/r", projects); key != "" {
		t.Errorf("key = %q, want \"\" — one mention is not a conversation about the project", key)
	}
}

func TestInferRefusesAnEvenSplit(t *testing.T) {
	// ルートで複数プロジェクトを横断した対話は、どれか1つには属さない。
	projects := []config.Project{{Path: "a"}, {Path: "b"}}
	b := []byte(strings.Repeat("/r/a/x.go ", 5) + strings.Repeat("/r/b/y.go ", 4))
	if key, _ := Infer(b, "/r", projects); key != "" {
		t.Errorf("key = %q, want \"\" — 5 vs 4 is not evidence", key)
	}
}
