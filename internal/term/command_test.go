package term

import (
	"strings"
	"testing"
)

func TestBuildArgvPassesTheIDAsAPositionalParameter(t *testing.T) {
	// シェルのメタ文字を含む ID。文字列連結で組み立てていれば、ここで rm が走る形になる。
	evil := `x"; rm -rf ~; echo "`

	if ValidID(evil) {
		t.Fatal("ValidID accepted an ID with shell metacharacters")
	}

	argv, err := BuildArgv("/bin/zsh", EngineClaude, "2003e3ad-95fe-41cf")
	if err != nil {
		t.Fatalf("BuildArgv: %v", err)
	}
	want := []string{"/bin/zsh", "-lc", `exec claude --resume "$1"`, "projstat", "2003e3ad-95fe-41cf"}
	if len(argv) != len(want) {
		t.Fatalf("argv = %v, want %v", argv, want)
	}
	for i := range want {
		if argv[i] != want[i] {
			t.Fatalf("argv = %v, want %v", argv, want)
		}
	}
	// スクリプト本体に ID が現れてはならない。現れていれば文字列置換をしている。
	if strings.Contains(argv[2], "2003e3ad") {
		t.Error("the session ID leaked into the shell script: it must arrive as $1")
	}
}

func TestBuildArgv(t *testing.T) {
	tests := []struct {
		name   string
		engine Engine
		id     string
		want   []string
		err    error
	}{
		{
			name: "shell", engine: EngineShell, id: "",
			want: []string{"/bin/zsh", "-l"},
		},
		{
			name: "claude resume", engine: EngineClaude, id: "abc-123",
			want: []string{"/bin/zsh", "-lc", `exec claude --resume "$1"`, "projstat", "abc-123"},
		},
		{
			name: "claude new", engine: EngineClaude, id: "",
			want: []string{"/bin/zsh", "-lc", "exec claude"},
		},
		{
			name: "codex resume", engine: EngineCodex, id: "019f5ed5-700c",
			want: []string{"/bin/zsh", "-lc", `exec codex resume "$1"`, "projstat", "019f5ed5-700c"},
		},
		{
			name: "codex new", engine: EngineCodex, id: "",
			want: []string{"/bin/zsh", "-lc", "exec codex"},
		},
		{name: "unknown engine", engine: Engine("bash -c evil"), id: "", err: ErrBadEngine},
		{name: "bad id", engine: EngineClaude, id: "a b", err: ErrBadID},
		{name: "bad id slash", engine: EngineClaude, id: "../../etc/passwd", err: ErrBadID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := BuildArgv("/bin/zsh", tt.engine, tt.id)
			if tt.err != nil {
				if err != tt.err {
					t.Fatalf("err = %v, want %v", err, tt.err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("argv = %v, want %v", got, tt.want)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Fatalf("argv = %v, want %v", got, tt.want)
				}
			}
		})
	}
}
