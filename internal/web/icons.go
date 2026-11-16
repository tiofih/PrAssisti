package web

import "html/template"

// Ícones de interface: SVG inline de 16px, traço em currentColor, sem
// dependência e sem requisição extra (o app é PWA e precisa funcionar offline).
// São constantes do pacote — nunca vêm de dados do usuário.
var icons = map[string]template.HTML{
	"clock":    template.HTML(`<svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><circle cx="8" cy="8" r="6"/><path d="M8 4.6V8l2.3 1.4"/></svg>`),
	"star":     template.HTML(`<svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false" fill="currentColor"><path d="M8 1.7l1.9 3.9 4.3.6-3.1 3 .8 4.3L8 11.5l-3.9 2 .8-4.3-3.1-3 4.3-.6z"/></svg>`),
	"calendar": template.HTML(`<svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><rect x="2.2" y="3.6" width="11.6" height="10.2" rx="1.6"/><path d="M2.2 6.6h11.6M5.6 1.9v2.9M10.4 1.9v2.9"/></svg>`),
	"timer":    template.HTML(`<svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><circle cx="8" cy="9" r="5"/><path d="M8 6.4V9l1.9 1.2M6.2 1.6h3.6"/></svg>`),
	// Ordem alfabética não precisa de desenho: o próprio "A–Z" é o glifo.
	"text":   template.HTML(`<span aria-hidden="true" class="sort__glyph">A–Z</span>`),
	"funnel": template.HTML(`<svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true" focusable="false" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M1.8 2.6h12.4L9.6 8.4v4.3l-3.2 1.7V8.4z"/></svg>`),
	"dice":   template.HTML(`<svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true" focusable="false" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="2.2" y="2.2" width="11.6" height="11.6" rx="2.4"/><circle cx="5.8" cy="5.8" r="1" fill="currentColor"/><circle cx="10.2" cy="10.2" r="1" fill="currentColor"/><circle cx="10.2" cy="5.8" r="1" fill="currentColor"/><circle cx="5.8" cy="10.2" r="1" fill="currentColor"/></svg>`),
}

// icon devolve o SVG pelo nome; usado como função de template.
func icon(name string) template.HTML {
	return icons[name]
}
