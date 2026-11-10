package vault

import (
	"testing"
	"time"
)

func TestDecide(t *testing.T) {
	base := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	before := base.Add(-time.Hour)
	after := base.Add(time.Hour)

	baseOK := BaseState{Exists: true, Hash: "h1", SyncedAt: base}
	fileSame := FileState{Exists: true, Hash: "h1"}
	dbSame := DBState{Exists: true, Hash: "h1", UpdatedAt: before}

	tests := []struct {
		name string
		file FileState
		db   DBState
		base BaseState
		want Action
	}{
		{"nada", FileState{}, DBState{}, BaseState{}, ActionNoop},
		{"nota nova", FileState{Exists: true, Hash: "h1"}, DBState{}, BaseState{}, ActionCreate},
		{"nota nova com base", FileState{Exists: true, Hash: "h1"}, DBState{}, baseOK, ActionConflict},
		{"arquivo ausente", FileState{}, DBState{Exists: true, Hash: "h1"}, BaseState{}, ActionExportFile},
		{"iguais", fileSame, dbSame, baseOK, ActionNoop},
		{"sem base", FileState{Exists: true, Hash: "h2"}, DBState{Exists: true, Hash: "h1"}, BaseState{}, ActionConflict},
		{"so arquivo mudou", FileState{Exists: true, Hash: "h2"}, DBState{Exists: true, Hash: "h1", UpdatedAt: before}, baseOK, ActionUpdateDB},
		{"so banco mudou", FileState{Exists: true, Hash: "h1"}, DBState{Exists: true, Hash: "h2", UpdatedAt: after}, baseOK, ActionExportFile},
		{"os dois mudaram", FileState{Exists: true, Hash: "h2"}, DBState{Exists: true, Hash: "h3", UpdatedAt: after}, baseOK, ActionConflict},
		{"divergem sem novidade", FileState{Exists: true, Hash: "h1"}, DBState{Exists: true, Hash: "h2", UpdatedAt: before}, baseOK, ActionNoop},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Decide(tt.file, tt.db, tt.base); got.Action != tt.want {
				t.Fatalf("Decide() = %s (%s), want %s", got.Action, got.Reason, tt.want)
			}
		})
	}
}

func TestDecisionForTake(t *testing.T) {
	if a, err := DecisionForTake("file"); err != nil || a != ActionUpdateDB {
		t.Fatalf("file -> %s (%v)", a, err)
	}
	if a, err := DecisionForTake("db"); err != nil || a != ActionExportFile {
		t.Fatalf("db -> %s (%v)", a, err)
	}
	if _, err := DecisionForTake("both"); err == nil {
		t.Fatal("esperava erro para take inválido")
	}
}
