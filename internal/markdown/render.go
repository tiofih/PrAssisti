package markdown

import (
	"bytes"

	"github.com/yuin/goldmark"
)

// renderer compartilha a configuração padrão do goldmark: HTML bruto do texto
// de entrada é escapado, então uma resenha não injeta script na página.
var renderer = goldmark.New()

// RenderHTML converte Markdown em HTML para exibição.
func RenderHTML(src string) string {
	if src == "" {
		return ""
	}
	var out bytes.Buffer
	if err := renderer.Convert([]byte(src), &out); err != nil {
		return ""
	}
	return out.String()
}
