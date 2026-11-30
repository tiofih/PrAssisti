# Rotas HTTP

Rotas registradas em `internal/web/server.go`. Todas exigem sessão, exceto `/login`, `/lang/{code}` e os assets da PWA. `/posters/` também exige sessão.

## Biblioteca e filmes

| Método | Rota | Ação |
|---|---|---|
| GET | `/` | redireciona para `/movies` |
| GET | `/movies` | lista com filtros (`q`, `genre`, `year_from`, `year_to`, `min_rating`, `status`, `tag`, `director`, `actor`, `sort`, `page`) |
| GET | `/movies/random` | “me surpreenda” dentro do filtro ativo |
| GET | `/movies/new` | formulário + busca TMDB (`?q=`, `?type=movie\|series`) |
| GET | `/tmdb/{id}` | prévia do filme no TMDB (não cadastra) |
| POST | `/movies` | cria filme (manual ou `tmdb_id`; `next=stay` fica na busca) |
| GET | `/movies/{id}` | ficha + estado do usuário |
| GET | `/movies/{id}/edit` | formulário de edição |
| POST | `/movies/{id}` | atualiza ficha |
| POST | `/movies/{id}/resync` | ressync com o TMDB |
| POST | `/movies/{id}/delete` | exclui |
| POST | `/movies/{id}/state` | status, nota, resenha, spoiler |
| POST | `/movies/{id}/tags` | adiciona tag |
| POST | `/movies/{id}/tags/remove` | remove tag |

## Fila

| Método | Rota | Ação |
|---|---|---|
| GET | `/queue` | fila atual + backup |
| POST | `/movies/{id}/queue` | entra na fila (`kind=current\|backup`) |
| POST | `/queue/{id}/move` | reordena (`dir=up\|down`) |
| POST | `/queue/{id}/remove` | sai da fila |
| POST | `/queue/{id}/restore` | desfaz remoção na posição original |
| POST | `/queue/reorder` | grava a ordem arrastada (`ids`) |

## Séries

| Método | Rota | Ação |
|---|---|---|
| POST | `/movies/{id}/episodes` | marca/desmarca episódio |
| POST | `/movies/{id}/seasons/{season}` | marca/desmarca temporada |
| GET | `/movies/{id}/episodes/{season}/{number}` | página do episódio |
| POST | `/movies/{id}/episodes/{season}/{number}` | salva nota/resenha do episódio |

## Listas

| Método | Rota | Ação |
|---|---|---|
| GET | `/lists` | lista as listas do usuário |
| POST | `/lists` | cria lista |
| GET | `/lists/{id}` | filmes da lista |
| POST | `/lists/{id}/rename` | renomeia |
| POST | `/lists/{id}/delete` | exclui |
| POST | `/movies/{id}/lists` | adiciona filme a uma lista |
| POST | `/lists/{id}/movies/{movie}/remove` | tira filme da lista |

## Importação, estatísticas e configurações

| Método | Rota | Ação |
|---|---|---|
| GET | `/import` | formulário de importação |
| POST | `/import` | upload de CSV |
| GET | `/stats` | estatísticas do usuário |
| GET | `/settings` | conta + admin |
| POST | `/settings/password` | troca a própria senha |
| POST | `/settings/sessions` | encerra todas as sessões |
| POST | `/settings/users` | cria conta (admin) |
| POST | `/settings/users/{id}/password` | redefine senha (admin) |
| POST | `/settings/tmdb` | grava a chave do TMDB (admin) |

## Sessão e PWA

| Método | Rota | Ação |
|---|---|---|
| GET | `/login` | formulário de login (público) |
| POST | `/login` | autentica |
| POST | `/logout` | encerra a sessão |
| GET | `/lang/{code}` | troca o idioma (`pt-BR`/`en`) |
| GET | `/posters/{name...}` | pôster do vault (público) |
| GET | `/manifest.webmanifest` | manifesto PWA |
| GET | `/sw.js` | service worker |
| GET | `/icon.svg` | ícone |
| GET | `/static/{path...}` | CSS/JS/ícones com hash de conteúdo |
