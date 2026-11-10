//go:build integration

package db

import (
	"fmt"
	"net/url"
	"strings"
)

// CheckTestDatabase recusa URLs que não apontem para um banco de teste.
//
// Os testes de integração dão TRUNCATE nas tabelas. Rodar contra o banco de
// desenvolvimento apaga os dados — e, pior, deixa as sequences atrás dos ids
// inseridos à mão, o que quebra o próximo INSERT da aplicação. A regra é
// simples: o nome do banco precisa terminar em "_test".
func CheckTestDatabase(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("TEST_DATABASE_URL inválida: %w", err)
	}
	name := strings.TrimPrefix(u.Path, "/")
	if !strings.HasSuffix(name, "_test") {
		return fmt.Errorf(
			"TEST_DATABASE_URL aponta para %q, que não termina em _test: "+
				"os testes apagam as tabelas. Use make test-integration",
			name)
	}
	return nil
}
