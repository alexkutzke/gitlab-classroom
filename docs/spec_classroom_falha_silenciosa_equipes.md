# Especificação: falha de consulta não pode apagar entrega

Destino: repositório `gitlab-classroom` (`~/work/dev/gitlab-classroom`).
Responde ao `relato_classroom_duplas_2026_09_25.md`, que registra entregas em
dupla sumindo e voltando entre coletas sem que aluno nenhum mexesse no GitLab.

## Problema

A coleta trata erro de consulta à API como resposta negativa. Um 429, um 5xx
ou um timeout num único fork viram "esse fork não tem colega dentro", e a
gravação subsequente apaga o vínculo de `equipes.csv` e rebaixa a entrega do
colega para `sem_fork`.

Três pontos do código produzem isso.

**Fase 2, `coleta.descobrirEquipes`.** O trabalhador abandona o aluno em
silêncio nas três saídas de erro:

```go
projetos, err := c.Cliente.ProjetosDoGrupo(a.Grupo)
if err != nil { return }
p, ok := acharProjeto(...)
if !ok { return }
membros, err := c.Cliente.Membros(p.Completo)
if err != nil { return }
```

O `achados[i]` fica zerado, nenhum convite é montado, e a fase 3 avalia o
colega só pelo grupo próprio.

**Fase 1, `coleta.resolverGrupo`.** Erro é ignorado em todas as tentativas:
`gruposDaTurma` devolve `nil` quando a listagem falha, `Grupo(cand)` com erro
faz `continue`, `MembroDoGrupo` com erro vira "não é membro" e portanto
`sem_acesso`, e a busca por login e a checagem de conta terminam a função em
`ContaGrupoInvisivel`. O rótulo `grupo_invisivel` acumula dois significados:
404 limpo e falha de consulta.

**Gravação, `acoes.Coletar`.** `SubstituirEntregas` e
`SubstituirVinculosDescobertos` regravam o exercício inteiro com o que a coleta
apurou, sem saber que parte dela não chegou a olhar. A perda vira permanente no
arquivo, e a tabela publicada em `material/src/` sai errada.

O efeito em cascata piora o quadro: a fase 1 que falha grava `Grupo` vazio em
`alunos.csv`, o aluno sai de `comGrupo` na coleta seguinte, o fork dele deixa
de ser varrido e os colegas dele também perdem a dupla.

## Por que um exercício cai e o outro do mesmo grupo não

`Membros` é memorizado por projeto, e o cache não memoriza erro. Uma chamada
que falha derruba um fork só, não o grupo inteiro, e a fase 3 refaz
`ProjetosDoGrupo` com sucesso logo em seguida. Daí o padrão do relato, com o
CSS do fork de GRR20260686 perdendo a dupla enquanto o HTML do mesmo grupo
continua certo, dentro da mesma coleta.

## Hipóteses do relato que não se sustentam

- **Paginação de membros.** `porPagina = 100` e o laço segue `NextPage`. Dupla
  com dois ou três membros não chega perto do limite.
- **`/members` contra `/members/all`.** A implementação já usa
  `ListAllProjectMembers`.
- **Ordem do paralelismo.** `achados[i]` é indexado por posição, `comGrupo`
  é derivado em ordem e a ordenação final é `SliceStable`.
- **A regra de `d416241`.** `podeMelhorar` só amplia a busca pelo convite; sem
  convite montado ela não tem o que fazer.

A repetição com espera crescente em 429 existe, mas vem da biblioteca
(`client-go`, `retryHTTPBackoff`), e ela desiste depois do teto de tentativas.
O 429 que `traduzirErro` sabe explicar nunca é visto, porque a fase 2 descarta
o erro antes.

## O que muda

### 1. A fase 2 distingue ausência de falha

`descobrirEquipes` passa a devolver um terceiro valor, `[]FalhaEquipe`, com o
exercício, o dono, o grupo, o projeto e o erro. O trabalhador grava o erro no
`achado` em vez de desistir calado.

```go
type FalhaEquipe struct {
	Exercicio string
	DonoGRR   string
	DonoNome  string
	Grupo     string
	Projeto   string // vazio quando a falha foi antes de achar o fork
	Erro      string
}
```

Fork não encontrado (`acharProjeto` sem resultado) continua sendo ausência, e
não falha: é o caso normal do aluno que não bifurcou aquele exercício.

### 2. A fase 1 distingue ausência de falha

`resolverGrupo` ganha um terceiro retorno com o erro acumulado. A função só o
devolve quando termina sem resposta conclusiva; tentativa que resolve o grupo
devolve erro nulo, mesmo que uma tentativa anterior tenha falhado.

`resolverGrupos` preserva `Grupo`, `SituacaoConta` e `VerificadoEm` do cadastro
quando o erro vem preenchido, e registra uma `FalhaAluno`. `grupo_invisivel`
volta a significar uma coisa só.

### 3. Falha não apaga o que já estava gravado

`Resultado` carrega as falhas das duas fases. `acoes.Coletar` monta, por
exercício, o conjunto de alunos afetados:

- o dono cujo fork não pôde ser lido, e todo aluno que tinha vínculo descoberto
  com esse dono naquele exercício;
- o aluno cuja resolução de grupo falhou, e todo aluno que tinha vínculo
  descoberto apontando para ele.

Para os afetados, a entrega e o vínculo anteriores são mantidos no lugar do que
a coleta apurou às cegas. Para o resto da turma, a regravação segue como hoje.

Aluno afetado sem registro anterior recebe o que a coleta apurou: não há o que
preservar, e deixar a linha de fora esconderia o aluno do relatório.

Vínculo manual continua fora disso, porque `SubstituirVinculosDescobertos` já o
protege.

### 4. A coleta avisa as pioras

`ResumoColeta` ganha `Regressoes`, comparando o estado anterior com o aplicado:

| Caso | Quando entra |
|---|---|
| queda de situação | a entrega era `entregue` e deixou de ser |
| perda de dupla | o aluno tinha vínculo no exercício e deixou de ter |

Coleta inicial não gera regressão, porque não havia entrega anterior com que
comparar. O `classroom coletar` imprime a lista ao final, e a TUI a põe nos
detalhes da tarefa. É o aviso que o relato pede, e vale tanto para a perda real
quanto para o que escapar da defesa do item 3.

### 5. Testes

- `coleta`: falha de membros produz `FalhaEquipe` em vez de silêncio; falha na
  listagem de grupos preserva o grupo gravado no cadastro.
- `acoes`: falha na fase 2 preserva a entrega e o vínculo anteriores do colega;
  saída do fork sem falha nenhuma continua derrubando o vínculo, que é o
  comportamento correto quando a dupla de fato acabou; regressão aparece no
  resumo.
- `gitlab`: paginação de membros em duas páginas, com `httptest` devolvendo
  `X-Next-Page`. Não é rede externa, então a regra de nenhum teste falar com o
  gitlab.com continua valendo. Hoje não há teste nenhum sobre a camada de API.

### 6. Diagnóstico do caso concreto

Com o item 1 no lugar, uma coleta em `ds122_t/` diz se GRR20264587 no CSS é
falha de consulta ou remoção real do fork. Antes disso, o passo 3 de "Como
reproduzir" do relato, que consulta os membros dos dois forks direto na API,
segue sendo a única forma de separar os dois casos retroativamente.

## O que não muda

- A coleta continua sem interromper por falha isolada. Derrubar a rodada
  inteira por um 429 num fork tornaria a ferramenta inútil em dia de limite
  apertado.
- `notas.csv`, `verificacoes.csv` e `devolutivas.csv` seguem intocados pela
  coleta.
- Vínculo de origem `manual` continua vencendo o descoberto.
- O cache continua sem memorizar erro. Memorizá-lo faria a fase 3 herdar a
  falha da fase 2, o que troca uma entrega errada por outra.
