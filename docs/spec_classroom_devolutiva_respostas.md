# Especificação: `classroom devolutiva --respostas`

Destino: repositório `gitlab-classroom` (`~/work/dev/gitlab-classroom`).
Escrita para ser implementada por outra sessão, sem contexto prévio desta.
Continua `spec_classroom_devolutiva.md` e `spec_classroom_devolutiva_revisao.md`,
ambas já implementadas.

## Problema

A devolutiva publicada como issue fica aberta para o aluno responder, e a
resposta dele chega ao professor por e-mail, misturada ao resto. O GitLab só
cria item na lista de Tarefas quando há menção direta, então uma resposta sem
`@alexkutzke` não deixa rastro em lugar nenhum além da caixa de entrada.

Com setenta alunos e cinco exercícios, isso vira fila invisível: não há como
saber quem comentou e continua sem resposta sem abrir uma issue por vez.

O `classroom` já sabe onde estão todas as issues que publicou, em
`.classroom/devolutivas.csv`. Falta perguntar ao GitLab o que aconteceu nelas.

## Como saber se o professor já respondeu

**Sem estado local.** A resposta está na própria issue: cada comentário traz
autor e data. A classificação sai da comparação entre o último comentário do
professor e o último comentário de qualquer outra pessoa, ignorando os
comentários de sistema (`system: true`), que são mudança de rótulo e afins.

| Situação | Regra |
|---|---|
| `sem resposta` | a issue não tem comentário de ninguém além da publicação |
| `aguardando` | o comentário mais recente que não é do professor é posterior ao último comentário do professor, ou o professor ainda não comentou |
| `respondida` | o comentário mais recente da issue é do professor |

O login do professor vem de `Cliente.Eu()`, que já existe. Não escreva o login
no código nem no `config.toml`: o token pode ser trocado por outro dono.

Essa escolha tem uma consequência assumida: responder ao aluno **fora** da issue,
em aula ou por e-mail, deixa a issue marcada como `aguardando` para sempre. O
conserto é comentar na própria issue que o assunto foi tratado em aula, o que
tem o efeito bom de deixar o registro com o aluno. A ferramenta não oferece um
"marcar como respondida" local, justamente para não criar um segundo lugar onde
a verdade mora.

## Nomenclatura: issue e work item

A interface do gitlab.com passou a chamar issue de *work item*, item de trabalho
na tradução, como parte da unificação de issue, tarefa, épico e objetivo num
tipo só. O que muda é o rótulo na tela e a rota nova `/-/work_items/<iid>`.

O que **não** muda, e é o que este código usa: a API REST v4 continua em
`/projects/:id/issues` e `/projects/:id/issues/:iid/notes`, o `iid` continua
sendo o mesmo número, e a rota `/-/issues/<iid>` continua resolvendo. Mantenha
`issue` no código, na interface `Cliente` e na coluna de `devolutivas.csv`, que
é o vocabulário da API.

No texto que o **aluno** lê, evite a palavra: "responda aqui mesmo" funciona
com qualquer rótulo que o GitLab resolva adotar, e "responda nesta issue" vira
instrução que não casa com o que ele vê na tela.

## O que já existe e não deve ser reimplementado

| Onde | O que faz |
|---|---|
| `.classroom/devolutivas.csv` | `exercicio;grr;projeto;issue;url;publicado_em;hash`, todas as issues publicadas |
| `internal/gitlab/gitlab.go`, `Cliente` | `IssuesDoProjeto`, `CriarIssue`, `ComentarIssue` e `Eu`, mais o cache por operação |
| `internal/cli/devolutiva.go` | o comando, a seleção por `--exercicio` e `--grr`, o resumo do final |

## Comportamento pedido

### Comando

```bash
classroom devolutiva --respostas                        # todas as publicadas
classroom devolutiva --respostas --exercicio lab01      # só de um exercício
classroom devolutiva --respostas --todas                # inclui respondidas e sem resposta
classroom devolutiva --respostas --texto                # mostra o comentário do aluno por inteiro
```

`--respostas` não publica nada e não combina com `--aplicar`, `--confirmar` nem
`--refazer`: pedir os dois juntos é erro de uso, com mensagem dizendo isso.

### Saída padrão

Só o que está `aguardando`, que é a fila de trabalho:

```
lab01  Laboratório 1
  ALUNO                        COMENTOU EM        HÁ      COMENTÁRIO
  GABRIEL CAMPOS TEIXEIRA      23/09 21:14        1 dia   "professor, o bloco 3 eu fiz mas..."
  ISABELA NUNES AMARAL         24/09 08:02        7 h     "tenho dúvida sobre o defeito 5..."

2 aguardando resposta, 5 respondidas, 12 sem resposta do aluno.
```

O trecho do comentário é a primeira linha, cortada em 60 caracteres. Com
`--texto`, cada item sai em bloco, com o comentário inteiro e o link da issue,
no mesmo formato que `--texto` já usa na publicação.

Com `--todas`, as três situações aparecem, cada uma em sua seção, e a coluna
`HÁ` continua sendo o tempo desde o último comentário que não é do professor.

Issue fechada fica de fora, sempre: se você fechou, o assunto acabou.

### Ordem

Dentro de cada exercício, o mais antigo primeiro. A fila de quem espera resposta
há mais tempo é a que interessa, e não a mais recente.

## Mudança na interface `Cliente`

```go
// ComentarioIssue é um comentário de issue, do jeito que interessa aqui.
type ComentarioIssue struct {
    Autor   string    // username de quem escreveu
    Data    time.Time // created_at
    Texto   string
    Sistema bool      // comentário gerado pelo GitLab, e não por pessoa
}

// ComentariosDaIssue lista os comentários de uma issue, em ordem de criação.
ComentariosDaIssue(projeto string, iid int64) ([]ComentarioIssue, error)
```

Entra no cache por operação, como as demais listagens de leitura.

**Custo.** Uma requisição por issue publicada. Numa turma com setenta issues
isso é aceitável e cabe folgado na cota, mas piora se o comando virar hábito
diário sobre o semestre inteiro. Duas defesas, nessa ordem:

1. `--exercicio` restringe a varredura, e é o uso esperado depois de publicar
   uma rodada;
2. se o custo incomodar, a otimização é pedir antes
   `GET /issues?scope=created_by_me&updated_after=<menor publicado_em>`, que
   devolve num punhado de páginas todas as issues do professor tocadas desde a
   publicação, e só então buscar os comentários das que aparecerem ali. Deixe
   para quando doer: a versão simples é honesta e o código fica menor.

## Segunda etapa, opcional

Responder do terminal, reaproveitando `ComentarIssue`, que já existe:

```bash
classroom devolutiva --responder --exercicio lab01 --grr GRR20262853
```

Abre o `$EDITOR` com o comentário do aluno citado em bloco, o professor escreve
a resposta abaixo, e ao salvar o texto vira comentário na issue. Sem `--grr`,
percorre a fila de `aguardando` um a um, com as mesmas teclas da revisão
(`s` responder, `n` pular, `q` sair).

Implemente só depois que `--respostas` estiver em uso: a fila visível já resolve
o problema principal, que é não perder aluno esperando.

## Testes

Nenhum teste toca o gitlab.com.

1. issue sem comentário nenhum é `sem resposta`;
2. issue com último comentário do aluno é `aguardando`;
3. issue com último comentário do professor é `respondida`;
4. comentário de sistema não muda a classificação;
5. comentário de um terceiro, que não é o professor, conta como do aluno: é o
   caso da entrega em dupla, em que o colega comenta;
6. issue fechada fica de fora mesmo com comentário do aluno pendente;
7. saída padrão traz só `aguardando`; `--todas` traz as três seções;
8. `--respostas` com `--aplicar` recusa com erro de uso;
9. a ordem dentro do exercício é do comentário mais antigo para o mais recente.

## O que não fazer

- não gravar em `devolutivas.csv` nenhuma marca de respondida: a issue é a
  fonte;
- não fechar issue automaticamente;
- não publicar nada com `--respostas`;
- não escrever o login do professor em configuração, tirando-o de `Eu()`.

## Documentação a atualizar junto

- `README.md` e `CLAUDE.md` do `gitlab-classroom`;
- a skill `correcao-ds122`, na seção "Publicar o comentário no fork do aluno",
  que ganha o passo de acompanhar as respostas.
