# Sync com o vault

O PrAssisti trata o vault Obsidian como formato de dados de primeira classe. O sync é **opcional**: com `VAULT_ENABLED=0`, o app roda só com Postgres e pôsteres do TMDB.

## Comandos

```bash
# dry-run (não grava nada)
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes

# aplica
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes --apply

# exporta o índice Filmes.md a partir do banco (seções gerenciadas)
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes --index --apply
```

No compose, o serviço `sync` roda `vaultsync --watch --index` e é opt-in:

```bash
docker compose --profile vault up -d
```

## Frontmatter da nota

| chave | direção | observação |
|---|---|---|
| `assistido` | ⇄ | `true` vira status `watched`, `false` vira `planned` |
| `tipo` | ⇄ | filmes / animacoes |
| `ano` | ⇄ | |
| `poster` | ⇄ | caminho no vault ou URL |
| `nota` | ⇄ | 1–10; importa se o banco ainda não tem, app vence |
| `resenha` | ⇄ | Markdown; importa se o banco ainda não tem, app vence |
| `spoiler` | ⇄ | importa se o banco ainda não tem; app vence |
| `media_type` | ⇄ | `series` marca a nota como série |
| `- [x] T1E2` | ⇄ | checkbox de episódio no corpo: ida e volta |

`nota`, `resenha` e `spoiler` vão e voltam com uma regra: o import só preenche quando o banco ainda não tem valor; se o app já tem, a versão do app vence. Na exportação, se o banco está vazio, o valor do arquivo é preservado e também preenche a ficha do app — assim um resync do TMDB (que muda metadados e pode disparar um export) não apaga o que só existia no `.md`. O status, por ser um booleano, continua indo e voltando.

## Série no corpo da nota

Série guarda o progresso como checkbox do Obsidian:

```markdown
## Temporadas

### Temporada 1
- [x] T1E1 — Os Herdeiros do Dragão
- [ ] T1E2 — O Príncipe Canalha
```

O import só aplica esse bloco quando ele lista **todos** os episódios que o banco conhece — uma nota podada à mão não zera progresso.

> A exportação acontece quando a nota é criada ou recriada. Editar nota e resenha no app **não** reescreve uma nota existente no vault.

## Índice `Filmes.md`

- A classificação das notas vem da **seção do `Filmes.md`** (Filmes, Animações, Filmes de Natal, Barbie, Séries, Animes).
- Entradas do índice sem nota no banco (**órfãs**) são preservadas.
- Ordenação alfabética acento-insensível, com `✅` para assistidos.

## Conflitos

Conflitos (mudou nos dois lados ou sem base) nunca são sobrescritos:

```bash
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes --list-conflicts
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes --resolve "Filmes/X (2001).md" --take db    # banco vence
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes --resolve "Filmes/X (2001).md" --take file  # nota vence
go run ./cmd/vaultsync --vault /opt/data/sync/Filmes --resolve "Filmes/X (2001).md" --take merge # merge por campo
```

O `--take merge` usa o snapshot base guardado no banco: só grava se os lados mudaram campos diferentes; se o mesmo campo divergiu, lista os campos e não grava.

## Regra 3-way

O watcher aplica sempre que o arquivo muda; a decisão é por hash (arquivo × banco × base sincronizada):

| Ação | Quando |
|---|---|
| `create` | nota nova, sem registro no banco |
| `update-db` | nota mudou depois do último sync |
| `export-file` | banco mudou (ou nota ausente): reescreve a nota |
| `conflict` | mudou nos dois lados ou sem base: não sobrescreve, só reporta |
| `noop` | hash igual |
