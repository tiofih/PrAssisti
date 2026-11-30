package config

import "testing"

func TestVaultEnabledFlag(t *testing.T) {
	tests := []struct {
		value string
		want  bool
	}{
		{"", true}, // padrão: mantém o comportamento com vault
		{"1", true},
		{"true", true},
		{"0", false},
		{"false", false},
		{" OFF ", false},
	}
	for _, tt := range tests {
		t.Setenv("VAULT_ENABLED", tt.value)
		if got := Load().VaultEnabled; got != tt.want {
			t.Fatalf("VAULT_ENABLED=%q -> %v, want %v", tt.value, got, tt.want)
		}
	}
}
