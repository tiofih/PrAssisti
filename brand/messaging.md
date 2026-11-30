# Mensagem

## 01 — Mensagem central
PrAssisti ajuda quem gosta de cinema a manter uma biblioteca privada e self-hosted de filmes e séries, com metadados do TMDB, sync em Markdown e uma fila que sai do papel.

## 02 — Proposta de valor
Um catálogo self-hosted para filmes e séries: metadados do TMDB, progresso de séries, fila de próximos e sync com o Obsidian. Seus dados ficam no seu Postgres e no seu vault, sem conta em serviço de terceiros.

## 03 — Taglines
- **Seu cinema particular.** (emocional, recomendada) — cabe no nome, na paleta e no produto.
- **Your private cinema.** (EN) — a mesma ideia em inglês.
- **A biblioteca que lembra por você.** (funcional) — foco em memória/progresso.
- **Filmes, séries e o que vem depois.** (funcional) — foco em fila/progresso.
- **Sua fila, sem ruído.** (witty) — para social/ads.
- **Para assistir, de verdade.** (emocional) — usa o nome como verbo.

## 04 — Hierarquia
**Headline**: Seu cinema particular.
**Apoio**: Uma biblioteca self-hosted de filmes e séries, com TMDB, Markdown e uma fila que funciona.
**Pilares**:
1. **A biblioteca é sua.** Postgres + Markdown/Obsidian; sem lock-in, sem anúncios, sem conta em tracker.
2. **Sempre há um próximo.** Fila atual/backup, continuar assistindo, progresso de série e “me surpreenda”.
3. **Metadados sem trabalho.** TMDB preenche título, sinopse, pôster, gêneros e tags; importação CSV e ressync cobrem o resto.
4. **Parece um app.** PWA instalável, pôsteres offline, foco de teclado, pt-BR/en.

**Provas**:
- Go 1.27 + Postgres 16, migrations embutidas, Docker Compose.
- TMDB para busca, ficha, temporadas e episódios.
- Sync bidirecional com vault Obsidian (opcional) e índice `Filmes.md`.
- Importação de `ViewingActivity.csv` (Netflix), watchlist IMDb/Letterboxd e CSV genérico.
- Séries com temporadas, episódios, progresso e “continuar assistindo”.
- PWA com service worker para pôsteres offline.
- Auth multiusuário, admin, i18n pt-BR/en.
- CI com testes unitários e de integração, golangci-lint, govulncheck e gosec.

## 05 — Por audiência
**Self-hosters**: “Roda no seu Docker, no seu Postgres. Sem SaaS, sem telemetria.”
**Usuários de Obsidian**: “As notas são Markdown; o vault continua sendo a fonte da verdade.”
**Cinéfilos brasileiros**: “Biblioteca em pt-BR, sessão da tarde, cinema nacional, sem tracker social.”
**Contribuidores**: “Go + Postgres + templates, testes de integração e ADRs. Fácil de rodar e revisar.”

## 06 — Por canal
| Canal | Abordagem | Tom | Tamanho |
|---|---|---|---|
| README | headline + 4 pilares + screenshots | confiante | médio |
| GitHub description | “Self-hosted movie & TV library with TMDB, Markdown and a queue that works.” | direto | 1 linha |
| Social | um still/pôster + uma frase | caloroso | 1–2 linhas |
| Release notes | o que mudou + como testar | seco | curto |
| App | verbos de ação | calmo | curto |
