package main

import (
	"strings"
	"testing"
)

func TestBootstrapPasswordRequiresEnv(t *testing.T) {
	for _, in := range []string{"", "   ", "\t"} {
		if _, err := bootstrapPassword(in); err == nil {
			t.Fatalf("bootstrapPassword(%q) deveria falhar sem ADMIN_PASSWORD", in)
		} else if strings.Contains(err.Error(), "senha-forte") {
			t.Fatalf("erro vazou senha: %v", err)
		}
	}

	got, err := bootstrapPassword("senha-forte")
	if err != nil {
		t.Fatalf("bootstrapPassword com senha: %v", err)
	}
	if got != "senha-forte" {
		t.Fatalf("senha = %q, want senha-forte", got)
	}
}
