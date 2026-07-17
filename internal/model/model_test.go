package model

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestProjectJSONRoundTrip(t *testing.T) {
	p := Project{
		Path: "ProjectA", Name: "ProjectA", Category: "Cat1",
		Stage: StageCoding, SubStage: "④ 実装中",
		Summary: "implementing core features",
		Signals: Signals{SpecCount: 11, PlanCount: 34, HasProgress: true, TasksTotal: 5, TasksComplete: 5},
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if bytes.Contains(b, []byte(`"confidence"`)) || bytes.Contains(b, []byte(`"hasClaudeMd"`)) {
		t.Fatalf("removed classification fields leaked into JSON: %s", b)
	}
	var got Project
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Stage != StageCoding || got.SubStage != "④ 実装中" || got.Signals.SpecCount != 11 {
		t.Fatalf("round trip mismatch: %+v", got)
	}
}
