package markdown

import (
	"strings"
	"testing"
)

func TestRenderHTML(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		contains []string
		absent   []string
	}{
		{
			name:     "ênfase",
			in:       "Foi **ótimo**, muito *bonito*.",
			contains: []string{"<strong>ótimo</strong>", "<em>bonito</em>"},
			absent:   []string{"**"},
		},
		{
			name:     "lista",
			in:       "- um\n- dois\n",
			contains: []string{"<ul>", "<li>um</li>"},
		},
		{
			// goldmark sem WithUnsafe() troca o bloco bruto por um comentário.
			name:   "html bruto é descartado",
			in:     `<script>alert(1)</script>`,
			absent: []string{"<script>", "alert(1)"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RenderHTML(tt.in)
			for _, want := range tt.contains {
				if !strings.Contains(got, want) {
					t.Fatalf("saída sem %q:\n%s", want, got)
				}
			}
			for _, bad := range tt.absent {
				if strings.Contains(got, bad) {
					t.Fatalf("saída não deveria conter %q:\n%s", bad, got)
				}
			}
		})
	}
}

func TestRenderHTMLEmpty(t *testing.T) {
	if got := RenderHTML(""); got != "" {
		t.Fatalf("RenderHTML(\"\") = %q, want vazio", got)
	}
}
