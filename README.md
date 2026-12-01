# gitlab-classroom

Coleta e acompanhamento das entregas de exercícios feitas pelos alunos no
gitlab.com, em linha de comando.

Cada aluno mantém um grupo privado com os *forks* dos repositórios de
exercício da disciplina. O `classroom` percorre esses grupos, separa os commits
do aluno dos que vieram do repositório-modelo, decide a situação da entrega
pelo prazo e guarda tudo em arquivos texto dentro da pasta da turma.

## Instalação

```bash
go install github.com/alexkutzke/gitlab-classroom/cmd/classroom@latest
```

O binário se chama `classroom`. Dentro do repositório, `go install ./cmd/classroom`.

## Token de acesso

A coleta usa a API do GitLab. Gere um token pessoal com escopo `read_api` em
<https://gitlab.com/-/user_settings/personal_access_tokens> e forneça-o de uma
destas formas, nesta ordem de prioridade:

```bash
classroom coletar --token glpat-...
export GITLAB_TOKEN=glpat-...
secret-tool store --label='GitLab classroom' service gitlab user alexkutzke
```

Também vale apontar um arquivo em `token_arquivo`, no `config.toml`. O token
nunca é gravado dentro de `.classroom/`.

`read_api` basta para coletar, clonar, verificar e corrigir. `classroom
devolutiva` publica issue no fork do aluno, e escrita exige o escopo `api`.

```bash
classroom token    # diz de onde veio o token e testa a conexão
```

## A interface interativa

`classroom`, sem subcomando, abre a interface de terminal. Os subcomandos
continuam valendo e são o caminho para scripts; fora de um terminal, o binário
sem argumento imprime a ajuda em vez de tentar desenhar tela.

```bash
cd ~/.../2026-02/ds122/ds122_n
classroom
```

Cada tela é feita de painéis com borda, no desenho do `painel` e do
`diario`: a lista à esquerda, numerada `[1]`, e o detalhe do item
selecionado à direita, `[2]`, que muda junto com o cursor, sem `enter`. O
painel em foco tem a borda azul. A primeira linha leva as abas das telas, a
turma e, com uma operação em curso, o andamento dela ("coletando 12/31"),
visível em qualquer tela. A última linha leva as teclas que valem no painel
em foco, ou a mensagem da última ação até a próxima tecla. Abaixo de 100
colunas, os painéis se empilham e o detalhe ocupa a tela quando está em
foco.

A tela inicial tem `[1]` os exercícios, com as contagens do `classroom
resumo`, `[2]` o detalhe do selecionado, `[3]` as pendências e, com tarefa em
curso ou recém-terminada, `[4]` o registro dela. `enter` numa pendência leva
ao exercício dela. `enter` num exercício abre a turma linha a linha, com o
detalhe da entrega do aluno ao lado: fork, commits, suíte, nota, comentário
inteiro e devolutiva.

| Tecla | Onde | Ação |
|---|---|---|
| `tab` `shift+tab`, `1` a `4` | todas | foco no painel seguinte, anterior, ou direto |
| `j` `k`, setas, `g` `G`, `pgup` `pgdown` | todas | move na lista; com o foco no detalhe, rola |
| `enter` | painel, exercícios | abre |
| `esc` `q` | todas | volta; no painel, sai. `esc` no detalhe devolve o foco à lista |
| `p` `x` `a` `e` `t` | todas | painel, exercícios, alunos, equipes, tarefas |
| `?` | todas | caixa com todas as teclas; qualquer tecla fecha |
| `r` | todas | relê os arquivos do disco |
| `C` `S` | todas | coleta todos os exercícios; sincroniza o cadastro |
| `c` `l` `v` | exercício | coleta, clona, verifica |
| `n` `N` | exercício | corrige; só quem ainda não tem nota |
| `o` `w` | exercício | abre o clone no `$EDITOR`; abre o projeto no GitLab |
| `V` `X` | exercício | vincula e desvincula entrega em dupla |
| `s` `/` | exercício | ordem (nome, situação, nota) e filtro |
| `n` `T` `D` `P` `V` `I` `K` `A` `z` | exercícios | cadastra, edita campos e categoria, arquiva, mostra arquivados |
| `d` `u` | equipes | desfaz o vínculo; procura membro de fork sem cadastro |
| `E` | painel | exporta o relatório e a planilha de notas |

As operações de rede rodam em segundo plano, com barra de progresso, e `esc`
cancela. Coleta cancelada não grava nada: aplicar o que veio pela metade
apagaria a entrega de quem não chegou a ser visitado. O que cada operação
apurou fica na tela de tarefas, inclusive os erros por aluno, que de outro
modo sumiriam com a barra de progresso.

A tela de correção é a mesma do `classroom corrigir`, embutida como subtela:
as teclas e as regras de nota são idênticas. Ela também é dividida em `[1]`, a
lista de alunos, e `[2]`, a entrega do selecionado, onde a nota e o
comentário são digitados, no lugar do valor. Com o foco em `[2]`, `j` e `k`
rolam o detalhe, e os dígitos continuam lançando a nota.

Ação difícil de desfazer pede confirmação: arquivar exercício e desfazer
vínculo de equipe.

## Uso pela linha de comando

### Criar a turma

Rode na pasta da turma, a mesma que já tem o `.diario/`:

```bash
cd ~/.../2026-02/ds122/ds122_n
classroom init
```

Disciplina, turma e semestre são lidos do `.diario/turma.toml`; o cadastro de
alunos, do `.diario/alunos.csv`, que já vem do SIGA. O turno sai do sufixo da
pasta (`_n` ou `_t`). As opções `--codigo`, `--semestre`, `--turno`,
`--namespace` e `--padrao-grupo` entram só para corrigir ou completar.

O padrão de nome do grupo de cada aluno fica em `config.toml`:

```toml
padrao_grupo = "{codigo}-{ano}-{periodo}-{turno}-{grr}"
```

que resolve para `ds122-2026-2-n-grr20249999`, o nome pedido à turma nas
instruções de submissão.

### Cadastrar os exercícios

```bash
classroom exercicios add --repo ds122-prepare-assignment --prazo 2026-08-15
classroom exercicios add --repo ds122-html-assignment --prazo 2026-09-05 \
                         --titulo "HTML e CSS" --peso 2
classroom exercicios
```

O `--repo` é o nome do projeto-modelo dentro do namespace da disciplina, que é
também o nome do fork do aluno. O apelido curto sai do nome do repositório
(`ds122-html-assignment` vira `html`); `--id` muda isso.

Exercício que saiu do cronograma vai para `classroom exercicios arquivar --id X`,
o que o tira das coletas sem apagar o que já foi coletado.

Na tabela do `relatorio`, as colunas seguem a ordem do prazo. Dois exercícios
com o mesmo prazo empatam pelo `--ordem` de cada um, e só na ausência dos dois
o desempate cai no `--id`:

```bash
classroom exercicios editar --id prepare --ordem 1
classroom exercicios editar --id html --ordem 2
```

Sem `--ordem` definido, nada muda: é o mesmo desempate por `--id` de sempre.

#### Trabalho prático, entregue em partes

O trabalho é entregue em partes dentro do mesmo repositório, cada uma com seu
prazo, seu peso e seus critérios. Cadastre uma parte por prazo, com `--id`
próprio e `--categoria trabalho`:

```bash
classroom exercicios add --repo ds122-trabalho --id trabalho1 \
                         --prazo 2026-09-30 --peso 30 --categoria trabalho
classroom exercicios add --repo ds122-trabalho --id trabalho2 \
                         --prazo 2026-10-28 --peso 30 --categoria trabalho
classroom exercicios add --repo ds122-trabalho --id trabalho3 \
                         --prazo 2026-11-25 --peso 40 --categoria trabalho
```

A categoria agrupa os exercícios que viram uma avaliação só no `diario`. Sem
`--categoria`, vale `exercicio`, que é o cadastro de sempre. As partes de uma
categoria têm média própria na planilha e consolidação própria, separadas das
dos exercícios em sala.

Como o repositório é o mesmo nas três, o `--id` é obrigatório a partir da
segunda parte, e o nome do repositório deixa de servir de apelido: `--exercicio
ds122-trabalho` passa a responder com a lista das partes, em vez de escolher
uma delas.

Cada parte é coletada, clonada, verificada e corrigida como qualquer
exercício. A entrega de cada uma é o commit mais recente até o prazo daquela
parte, e a dupla é descoberta de novo em cada uma.

#### Reentrega num ramo próprio

Quando uma parte já entregue reabre para correção e o ramo padrão já avançou
para a parte seguinte, o aluno corrige num ramo próprio, criado a partir do
commit avaliado. A coluna `ramo` de `exercicios.csv` diz de que ramo do fork a
entrega daquela parte é coletada:

```bash
classroom exercicios editar --id trabalho1 --ramo reentrega --prazo 2026-11-20
classroom exercicios editar --id trabalho2 --ramo reentrega --prazo 2026-11-20
classroom exercicios editar --id trabalho1 --sem-ramo    # volta ao ramo padrão
```

Com o ramo cadastrado, só os commits desse ramo contam: o ramo padrão, onde a
parte seguinte avança, fica de fora. O prazo e a escolha do commit mais recente
até 23h59 do dia continuam iguais, e o `clonar` posiciona o clone no commit do
ramo como em qualquer exercício. A coluna é opcional; vazia, vale o ramo padrão
do fork.

Fork sem o ramo fica como `sem_ramo`, com o ramo esperado no detalhe. Na
reentrega, é o aluno que não pediu reentrega e mantém a nota já lançada: não
entra nas pendências do painel, não conta como piora na saída da coleta e tem
contagem própria no `classroom resumo` (`sem_ramo` no JSON). Na tabela
publicada pelo `relatorio`, aparece como "sem reentrega". A coleta regrava
`entregas.csv`, então a linha desse aluno deixa de mostrar o commit avaliado
antes; a nota, em `notas.csv`, não muda.

### Reconciliar as contas

```bash
classroom sync
classroom sync --dry-run
classroom sync --sem-gitlab    # só reimportar o cadastro do diario
```

Reimporta o cadastro e procura o grupo de cada aluno no GitLab. Nome, e-mail e
situação vêm do SIGA e sobrescrevem o que estava aqui; usuário, grupo e
situação da conta são apurados contra o GitLab. Ninguém é apagado: quem sai da
lista do SIGA vira `cancelado` e conserva as entregas coletadas.

O que o sync distingue, e que a mensagem única "fork não encontrado" escondia:

| Situação | O que aconteceu |
|---|---|
| `ok` | grupo com o nome do padrão, professor associado |
| `grupo_divergente` | grupo acessível, com outro nome; o relatório mostra qual |
| `sem_acesso` | grupo existe e é visível, mas sem o professor como reporter. A entrega ainda é coletada quando o grupo abre, o que é comum no fork de um modelo da disciplina |
| `sem_conta` | nenhum usuário com o GRR no gitlab.com |
| `grupo_invisivel` | o grupo não foi criado, ou foi criado privado sem compartilhar. A API não separa os dois casos |

### Coletar as entregas

```bash
classroom coletar
classroom coletar --exercicio html --detalhado
classroom coletar --exercicio html --dry-run
```

Para cada aluno e cada exercício: localiza o fork no grupo, lista os commits do
ramo padrão, descarta os que também existem no repositório-modelo e avalia o
commit mais recente até as 23h59 do dia do prazo.

O que fica registrado por entrega: situação, commit avaliado, número de commits
do aluno, último commit (mesmo depois do prazo) e o atraso em dias. Distinguir
"não fez" de "fez depois" importa porque os dois casos pedem encaminhamentos
diferentes.

Aluno que trabalhou fora do ramo padrão aparece como `fork_sem_commit` com o
detalhe dizendo quantos commits existem em outros ramos, em vez de sumir do
relatório.

A coleta regrava as entregas dos exercícios coletados e **nunca toca nas notas
lançadas**: são arquivos separados justamente por isso.

### Consultar

```bash
classroom status              # panorama: cadastro pendente e cada exercício
classroom alunos              # o cadastro, com grupo e situação da conta
classroom alunos silva        # busca por nome, GRR ou e-mail
classroom resumo              # contagens por exercício, uma linha cada
classroom resumo --json       # as mesmas contagens, no contrato que o painel lê
```

`resumo` lê só o `.classroom/`, sem consultar o GitLab. Por exercício ativo,
traz as entregas no prazo, as atrasadas, as sem entrega e os erros de coleta,
quantas foram corrigidas, quantas esperam correção, as verificações feitas
sobre commit antigo e as devolutivas por publicar, contadas por fork. No topo
vêm o instante da coleta mais recente e o cadastro pendente. A saída em JSON
é a que o `painel` usa, e o formato está em `internal/cli/testdata/resumo.golden.json`.

### Baixar os forks para corrigir

```bash
classroom clonar --exercicio html
classroom clonar --exercicio html --so-entregues
```

Clona, ou atualiza se já existir, o fork de cada aluno e deixa o clone no
commit avaliado, sob o ramo local `entrega/<exercicio>`. Um ramo, e não um
checkout solto, porque HEAD destacado silencioso era o defeito do script
antigo: quem abrisse a pasta depois não sabia em que ponto do histórico estava
olhando.

Os clones ficam em `entregas/<exercicio>/<grr>-<nome>/`, fora do
`.classroom/`. A autenticação é por SSH, com a chave que o git já usa.

```bash
classroom abrir --exercicio html --grr GRR20259001          # no $EDITOR
classroom abrir --exercicio html --grr GRR20259001 --web    # no GitLab
```

### Corrigir e lançar nota

```bash
classroom corrigir --exercicio html
classroom corrigir --exercicio html --sem-nota
```

Abre a lista da turma com a situação apurada pela coleta, o resultado da
verificação automática, se houver, e a nota já lançada. A escala vai de 0 até
`nota_maxima` do `config.toml`, que o `init` deixa em 100.

| Tecla | Ação |
|---|---|
| `j` `k` ou setas | move o cursor |
| `D` | liga ou desliga repetir a nota nos integrantes da mesma entrega |
| `0`-`9` | começa a digitar a nota do aluno sob o cursor |
| `n` | edita a nota |
| `c` | edita o comentário devolvido ao aluno |
| `r` | repete a última nota lançada, com o comentário dela |
| `x` | apaga a nota |
| `o` | abre o clone no `$EDITOR` |
| `/` | filtra por nome |
| `enter` | grava |
| `q` `esc` | sai sem gravar |

Refazer a correção carrega o que estava gravado, em vez de duplicar. Para uma
nota isolada, sem abrir a interface:

```bash
classroom nota --exercicio html --grr GRR20259001 --valor 90 --comentario "faltou o rodapé"
classroom nota --exercicio html --grr GRR20259001 --remover
```

### Publicar a devolutiva ao aluno

O comentário escrito na correção fica em `notas.csv` e, sozinho, não chega a
quem entregou. `classroom devolutiva` publica cada um como issue no fork do
próprio aluno, ao lado do código a que se refere.

```bash
classroom devolutiva --exercicio html                        # ensaio
classroom devolutiva --exercicio html --texto                # ensaio, com o texto de cada um
classroom devolutiva --exercicio html --aplicar --confirmar --prazo 2026-10-05
classroom devolutiva --exercicio html --aplicar --prazo 2026-10-05
classroom devolutiva --exercicio html --grr GRR20259001 --refazer --aplicar
classroom devolutiva                                         # o que já foi publicado
```

Publicar é escrita, e o token precisa do escopo `api`. O `read_api` que basta
para coletar não abre issue, e o gitlab.com responde a isso com um 404 de
projeto inexistente, que o comando traduz.

Entra na rodada quem tem nota lançada **com comentário** e fork conhecido. Os
demais aparecem no resumo do final com o motivo: sem nota, nota sem comentário
ou sem fork. Quem não entregou fica de fora porque não há onde publicar, e
esses casos seguem por e-mail.

Sem `--aplicar` nada é enviado: o ensaio é o padrão. A issue não leva nota, nem
no título nem no corpo, e fica aberta para o aluno responder; o registro da
nota continua sendo o `diario` e o UFPR Virtual. A menção ao usuário no corpo é
o que gera a notificação, e o aluno sem `usuario` cadastrado recebe a issue sem
menção.

O que foi publicado fica em `devolutivas.csv`, com o número da issue e um
resumo do comentário. Na rodada seguinte, quem já tem issue com o mesmo
comentário fica de fora, e quem teve o comentário alterado depois aparece como
devolutiva desatualizada, republicada só com `--refazer`, que acrescenta um
comentário à issue existente em vez de abrir outra. Issue de mesmo título já
aberta no projeto é reconhecida e registrada sem publicar nada, o que cobre o
arquivo perdido e a issue criada à mão.

Na entrega em dupla há um fork só, então há uma issue só, com os dois
mencionados.

#### Conferir e revisar antes de publicar

O comentário foi escrito para a planilha do professor e vira mensagem pública
para o aluno, o que costuma pedir ajuste de uma frase ou outra. `--texto`
mostra, no ensaio, o corpo inteiro que cada um receberia, em lugar da tabela:

```bash
classroom devolutiva --exercicio html --texto
```

O que aparece na tela é o mesmo texto que vai para o GitLab, montado pela
mesma função, com quebra em 72 colunas só na exibição. O markdown enviado vai
sem quebra forçada, e o navegador reflui.

`--confirmar` percorre a turma um aluno de cada vez, mostrando o mesmo bloco
antes de cada publicação:

```bash
classroom devolutiva --exercicio html --aplicar --confirmar --prazo 2026-10-05
```

As respostas são `s` para publicar, `n` para pular, `e` para editar o
comentário no `$EDITOR`, `t` para publicar o atual e todos os restantes sem
perguntar de novo, e `q` para encerrar a rodada. O editor recebe apenas o
comentário; a menção e o rodapé do prazo são montados na hora do envio.

O texto salvo na edição vira o comentário da correção em `notas.csv`, porque
não existe versão publicada diferente da versão guardada: é isso que mantém o
`hash` valendo como detector de devolutiva desatualizada. O `corrigido_em` não
muda, já que a nota continua a mesma.

Cada publicação grava `devolutivas.csv` na hora, e não ao final da rodada.
Sair com `q`, interromper com `Ctrl+C` ou perder a rede deixa registrado o que
já foi para o GitLab, senão a rodada seguinte abriria a issue outra vez e o
aluno receberia a devolutiva em duplicata.

`--confirmar` exige `--aplicar` e terminal interativo. Num script, o comando
recusa com erro em vez de ficar parado esperando uma resposta que não vem.

#### Acompanhar as respostas do aluno

A issue fica aberta e o aluno responde nela, mas a resposta chega ao professor
como e-mail no meio dos outros, e o GitLab só cria item em Tarefas quando há
menção direta. `--respostas` lê as issues publicadas e monta a fila de quem
comentou e continua esperando:

```bash
classroom devolutiva --respostas                    # todas as publicadas
classroom devolutiva --respostas --exercicio html   # só de um exercício
classroom devolutiva --respostas --todas            # inclui respondidas e sem resposta
classroom devolutiva --respostas --texto            # o comentário do aluno por inteiro
```

A classificação sai da própria issue, e não de marca gravada aqui. A issue em
que ninguém comentou é `sem resposta`; aquela cujo comentário mais recente não
é do professor é `aguardando`; aquela em que o professor falou por último é
`respondida`. Comentário de sistema, como mudança de rótulo, fica fora da
conta, e comentário de terceiro conta como do aluno, que é o caso do colega de
dupla. Issue fechada some da lista: se você fechou, o assunto acabou.

A saída padrão traz só quem aguarda, do comentário mais antigo para o mais
recente, porque quem espera há mais tempo é quem precisa de resposta. Com
`--todas`, as três situações aparecem, cada uma em sua seção.

Responder ao aluno fora da issue, em aula ou por e-mail, deixa a linha em
`aguardando` para sempre. O conserto é comentar na própria issue que o assunto
foi tratado, o que ainda tem a vantagem de deixar o registro com o aluno. Não
existe "marcar como respondida" local justamente para a verdade não passar a
morar em dois lugares.

A consulta não publica nada e recusa `--aplicar`, `--confirmar` e `--refazer`.
Custa uma requisição de comentários por issue, então a consulta de rotina é a
de um exercício, logo depois de publicar a rodada.

### Planilha de notas

```bash
classroom notas
classroom notas --somente-lancadas
classroom notas --csv -o -
```

Uma coluna por exercício e a média ponderada pelos pesos. Exercício com prazo
vencido e sem nota conta zero na média, porque quem não entregou tirou zero;
exercício com prazo em aberto fica de fora até vencer. Com
`--somente-lancadas`, a média considera apenas o que já foi corrigido, que é a
leitura útil no meio do semestre. Célula vazia é exercício sem nota lançada,
que continua sendo diferente de nota zero.

Com trabalho cadastrado, a planilha ganha uma coluna de média por categoria,
`Média (exercicio)` e `Média (trabalho)`, porque as duas viram avaliações
diferentes no `diario`. `--categoria trabalho` restringe a saída a uma delas.

#### Nota consolidada para o `diario`

No `diario`, os exercícios em sala são uma avaliação só, porque é assim que o
plano de ensino dá o peso. O mesmo vale para o trabalho, cujas três partes
formam uma nota só. `--consolidar` produz o CSV que ele importa:

```bash
classroom notas --consolidar --categoria exercicio --somente-lancadas \
                -o exercicios_consolidado.csv
diario notas exercicios --de exercicios_consolidado.csv --conferir
diario notas exercicios --de exercicios_consolidado.csv --sim

classroom notas --consolidar --categoria trabalho -o trabalho_consolidado.csv
diario notas trabalho --de trabalho_consolidado.csv --conferir
```

Uma linha por aluno ativo, no formato `grr;nota;observacao`, ordenada por GRR
para o diff entre execuções continuar legível. A `observacao` registra quantos
exercícios, ou quantas partes, entraram na média e quais.

Com mais de uma categoria cadastrada, `--categoria` é obrigatória na
consolidação. Somar exercício em sala com parte de trabalho lançaria a nota
errada nas duas avaliações, e o engano só apareceria depois de lançado.

Aluno sem nenhum exercício considerado fica fora do arquivo, porque média zero
por falta de exercício vencido não é nota zero. Por isso, não usar `--ausentes
nao-entregue` na importação: o arquivo já traz a turma ativa inteira, e marcar
os ausentes como zero apagaria a distinção entre nota ausente e nota zero.
Aluno que cancelou a matrícula depois de uma consolidação anterior conserva no
`diario` a nota já lançada, que é tratada lá no fechamento.

A média sai na escala de `nota_maxima` (100 por padrão), então a avaliação
correspondente no `diario` precisa ter o mesmo `maximo`.

### Verificação automática

Opcional, e por exercício, porque nem todo enunciado é testável.

```bash
classroom exercicios editar --id html \
    --verificacao './verifica.sh' --imagem docker.io/library/node:22-alpine
classroom verificar --exercicio html
classroom verificar --exercicio html --grr GRR20259001
```

O comando roda dentro do clone de cada aluno, em contêiner (`podman`, ou
`docker` na falta dele) **sem rede**, com o repositório montado somente para
leitura, `no-new-privileges`, teto de memória, de processos e de tempo. Rodar
código de aluno é o ponto de risco desta ferramenta, e `--sem-sandbox` executa
direto na máquina apenas depois de um `sim` digitado.

A suíte informa quantos casos passaram imprimindo uma linha
`RESULTADO: 7/10`; sem ela, vale o código de saída, onde zero aprova. A saída
completa de cada execução fica em `entregas/<exercicio>/.logs/<grr>.log`, e no
`verificacoes.csv` entra só o resumo, junto do commit verificado. Resultado
apurado sobre um commit diferente do da entrega atual aparece marcado com `!`
na tela de correção.

Exercício sem suíte cadastrada fica como `sem_suite` e não sofre nada por
isso: significa que a correção é toda à mão.

### Entregas em dupla

Nas tarefas em dupla só um dos integrantes bifurca, no grupo dele, e adiciona
o colega como membro do projeto. Procurar apenas no grupo de cada aluno
marcaria o colega como quem não entregou, o que é falso e chega até ele pelo
relatório publicado.

A coleta resolve isso sozinha: percorre os forks que os alunos têm nos próprios
grupos, lê os membros de cada um e, para o aluno sem fork, procura um fork onde
ele foi adicionado. O resultado fica em `equipes.csv`.

```bash
classroom equipes
classroom equipes desconhecidos
classroom equipes vincular --exercicio html --grr GRR20259002 --dono GRR20259001
classroom equipes desvincular --exercicio html --grr GRR20259002
```

O membro do fork é ligado ao aluno pelo login, e o aluno que não conseguiu
criar a conta com o GRR não é reconhecido: a entrega em dupla dele fica sem
dono, e o relatório publicado o mostra como quem não entregou. O
`desconhecidos` varre os forks da turma e lista os logins sem correspondência,
com o palpite de quem pode ser, tirado da semelhança entre o nome da conta e
os nomes da turma:

```
EXERCÍCIO  LOGIN             NOME NO GITLAB             NO FORK DE  PALPITE
html       leticiamarobim15  Leticia Marobim de Barros  o próprio   GRR20262490  LETICIA ...
```

Palpite não é confirmação, e nada é gravado. Confira e cadastre com
`classroom alunos editar --grr ... --usuario ...`, que é o que faz a coleta
seguinte reconhecer o aluno. A coleta comum também conta quantos membros
ficaram sem correspondência, para o caso não passar despercebido.

O `vincular` cobre a dupla que trabalhou junto sem adicionar o colega ao
projeto, caso em que não há o que descobrir. Vínculo cadastrado à mão não é
apagado pela coleta e vence o que a API disser sobre o mesmo aluno, pela mesma
razão que separa `entregas.csv` de `notas.csv`.

Quem tem fork próprio é avaliado por ele, mesmo sendo membro do fork de outro:
duas entregas separadas continuam sendo duas entregas.

O que muda no resto da ferramenta quando a entrega é de dois:

- **clone**: um fork, um clone. O colega aponta para a pasta do dono em vez de
  ganhar uma cópia;
- **verificação**: a suíte roda uma vez e o resultado é gravado para cada
  integrante, então o relatório continua tendo uma linha por aluno;
- **nota**: lançar a nota de um integrante lança a dos demais, tanto na
  interface quanto em `classroom nota`. A tecla `D` na interface, e
  `--so-este` no comando, desligam isso quando a intenção for avaliar alguém à
  parte.

### Aluno com login fora da convenção

O login de cada aluno no GitLab é o GRR em minúsculas, e o grupo segue o
padrão do `config.toml`. Para as exceções, o aluno que não conseguiu criar a
conta com o GRR e usou outro nome, ou que batizou o grupo de um jeito que a
busca não acha:

```bash
classroom alunos editar --grr GRR20259001 --usuario ana.souza
classroom alunos editar --grr GRR20259001 --grupo ds122-noturno-ana \
                        --obs "GitLab recusou o cadastro com o GRR"
```

Com o login cadastrado, a coleta passa a procurar o grupo pelos dois nomes, o
do padrão com o GRR e o do padrão com o login, e a checagem de conta usa o
login. O grupo fixado com `--grupo` entra na busca depois desses dois, e é
usado quando nenhum deles existe.

Nome, e-mail e situação não se editam por aqui: vêm do SIGA e voltariam no
próximo `sync`.

### Gerar a tabela de entregas

Duas saídas do mesmo comando, para públicos diferentes.

Para o professor, com o nome dos alunos:

```bash
classroom relatorio
```

Para publicar no material da disciplina, identificada por GRR e ordenada por
GRR:

```bash
classroom relatorio --identificacao grr -o ../ds122-alexkutzke/src/entregas.md
```

A versão publicada não leva nome nenhum, sai em ordem de GRR (ordenar por nome
mostrando o GRR deixaria a posição na lista denunciando quem é quem) e fecha
com a instrução de conferir o nome do grupo e a associação do professor, que é
o que o aluno precisa fazer quando a linha dele diz `sem grupo`.

O arquivo novo em `src/` só aparece no mdBook depois de entrar no
`src/SUMMARY.md`.

`--categoria trabalho` publica só as partes do trabalho, em página separada da
dos exercícios.

## Onde ficam os dados

Um diretório `.classroom/` na pasta da turma, encontrado subindo a árvore de
diretórios a partir da pasta atual, do mesmo modo que o `git` acha o `.git`.

```
ds122_n/
├── .diario/                 # do diario, fonte do cadastro de alunos
└── .classroom/
    ├── config.toml          # turma, turno, padrão do grupo, namespace dos modelos
    ├── alunos.csv           # grr;nome;email;usuario;grupo;situacao;situacao_conta;...
    ├── exercicios.csv       # id;repo;titulo;prazo;peso;ordem;verificacao;imagem;categoria;situacao
    ├── entregas.csv         # o que o GitLab diz
    ├── notas.csv            # o que o professor decidiu
    ├── verificacoes.csv     # o que a suíte automatizada apurou
    ├── equipes.csv          # quem entregou no fork de quem
    └── devolutivas.csv      # que comentário já virou issue no fork do aluno
```

Os clones dos forks ficam fora do `.classroom/`, em
`entregas/<exercicio>/<grr>-<nome>/`, porque são volumosos e descartáveis.

Tudo é texto, editável à mão, gravado em ordem estável para o diff continuar
legível a cada execução, e escrito de forma atômica para uma interrupção não
deixar arquivo truncado numa pasta em sincronia.

As colunas dos CSV são localizadas pelo **nome no cabeçalho**, e não pela
posição, o que permite reordená-las na edição manual e mantém legíveis os
arquivos gravados por versões anteriores.

## Privacidade

O `.classroom/` contém nome, e-mail e GRR de alunos reais. O `.gitignore` deste
repositório bloqueia `.classroom/`, `entregas/` e `*.csv` para que dado de
aluno não seja versionado por acidente; as fixtures em `internal/*/testdata`
são anonimizadas.

## Desenvolvimento

```bash
go build ./...
go test ./...
go install .
```

| Pacote | Responsabilidade |
|---|---|
| `internal/turma` | modelo de domínio, regras de prazo e classificação |
| `internal/store` | descoberta do `.classroom/`, leitura e escrita dos arquivos |
| `internal/diario` | importação do cadastro mantido pela aplicação diario |
| `internal/gitlab` | acesso à API, atrás de uma interface |
| `internal/coleta` | percorre alunos e exercícios e classifica as entregas |
| `internal/repo` | clones locais dos forks, com o git do sistema |
| `internal/acoes` | as operações de estado, compartilhadas pela TUI e pelo CLI |
| `internal/tui` | interface interativa (Bubble Tea) |
| `internal/correcao` | tela de correção, usada solta e embutida na TUI |
| `internal/verificacao` | execução da suíte automatizada em contêiner |
| `internal/relatorio` | saídas de terminal |
| `internal/export` | tabela de entregas em markdown e planilha de notas |
| `internal/cli` | árvore de comandos (Cobra) |

Nenhum teste toca o gitlab.com: a camada de API fica atrás da interface
`gitlab.Cliente`, dublada nos testes. Os testes de clone usam repositórios
locais criados na hora, e os de verificação rodam sem contêiner, para não
depender de imagem baixada.
