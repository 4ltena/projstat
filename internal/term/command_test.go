package term

import (
	"strings"
	"testing"
)

// 位置パラメータ渡しはシェルの再解釈を防ぐが、プログラム自身の再解釈は防がない。
// `claude --resume [value]` は値が省略可能なフラグなので、ダッシュで始まる引数は
// 値ではなく新しいフラグとして読まれる。ID に "--dangerously-skip-permissions" を
// 入れられれば、それがそのままオプションとして claude に届く。codex resume も同じ。
func TestValidIDRejectsAnIDThatWouldArriveAsAFlag(t *testing.T) {
	for _, id := range []string{
		"--dangerously-skip-permissions",
		"-p",
		"--print",
		"-",
	} {
		if ValidID(id) {
			t.Errorf("ValidID(%q) = true; it would reach claude as an option, not as a session id", id)
		}
		if _, err := BuildArgv("/bin/zsh", EngineClaude, id); err != ErrBadID {
			t.Errorf("BuildArgv(%q) err = %v, want ErrBadID", id, err)
		}
	}
}

// ダッシュを含むのは構わない。UUID がそうであるように、先頭でなければよい。
func TestValidIDAcceptsAUUID(t *testing.T) {
	if !ValidID("2003e3ad-95fe-41cf-9eca-e16ca572bc8b") {
		t.Error("a real session id was rejected")
	}
}

// Go の `$` は行末ではなく文末である（m フラグが無い限り）。改行付きの ID が
// 検証をすり抜けてシェルへ届くことはない。
func TestValidIDRejectsATrailingNewline(t *testing.T) {
	if ValidID("2003e3ad\n") {
		t.Error("an id with a trailing newline passed validation")
	}
}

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
