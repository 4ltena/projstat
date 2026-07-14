package transcript

import (
	"strings"
	"testing"
)

func TestClip(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "plain",
			in:   "projstat の完成度を上げたい",
			want: "projstat の完成度を上げたい",
		},
		{
			name: "folds whitespace",
			in:   "  a\n\nb\tc  ",
			want: "a b c",
		},
		{
			name: "single reminder",
			in:   "<system-reminder>\nnoise\n</system-reminder>\n本当の依頼",
			want: "本当の依頼",
		},
		{
			name: "two sibling reminders",
			in:   "<system-reminder>A</system-reminder>本文<system-reminder>B</system-reminder>の続き",
			want: "本文の続き",
		},
		{
			// 素朴に「最初の閉じタグ」と対応づけると、外側の開始タグが内側の閉じタグと
			// 組んでしまい、内側の中身と裸の閉じタグがタイトルに残る。ハーネスの内部
			// テキストがそのままブラウザへ出るということで、この関数の存在意義が消える。
			name: "nested reminders",
			in:   "<system-reminder>A<system-reminder>B</system-reminder>C</system-reminder>本文",
			want: "本文",
		},
		{
			name: "unterminated reminder truncates the rest",
			in:   "本文 <system-reminder>ここから先は全部ハーネスの文言",
			want: "本文",
		},
		{
			name: "stray closing tag",
			in:   "本文</system-reminder>の続き",
			want: "本文の続き",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := clip(tt.in); got != tt.want {
				t.Errorf("clip(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// タイトルはルーンで切る。日本語のプロンプトをバイトで切れば、末尾の文字が壊れる。
func TestClipTruncatesOnRuneBoundaries(t *testing.T) {
	in := strings.Repeat("あ", 200)
	got := clip(in)
	want := strings.Repeat("あ", TitleMax) + "…"
	if got != want {
		t.Errorf("clip truncated to %d runes, want %d", len([]rune(got))-1, TitleMax)
	}
	if !strings.HasSuffix(got, "…") {
		t.Error("a truncated title must say so")
	}
}
