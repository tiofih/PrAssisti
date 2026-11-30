# Identidade Visual

## 01 — Estratégia
“Cinema noturno”: uma sala quente e escura, luz âmbar de projetor, tipografia editorial e chrome silencioso. A interface recua para o pôster e para o próximo filme. Nada de neon, vidro fosco, gradientes roxos ou estética de dashboard SaaS.

## 02 — Logo
- **Direção principal**: o símbolo atual (tira de filme com uma lente) + wordmark em serifa. O símbolo funciona sozinho em favicon, PWA e avatar.
- **Caráter**: artesanal, geométrico, caloroso. Um objeto de cinema, não um ícone de “mídia”.
- **Evitar**: claquete genérica, pipoca, globo, play button, gradiente no mark, sombra.
- **Uso**: sobre `--bg` ou `--surface`; não inverter para fundo claro; margem de respiro igual à altura da lente.
- **Referências**: Criterion (contenção editorial), MUBI (curadoria), A24 (coragem tipográfica), sem copiar nenhuma.

## 03 — Cor
Paleta quente de sala de projeção. Contraste AA medido contra `--surface-2`.

| Token | Hex | Papel |
|---|---|---|
| `--bg` | `#171512` | fundo da sala |
| `--surface` | `#201d19` | cards e painéis |
| `--surface-2` | `#272420` | superfície elevada |
| `--line` | `#363029` | bordas |
| `--line-soft` | `#2b2621` | divisores |
| `--text` | `#f2ede5` | texto principal |
| `--muted` | `#b3a99b` | texto secundário |
| `--faint` | `#968c7e` | legendas |
| `--accent` | `#e8b163` | luz do projetor, ação |
| `--accent-strong` | `#f4c98a` | hover/realce |
| `--accent-ink` | `#241a0c` | texto sobre âmbar |
| `--danger` | `#de6b5d` | erro/destrutivo |

- **Personalidade**: âmbar quente, não dourado corporativo; marrom de sala, não preto neutro.
- **Regras**: âmbar é acento, não decoração. Não usar duas cores de acento na mesma tela. Não colocar texto pequeno sobre `--faint` sem revisar contraste.

## 04 — Tipografia
- **Display**: serifa editorial (Iowan Old Style, Palatino, Georgia). Títulos com peso 600, line-height 1.15, tracking levemente negativo.
- **Texto**: sans humanista (Avenir Next, Segoe UI, system-ui). Line-height 1.55.
- **Código**: mono (ui-monospace, SFMono, Menlo).
- **Escala**: `0.8125 / 0.9375 / 1.125 / 1.5 / 2 / 2.75rem`.
- **Evitar**: sans geométrica fria, display script, all-caps em blocos longos.

## 05 — Imagem
- **Estética**: cinema quente, baixa luz, grão sutil, composição calma.
- **Assunto**: pôsteres reais, stills, a interface do app. Pessoas só quando fizer sentido.
- **Tratamento**: tons quentes, contraste alto no texto, sem HDR exagerado.
- **Evitar**: banco de imagens corporativo, aperto de mão, neon, excesso de blur, mockup de celular flutuando.

## 06 — Ícones
Linha de 1.5 px, 16 px, traço arredondado, funcional. Sem ícones ilustrados ou coloridos.

## 07 — Princípios
- **A sala é escura, o conteúdo é a luz.** Contraste e hierarquia servem ao pôster e ao título.
- **Chrome silencioso.** A interface desaparece; nenhuma borda ou sombra compete com o filme.
- **Toda ação tem próximo passo.** Fila, continuar assistindo e “me surpreenda” sempre oferecem uma saída.
- **Os dados são de quem os criou.** Markdown, Postgres e exportação não são features; são a base.

## 08 — Expressões
- **README**: hero escuro, wordmark, screenshots reais, texto curto.
- **App**: cards de pôster, tipografia serifada, botões âmbar.
- **Docs**: mesma paleta, headings serifados, tabelas limpas.
- **Social**: um still ou pôster, uma frase, sem thread-bro.
- **CLI**: texto direto, sem ASCII art colorido.
