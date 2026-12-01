# Relato: classroom perde entrega em dupla entre coletas

Registrado em 25/09/2026, a partir de dois e-mails de alunos da turma da
tarde (DS122, `ds122_t/`). Material para investigação no repositório
`~/work/dev/gitlab-classroom`.

## Sintoma

Aluno que entregou em dupla pelo fork do colega aparece como
`ok (dupla)` na tabela de entregas e, numa coleta posterior, passa a
`sem fork` ou `sem grupo`, sem que nenhum dos dois tenha mexido no
GitLab. A nota já lançada não é afetada, mas a tabela publicada no
material fica errada e gera reclamação.

Em pelo menos um caso a situação oscilou: voltou a `ok (dupla)` numa
coleta e caiu de novo na seguinte, no mesmo dia.

## Casos observados

Levantados pelo histórico git de
`material/src/DS122_TADSV2_entregas.md`, comparando a coluna de cada
exercício entre commits consecutivos gerados por
`atualizar_entregas.sh`.

| GRR | Exercício | Antes | Depois | Commit da tabela |
|---|---|---|---|---|
| GRR20264587 | CSS | ok (dupla) | sem fork | `0da5a8e`, 16/09 15:19 |
| GRR20260851 | CSS | ok (mexeu +1d) (dupla) | sem commit | `0da5a8e`, 16/09 15:19 |
| GRR20266284 | Laboratório 1 | sem commit (dupla) | sem fork | `f0d4c4b`, 17/09 16:37 |
| GRR20266284 | Laboratório 1 | sem fork | ok (dupla) | `4c0ac1a`, 18/09 18:22 |
| GRR20263928 | Laboratório 1 | sem grupo | ok (dupla) | `4c0ac1a`, 18/09 18:22 |
| GRR20263928 | CSS | ok (dupla) | sem grupo | `6333cc3`, 18/09 19:55 |
| GRR20263928 | Laboratório 1 | ok (dupla) | sem grupo | `6333cc3`, 18/09 19:55 |
| GRR20266284 | Laboratório 1 | ok (dupla) | sem fork | `6333cc3`, 18/09 19:55 |

O `4c0ac1a` e o `6333cc3` foram gerados com uma hora e meia de
intervalo, e GRR20263928 e GRR20266284 entram e saem da dupla entre
os dois.

Na turma da noite (`DS122_TADSN2_entregas.md`) houve uma perda, antes
desse período: GRR20261725 passou de `ok (dupla)` para `sem commit` no
HTML, e de `sem commit (dupla)` para `sem fork` no prepare, no commit
`bf3da1c` (11/09, 08:33). Esse commit foi gerado depois de `d416241`
(10/09), que mexeu justamente na regra da dupla, então pode ter outra causa. Não investiguei.

## Estado atual (coleta de 22/09, 07:45)

Em `ds122_t/.classroom/`:

- **GRR20264587 (CSS)**: `entregas.csv` com `sem_fork`, e nenhuma
  linha `css` para ele em `equipes.csv`. No HTML, a mesma dupla aparece
  certa: `entregue`, fork de GRR20260686, com a linha
  `html;GRR20264587;GRR20260686` em `equipes.csv`. O fork de CSS da
  colega é `ds122-2026-2-t-grr20260686/ds122-css-assignment`. Segundo a
  aluna, os membros dos dois forks estão configurados do mesmo jeito.
  Não conferi a lista de membros no GitLab.
- **GRR20263928 (CSS)**: `grupo_invisivel`, sem linha `css` em
  `equipes.csv`. HTML e lab01 voltaram a sair como entrega
  compartilhada do fork de GRR20263137. Esse aluno tem um fator a mais:
  o grupo dele no GitLab tem nome errado
  (`ds122-2026-2-t-grr202631372`), então o grupo com o GRR dele não
  existe. Mesmo assim, HTML e lab01 foram encontrados pela dupla, e o
  CSS não.
- **GRR20266284 (lab01)**: hoje `entregue`, compartilhada, fork de
  GRR20265942. Oscilou três vezes entre 17/09 e 22/09.
- **GRR20260851 (CSS)**: hoje `fork_sem_commit` no fork próprio. Pode
  ser um caso legítimo, com o aluno criando um fork vazio depois. Aí
  entraria a regra do commit `d416241` (fork próprio vazio não esconde
  a dupla), que deveria manter a entrega do colega.

## O código não mudou entre as oscilações

`git log` do `gitlab-classroom` não tem commit entre `a8de7ac`
(11/09, 08:50) e `c8db54e` (22/09, 09:49). As mudanças de 16/09 e de
18/09 aconteceram com o mesmo código, supondo que o binário instalado
na época correspondia ao HEAD. O binário atual em `~/go/bin/classroom`
é de 22/09, 13:48, e não sei qual estava instalado antes.

Por isso a causa provável está numa resposta da API que varia entre
chamadas, e não numa regressão. Hipóteses a verificar, sem ordem de
probabilidade:

1. Paginação na listagem de membros ou de forks do projeto modelo,
   com resultado truncado ou em ordem instável.
2. Diferença entre membros diretos e membros herdados
   (`/members` contra `/members/all`), ou atraso na propagação de
   membros pela API.
3. Erro transitório da API (limite de requisições, 5xx, timeout)
   tratado como "nenhum membro" em vez de falha da coleta.
4. Com a coleta em paralelo (`paralelismo = 8`), a descoberta da dupla
   depender da ordem em que os alunos são processados.
5. Interação com a regra de `d416241`, se algum dos alunos tiver fork
   próprio vazio que apareça e suma na listagem.

## Como reproduzir

1. Em `ds122_t/`, rodar `classroom coletar` duas ou três vezes seguidas,
   guardando uma cópia de `.classroom/entregas.csv` e de
   `.classroom/equipes.csv` a cada rodada.
2. Comparar as linhas de GRR20264587, GRR20263928 e GRR20266284 entre
   as rodadas.
3. Consultar direto na API a lista de membros de
   `ds122-2026-2-t-grr20260686/ds122-css-assignment` e de
   `ds122-2026-2-t-grr20260686/ds122-html-assignment`, e comparar com o
   que o classroom registrou.

## O que se espera da correção

- A dupla, uma vez detectada, não pode sumir por falha ou variação da
  API. Erro de consulta precisa abortar a coleta ou manter o estado
  anterior, com aviso.
- Se a perda for real (aluno removido do fork), a coleta deveria
  avisar a mudança de `ok (dupla)` para outra situação, porque isso
  quase sempre vira e-mail de aluno.
- Teste que cubra a descoberta da dupla com membros em mais de uma
  página.
