package main

import "testing"

func TestResolveRootChoice(t *testing.T) {
	cases := []struct {
		name, flag, env, exeDir, cwd, wantRoot string
		wantExplicit                           bool
	}{
		{"flag wins over all", "/x", "/y", "/z/projstat", "/c", "/x", true},
		{"env when no flag", "", "/y", "/z/projstat", "/c", "/y", true},
		{"heuristic parent when exe dir is projstat", "", "", "/home/u/projects/projstat", "/c", "/home/u/projects", false},
		{"cwd when exe dir not projstat", "", "", "/home/u/Downloads", "/c", "/c", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, ex := resolveRootChoice(tc.flag, tc.env, tc.exeDir, tc.cwd)
			if root != tc.wantRoot || ex != tc.wantExplicit {
				t.Fatalf("got (%q,%v) want (%q,%v)", root, ex, tc.wantRoot, tc.wantExplicit)
			}
		})
	}
}
