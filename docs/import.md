# Importar de streamings

Netflix, IMDb e Letterboxd não têm API pública de histórico/lista. O caminho é exportar um CSV e importar no PrAssisti.

## Formatos aceitos

| Serviço | Arquivo | Entra como |
|---|---|---|
| Netflix | `ViewingActivity.csv` (Conta → Baixar suas informações) | assistido |
| IMDb | watchlist exportada em CSV | para ver |
| Letterboxd | watchlist em CSV (Settings → Import & Export) | para ver |
| Genérico | `title,name,year,watched` | conforme `watched` |

O formato é detectado pelo cabeçalho. Linhas repetidas do mesmo título são deduplicadas.

## Pela tela

Abra **`/import`**, envie o CSV e veja o relatório. O limite do upload é 500 linhas; acima disso, use a CLI.

Se nada for adicionado (tudo já existia ou não foi encontrado), a tela mostra um aviso explícito.

## Pela CLI

```bash
# dry-run: mostra o casamento sem gravar
go run ./cmd/import --file ViewingActivity.csv

# grava no banco
go run ./cmd/import --file ViewingActivity.csv --apply
```

Flags: `--user` (dono do catálogo), `--workers` (buscas simultâneas no TMDB), `--locale`.
A CLI usa a chave do TMDB de `/settings`; se não houver, cai para `TMDB_API_KEY`.

## Como o casamento funciona

### Filmes

1. Busca pelo título + ano.
2. Se não achar, tenta o título sem acento/caixa (o TMDB falha em buscas como “A Família Mitchell e a Revolta das Máquinas”).
3. Aceita título exato ou resultado único; o detalhe do TMDB completa sinopse, gêneros, duração e pôster.
4. Se o filme já existe (`tmdb_id`), **pula** — não sobrescreve nota, resenha nem status.

### Séries

O histórico da Netflix traz coisas como `Teen Wolf: Temporada 3: Vagalumes` ou `Raw: 2026: 2 de novembro de 2026`.

1. O prefixo antes do primeiro `:` é o candidato a série (`Teen Wolf`, `Raw`, `JoJo's Bizarre Adventure`).
2. O import busca até 4 candidatos no TMDB e fica com o que mais episódios casa.
3. O episódio é identificado por:
   - temporada + número (`Temporada 6: Episódio 10`);
   - temporada + nome (`Temporada 3: Vagalumes`);
   - último segmento do título (`...: Frightening Monsters, Parte 3`);
   - data de exibição (`Raw: 2026: 2 de novembro de 2026`).
4. A série é criada com temporadas/episódios; o episódio assistido é marcado em `user_episodes`.
5. Se a série já existe, ela **não é recriada**: o import só marca os episódios que casarem. Nota/resenha de episódio ficam intactas.

### Limitações conhecidas

- **IMDb watchlist**: séries ainda são ignoradas nesse formato; filmes entram.
- **Netflix**: não exporta watchlist, só histórico.
- **Traduções**: alguns episódios têm nome diferente no TMDB (ex.: `Deadly Class` “Estigmata” x “O castigo”). A série é criada, mas o episódio sem correspondência fica sem marcação.
- **Séries muito longas** (ex.: `Raw`, 34 temporadas): o import busca as temporadas próximas da data assistida, não a série inteira.

## Sem sobrescrever

O import é seguro para rodar de novo:

- filme existente: `skipped`;
- série existente: `skipped` (episódios que casarem ainda são marcados);
- episódio já assistido: `watched_at` é atualizado, sem perder nota/resenha;
- obra nova: criada.

Se você adicionou um filme **manualmente** ou pelo vault **sem `tmdb_id`**, o import pode não reconhecê-lo e criar uma duplicata. Nesse caso, use o **ressync** na edição para vincular o `tmdb_id` antes de importar.

## Duplicados que já existem

O import novo casa por título+ano antes de criar, mas catálogos antigos podem ter duplicatas. O `cmd/dedupe` encontra e funde:

```bash
# local / com Go instalado
go run ./cmd/dedupe            # dry-run
go run ./cmd/dedupe --apply    # funde

# deploy Docker (usa o DATABASE_URL do serviço app)
docker compose exec app /dedupe
docker compose exec app /dedupe --apply
```

Regras da fusão:
- mantém a linha com **nota no vault** (`file_path`), se existir; senão a que tem `tmdb_id`; senão a mais antiga;
- copia o `tmdb_id`/metadados que faltam da duplicata;
- mescla `user_movies` (status mais avançado; nota/resenha não vazias), tags, gêneros, listas, fila e plays;
- **pula** o grupo se houver duas notas diferentes no vault ou dois `tmdb_id` conflitantes.

Rode o dry-run e confira os grupos antes do `--apply`. Depois de fundir, use o ressync se quiser completar metadados do TMDB.

> Se você usa o vault, mergeie o PR que preserva `nota`/`resenha` no sync antes de rodar o dedupe, para o export não sobrescrever a resenha da nota.
