# Quebrar `internal/web` por domínio, sem camada de serviço

## Contexto e Problema

`internal/web/server.go` tem ~2.000 linhas e concentra o servidor HTTP inteiro:
rotas, handlers de filme/série/fila/lista/settings/pWA, montagem de view models,
parse de formulário, redirects com flash, CSV, renderização e helpers de i18n.

Consequências que já apareceram na prática:

- **Regra de negócio em dois lugares.** Validação de status e faixa de nota
  existe no handler (parse do form) e em `catalog` (`Validate`). Um campo novo
  precisa ser tocado em ambos, sem que nada aponte para isso.
- **Revisão cara.** Um PR que mexe em fila arrasta um arquivo que também contém
  series, listas e settings; conflito e leitura desnecessária em toda review.
- **Descoberta ruim para agente e para humano.** "Onde fica o handler de
  episódio?" não tem resposta estrutural: está na linha 1700 de um arquivo só.
- `movieColumns` (SELECT compartilhado) é concatenado em três queries de pacotes
  diferentes, sem um lugar único que garanta coerência entre elas.

O gatilho é a auditoria de 2026-11-15: o item de maior custo de manutenção
encontrado não foi bug, foi o tamanho e o acoplamento deste pacote.

Restrições vigentes: Go + `html/template` server-rendered, zero build step, PWA
offline, sem framework HTTP, duas pessoas usando o app.

## Decisão

Quebrar `internal/web` **por domínio, em arquivos no mesmo pacote**, mantendo a
assinatura pública atual (`web.New` devolvendo algo que expõe `Routes()`):

- um arquivo por domínio: `movies.go`, `series.go`, `queue.go`, `lists.go`,
  `settings.go`, `session.go` (login/logout/lang), `pwa.go` (manifest/SW/ícones);
- view models e seu preenchimento moram no arquivo do domínio que os usa;
- helpers transversais (`render`, `flash`, `pageData`, `errText`, `posterURL`)
  ficam em `server.go`, que passa a ser só struct + `New` + `Routes` + helpers;
- `catalog`/`vault`/`auth` continuam sendo as camadas de dados; o pacote `web`
  segue chamando-as direto, como hoje.

**Não-objetivos:** introduzir camada de serviço/use-case, adotar framework
(chi/echo), trocar `html/template` por `templ`, criar `internal/app`, mudar
rotas, mudar contrato de dados ou comportamento observável.

Trade-offs aceitos: o pacote continua grande em número de arquivos, e handler
ainda pode conter regra que deveria estar em `catalog` — a correção disso é
incremental (mover validação para o `Store` quando o campo for tocado), não um
big bang.

## Alternativas Consideradas

- **Manter como está.** Custo zero agora, e o arquivo só cresce: cada
  funcionalidade nova do backlog (#34–#36) adiciona handler e view model no mesmo
  lugar. Rejeitado por ser exatamente o débito que a auditoria apontou.
- **Camada de serviço (`internal/app` ou `web.Service`).** Separaria regra de
  transporte, mas cria uma abstração com uma única implementação e um salto a
  mais para ler qualquer fluxo — ~2.000 linhas de handler não justificam dois
  níveis de indireção. Rejeitado; revisitar se aparecer um segundo consumidor
  dos mesmos casos de uso (API REST, CLI, job).
- **Framework + `templ`.** Resolveria roteamento e tipagem de template, mas
  quebra as restrições registradas (sem build step, `html/template`, binário
  único) e não é a dor atual: a dor é organização, não falta de ferramenta.
- **Separar em pacotes por domínio (`internal/web/movies`, `web/series`).**
  Forçaria exportar view models e helpers entre pacotes ou duplicá-los, e
  criaria ciclos no primeiro helper compartilhado. Arquivos no mesmo pacote dão
  90% do ganho de leitura sem o custo de desenhar a fronteira agora.

## Mais Informações

- Issues relacionadas: #45 (documentação de front), #46–#49 (achados da mesma
  auditoria). O épico de execução deve ser aberto referenciando este ADR.
- A separação é pré-requisito barato para o #44 (gzip/cache) e para o #41
  (CSP): ambos mexem em todos os handlers de escrita de resposta.
- Revisitar se: (a) o app ganhar um segundo consumidor dos casos de uso (API,
  CLI, job), (b) algum arquivo de domínio passar de ~800 linhas, ou (c) o
  pacote `web` precisar ser testado em paralelo por mais de uma pessoa.
