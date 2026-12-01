# Especificação: o commit avaliado sai da ordem do histórico, e não da data

Destino: repositório `gitlab-classroom` (`~/work/dev/gitlab-classroom`).
Escrita para ser implementada por outra sessão, sem contexto prévio desta.

A árvore de trabalho do repositório tinha, em 28/09/2026, cerca de 750 linhas
alteradas e não commitadas, inclusive em `internal/coleta/coleta.go`. Os números
de linha abaixo são dessa versão. Confira o estado da árvore antes de começar.

## Problema

A coleta escolheu como commit avaliado um commit que não é o último do ramo, e o
aluno foi corrigido sobre um trabalho três commits mais antigo que o entregue.

Caso que revelou a falha, no `lab01` da turma `ds122_n`, prazo 20/09/2026:

```
lab01;GRR20260844;entregue;ds122-2026-2-n-grr20260844/ds122-lab-01-assignment;5638538c...;2026-09-18T02:06:58-03:00;15;5638538c...;2026-09-18T02:06:58-03:00;0;...
```

Histórico do ramo `main` do fork, do topo para a base:

```
* 1fb2ad2  2026-09-18T02:38:48Z      Editar estilo.css           (editor web do GitLab)
* b390550  2026-09-18T02:37:17Z      Editar respostas.md         (editor web do GitLab)
* 741c8c6  2026-09-17T23:35:24-03:00 Resolução exercicio 3 e 4
*   8a7da38  2026-09-17T23:34:56-03:00 Sobre pro gitlab       (merge)
|\
| * 29b2693  2026-09-17T21:45:45-03:00 Resolução do respostas.md
* | 5638538  2026-09-18T02:06:58-03:00 Sobe arquivos pra lab
|/
* 7b480f9  2026-09-17T21:35:52-03:00 ...
```

O `5638538` foi feito numa máquina com o relógio adiantado. Ele é pai do merge
`8a7da38`, de 23:34 de 17/09, e por isso existia antes dele, mas traz a data de
18/09 às 02:06 (05:06 UTC). É a data mais recente do ramo inteiro. O topo real,
`1fb2ad2`, é de 17/09 às 23:38 (horário de Brasília), dentro do prazo, e tem os
blocos 3 e 4 que faltavam no `5638538`. O aluno recebeu 80 e, recorrigido sobre
o topo, 100.

## Causa

`internal/coleta/coleta.go`, `coletarNoProjeto` (linha 661), ordena os commits
próprios do aluno pela data e toma o primeiro que cabe no prazo:

```go
sort.SliceStable(proprios, func(i, j int) bool { return proprios[i].Data.After(proprios[j].Data) })
base.UltimoCommit = proprios[0].SHA
...
for _, cm := range proprios {
	if !cm.Data.After(limite) {
		base.Commit = cm.SHA
```

A data de commit é gravada pela máquina de quem commitou. O código trata a data
como se ela desse a ordem dos commits, e essa ordem quem dá é o grafo: um commit
é posterior a todos os seus ancestrais, qualquer que seja a data que ele traga.
Quando um relógio está errado, a ordenação por data põe no topo um commit que o
histórico tem como antigo.

`gl.Commit` (`internal/gitlab/gitlab.go:48`) não guarda os pais do commit, então
hoje a coleta não tem como saber a ordem real.

## Regra nova

O commit avaliado é **o primeiro commit do aluno, percorrendo o histórico do
ramo padrão a partir do topo, cuja data está dentro do prazo**. O percurso segue
a ordem topológica: nenhum commit aparece antes de um descendente seu. Entre
commits sem relação de ancestralidade, como os dois lados de um merge, desempata
a data mais recente, que é o que `git log --topo-order` faz.

Consequências da regra:

- no caso acima, o avaliado passa a ser o `1fb2ad2`;
- quando o topo está dentro do prazo, ele é o avaliado, mesmo que algum
  ancestral traga data posterior ao prazo por relógio errado. O topo contém
  esse ancestral, e o conteúdo existia na data do topo;
- quando o aluno commita depois do prazo com o relógio certo, nada muda em
  relação a hoje: o percurso desce pelo histórico até o primeiro commit dentro
  do prazo.

`UltimoCommit` passa a ser o topo do ramo, e não o commit de data mais recente.
`DataUltimo` e `AtrasoDias` saem da data do topo.

## Correção pedida

1. **Pais no commit.** `gl.Commit` ganha o campo `Pais []string`, preenchido em
   `converterCommit` (`internal/gitlab/gitlab.go:521`) a partir de
   `api.Commit.ParentIDs`. A versão em uso do cliente, `client-go` v1.46.0, não
   tem o parâmetro `order=topo` da API em `ListCommitsOptions`, por isso a
   ordenação é feita localmente, com os pais.

2. **Ordem topológica.** Função nova em `internal/coleta`, pura e testável sem
   cliente:

   ```go
   // ordemDoHistorico devolve os commits do topo para a base, sem nunca pôr um
   // commit antes de um descendente seu. Entre commits sem relação de
   // ancestralidade, vem primeiro o de data mais recente.
   func ordemDoHistorico(commits []gl.Commit) []gl.Commit
   ```

   Algoritmo de Kahn sobre o grafo filho para pai, restrito aos SHAs da lista
   recebida: pai que não está na lista (commit do modelo além da paginação, por
   exemplo) é ignorado. A fila de prontos sai por data decrescente. Commit que
   não se alcança por esse percurso, o que só acontece com lista truncada por
   `paginaMaxima`, vai para o fim, em ordem de data, sem erro.

3. **Aplicação em `coletarNoProjeto`.** A ordenação vale sobre a lista
   **completa** do ramo, antes de tirar os commits do modelo: o grafo precisa
   dos commits do modelo para ligar os do aluno. Depois, `semOsDoModelo` filtra
   mantendo a ordem. O `sort.SliceStable` da linha 700 sai. O laço que escolhe o
   commit avaliado continua igual, agora percorrendo a lista na ordem nova.

4. **Aviso de data fora de ordem.** Quando algum commit do aluno traz data
   posterior à de um descendente seu, a entrega recebe em `Detalhe` o texto
   `"data de commit fora da ordem do histórico"`, acrescentado ao detalhe que já
   existir. Não muda a situação nem a nota. Serve para o professor saber que
   aquele aluno tem relógio errado e olhar com cuidado. Basta comparar cada
   commit com o seu sucessor na ordem nova, porque a ordem topológica garante
   que um descendente aparece antes.

## O que não muda

- A chamada com `todos=true` sobre o fork, para achar trabalho fora do ramo
  padrão, e o conjunto de SHAs do modelo por ramo, de
  `spec_classroom_commits_do_modelo.md`.
- A classificação em `fork_sem_commit`, `sem_commit_no_prazo` e `entregue`, e a
  comparação entre forks de dupla.
- A regra de prazo em `turma.Data.FimDoDia`.
- `notas.csv`. Coletar de novo não toca nota lançada.

## Risco aceito

A data do commit continua sendo declarada pelo aluno, e a correção não resolve o
relógio errado na borda do prazo: um topo feito depois do prazo numa máquina
atrasada ainda passa como entregue. Resolver isso exige a hora do push, que o
GitLab registra no histórico de eventos do projeto e que custa uma requisição a
mais por aluno. Fica fora desta correção. Se o aviso do item 4 aparecer em
entrega de borda de prazo, a conferência é manual.

## Testes

Padrão do repositório: teste de tabela sobre cliente dublado, sem falar com o
gitlab.com.

- `ordemDoHistorico`, teste de tabela com: histórico linear com datas em ordem;
  histórico linear com um commit do meio adiantado; o grafo do caso acima,
  reproduzido com os mesmos SHAs abreviados e datas; merge com os dois lados em
  datas intercaladas; lista com pai ausente.
- `internal/coleta/coleta_test.go`: caso novo com o histórico do GRR20260844. O
  cliente falso devolve o ramo `main` com os commits na ordem da API e as datas
  reais, prazo 20/09/2026. Esperado: `Commit == "1fb2ad2"`,
  `UltimoCommit == "1fb2ad2"` e o aviso do item 4 em `Detalhe`. O teste tem que
  falhar contra o código atual, que devolve `5638538`.
- Caso com commit do aluno depois do prazo e relógio certo: o avaliado continua
  sendo o último dentro do prazo, e `AtrasoDias` sai da data do topo.
- Os dublês de `Commits` em `internal/coleta/coleta_test.go:101`,
  `internal/tui/tarefa_test.go:59`, `internal/acoes/coletar_test.go:68` e
  `internal/acoes/devolutiva_test.go:77` não mudam de assinatura. Os que
  devolvem histórico passam a preencher `Pais` onde o teste depende da ordem.

## Como verificar depois de implementar

Na pasta `ds122_n/`, com o token no chaveiro:

```
classroom coletar --exercicio lab01 --detalhado --dry-run
```

O GRR20260844 tem que aparecer como `entregue`, com commit avaliado `1fb2ad2` e
o aviso de data fora de ordem. Em seguida, rode o `--dry-run` de todos os
exercícios nas duas turmas e compare o commit avaliado com o de `entregas.csv`:
a única diferença esperada é essa. Qualquer outra é caso novo a examinar antes de
gravar.

A nota do GRR20260844 já foi relançada à mão em 28/09 (100 no `lab01`), e o
`notas.csv` não muda com a coleta.

## Fora do escopo

Na varredura de 28/09, dois registros da turma `ds122_t` tinham como commit
avaliado um SHA que não existe no clone local: `css` do GRR20260851 (`6cc371c`)
e `prepare` do GRR20266284 (`4f68642`). É outro problema, provavelmente clone
anterior a um force-push ou commit fora do ramo padrão, e não está coberto aqui.
