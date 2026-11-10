package vault

import (
	"fmt"
	"time"
)

type Action string

const (
	ActionMerge      Action = "merge"
	ActionNoop       Action = "noop"
	ActionCreate     Action = "create"
	ActionUpdateDB   Action = "update-db"
	ActionExportFile Action = "export-file"
	ActionConflict   Action = "conflict"
)

type FileState struct {
	Exists  bool
	Hash    string
	ModTime time.Time
}

type DBState struct {
	Exists    bool
	Hash      string
	UpdatedAt time.Time
}

type BaseState struct {
	Exists   bool
	Hash     string
	SyncedAt time.Time
	Content  string
}

type Decision struct {
	Action Action
	Reason string
}

// Decide compara arquivo, banco e último estado sincronizado (base) e diz o
// que fazer. Regra 3-way: base é o hash sincronizado por último.
func Decide(file FileState, db DBState, base BaseState) Decision {
	switch {
	case !file.Exists && !db.Exists:
		return Decision{ActionNoop, "nada nos dois lados"}
	case file.Exists && !db.Exists:
		if base.Exists {
			return Decision{ActionConflict, "arquivo existe, banco e base ausentes"}
		}
		return Decision{ActionCreate, "nota nova"}
	case !file.Exists && db.Exists:
		return Decision{ActionExportFile, "arquivo ausente: recriar do banco"}
	}

	if file.Hash == db.Hash {
		return Decision{ActionNoop, "hash igual"}
	}
	if !base.Exists {
		return Decision{ActionConflict, "sem base para decidir"}
	}

	fileChanged := file.Hash != base.Hash
	dbChanged := db.UpdatedAt.After(base.SyncedAt)
	switch {
	case fileChanged && dbChanged:
		return Decision{ActionConflict, "mudou no arquivo e no banco"}
	case fileChanged:
		return Decision{ActionUpdateDB, "nota mais nova que o banco"}
	case dbChanged:
		return Decision{ActionExportFile, "banco mais novo que a nota"}
	default:
		return Decision{ActionNoop, "sem mudança relevante"}
	}
}

// Take indica qual lado vence na resolução de um conflito.
type Take string

const (
	TakeFile Take = "file"
	TakeDB   Take = "db"
)

// DecisionForTake traduz a escolha de resolução para a ação a executar.
func DecisionForTake(take string) (Action, error) {
	switch Take(take) {
	case TakeFile:
		return ActionUpdateDB, nil
	case TakeDB:
		return ActionExportFile, nil
	case Take("merge"):
		return ActionMerge, nil
	default:
		return "", fmt.Errorf("take inválido %q: use 'file' ou 'db'", take)
	}
}
