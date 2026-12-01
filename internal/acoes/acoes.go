// Package acoes reúne as operações que mexem no estado da turma: sincronizar
// o cadastro, coletar as entregas, clonar os forks, verificar e corrigir.
//
// Existe para que a interface de terminal e a linha de comando executem o
// mesmo código. Cada função aplica o resultado na turma e devolve um resumo do
// que aconteceu; gravar fica com quem chamou, que é o que torna o --dry-run
// trivial.
package acoes

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/alexkutzke/gitlab-classroom/internal/coleta"
	"github.com/alexkutzke/gitlab-classroom/internal/correcao"
	"github.com/alexkutzke/gitlab-classroom/internal/diario"
	"github.com/alexkutzke/gitlab-classroom/internal/export"
	gl "github.com/alexkutzke/gitlab-classroom/internal/gitlab"
	"github.com/alexkutzke/gitlab-classroom/internal/repo"
	"github.com/alexkutzke/gitlab-classroom/internal/turma"
	"github.com/alexkutzke/gitlab-classroom/internal/verificacao"
)

// Progresso descreve o andamento de uma operação longa.
type Progresso struct {
	Feito int
	Total int
	// Rotulo é o item corrente, para a barra de progresso ter o que mostrar.
	Rotulo string
}

// AvisoProgresso recebe o andamento. Pode ser nil.
type AvisoProgresso func(Progresso)

func (p AvisoProgresso) avisar(feito, total int, rotulo string) {
	if p != nil {
		p(Progresso{Feito: feito, Total: total, Rotulo: rotulo})
	}
}

// --- exercícios ---

// EscolherExercicios resolve os ids informados, ou devolve todos os ativos.
func EscolherExercicios(t *turma.Turma, ids []string) ([]turma.Exercicio, error) {
	if len(ids) == 0 {
		es := t.ExerciciosAtivos()
		if len(es) == 0 {
			return nil, fmt.Errorf("nenhum exercício cadastrado: use `classroom exercicios add`")
		}
		return es, nil
	}
	var out []turma.Exercicio
	for _, id := range ids {
		e, ok := t.Exercicio(id)
		if !ok {
			return nil, ErroExercicio(t, id)
		}
		out = append(out, *e)
	}
	return out, nil
}

// ErroExercicio explica por que o identificador não resolveu.
//
// O nome do repositório costuma servir de apelido, mas o trabalho é entregue
// em partes dentro de um repositório só. Nesse caso a mensagem lista as
// partes, em vez de mandar procurar um exercício que existe.
func ErroExercicio(t *turma.Turma, id string) error {
	if partes := t.ExerciciosDoRepo(id); len(partes) > 1 {
		var ids []string
		for _, p := range partes {
			ids = append(ids, p.ID)
		}
		return fmt.Errorf("%s tem %d partes: informe uma delas (%s)",
			id, len(partes), strings.Join(ids, ", "))
	}
	return fmt.Errorf("exercício %q não encontrado", id)
}

// --- entregas em dupla ---

// DonoDaEntrega devolve o aluno cujo clone serve a este aluno no exercício.
//
// Na entrega em dupla há um fork só, então há um clone só: o do dono. O
// colega aponta para a mesma pasta em vez de ganhar uma cópia.
func DonoDaEntrega(t *turma.Turma, exercicio string, a turma.Aluno) turma.Aluno {
	grr := t.Dono(exercicio, a.GRR)
	if grr == a.GRR {
		return a
	}
	if dono, ok := t.AlunoPorGRR(grr); ok {
		return *dono
	}
	return a
}

// DirDaEntrega é a pasta do clone que atende este aluno no exercício.
func DirDaEntrega(t *turma.Turma, pastaTurma, exercicio string, a turma.Aluno) string {
	return repo.Caminho(pastaTurma, t.Config.PastaEntregas, exercicio,
		DonoDaEntrega(t, exercicio, a))
}

// NomesDaEquipe devolve os nomes dos integrantes de uma entrega, menos o
// aluno informado em exceto.
func NomesDaEquipe(t *turma.Turma, equipe []string, exceto string) []string {
	var out []string
	for _, grr := range equipe {
		if grr == exceto {
			continue
		}
		if a, ok := t.AlunoPorGRR(grr); ok {
			out = append(out, a.Nome)
			continue
		}
		out = append(out, grr)
	}
	return out
}

// --- cadastro ---

// OpcoesSync controla a atualização do cadastro.
type OpcoesSync struct {
	// PastaDiario é relativa à pasta da turma; vazia usa a da configuração.
	PastaDiario string
	SemDiario   bool
	SemGitLab   bool
}

// ResumoSync conta o que a sincronização mudou.
type ResumoSync struct {
	Importacao diario.Resultado
	// SemCadastro traz o aviso quando não há .diario/ para importar.
	SemCadastro string
	Alunos      []turma.Aluno
	Contas      map[turma.SituacaoConta]int
}

// Sincronizar reimporta o cadastro do diario e reconcilia as contas com o
// GitLab.
func Sincronizar(ctx context.Context, t *turma.Turma, pastaTurma string, cli gl.Cliente, o OpcoesSync, prog AvisoProgresso) (ResumoSync, error) {
	var res ResumoSync

	if !o.SemDiario {
		pasta := o.PastaDiario
		if pasta == "" {
			pasta = t.Config.PastaDiario
		}
		alunos, err := diario.Ler(filepath.Join(pastaTurma, pasta))
		switch e := err.(type) {
		case nil:
			res.Importacao = diario.Importar(t, alunos)
		case *diario.ErrSemCadastro:
			res.SemCadastro = e.Error()
		default:
			return res, err
		}
	}

	if o.SemGitLab {
		return res, nil
	}
	if cli == nil {
		return res, fmt.Errorf("sem conexão com o GitLab")
	}
	cli.Renovar()

	ativos := t.Ativos()
	col := &coleta.Coletor{
		Cliente: cli,
		Config:  t.Config,
		Progresso: func(feito, total int, rotulo string) {
			prog.avisar(feito, total, rotulo)
		},
	}
	atualizados, err := col.Reconciliar(ctx, ativos)
	if err != nil {
		return res, err
	}
	AplicarAlunos(t, atualizados)

	res.Alunos = atualizados
	res.Contas = map[turma.SituacaoConta]int{}
	for _, a := range atualizados {
		res.Contas[a.SituacaoConta]++
	}
	return res, nil
}

// AplicarAlunos leva de volta ao cadastro o que a reconciliação apurou.
//
// Nome, e-mail e situação não entram: vêm do SIGA e seriam sobrescritos por
// uma cópia velha.
func AplicarAlunos(t *turma.Turma, atualizados []turma.Aluno) {
	for _, a := range atualizados {
		if p, ok := t.AlunoPorGRR(a.GRR); ok {
			p.Grupo, p.SituacaoConta, p.VerificadoEm = a.Grupo, a.SituacaoConta, a.VerificadoEm
			if a.Usuario != "" {
				p.Usuario = a.Usuario
			}
		}
	}
}

// --- coleta ---

// ResumoColeta descreve o que a coleta encontrou.
type ResumoColeta struct {
	// Situacoes conta as entregas por situação, em cada exercício.
	Situacoes map[string]map[turma.SituacaoEntrega]int
	// Compartilhadas conta as entregas em dupla por exercício.
	Compartilhadas map[string]int
	// Desconhecidos são os membros de fork que não casam com aluno nenhum.
	// Cada um é uma entrega em dupla que ficou sem dono.
	Desconhecidos []coleta.MembroDesconhecido
	// Falhas são as consultas que não responderam. Elas não são veredito
	// sobre aluno nenhum.
	Falhas coleta.Falhas
	// Preservadas conta as linhas mantidas como estavam porque a consulta que
	// as apuraria falhou.
	Preservadas int
	// Regressoes são as pioras em relação ao que já estava gravado. Quase toda
	// regressão vira e-mail de aluno, e o professor precisa saber dela antes de
	// publicar a tabela.
	Regressoes []Regressao
}

// Regressao é a entrega que piorou entre uma coleta e a seguinte.
type Regressao struct {
	Exercicio string
	GRR       string
	Nome      string
	De        turma.SituacaoEntrega
	Para      turma.SituacaoEntrega
	// PerdeuDupla marca o aluno que entregava no fork de um colega e deixou de
	// aparecer como membro dele.
	PerdeuDupla bool
}

// Descricao resume a regressão em uma linha, para o terminal e para a tela de
// tarefas.
func (r Regressao) Descricao() string {
	quem := r.Nome
	if quem == "" {
		quem = r.GRR
	}
	if r.De == r.Para && r.PerdeuDupla {
		return fmt.Sprintf("%s: %s deixou de constar na entrega em dupla", r.Exercicio, quem)
	}
	txt := fmt.Sprintf("%s: %s passou de %s para %s",
		r.Exercicio, quem, r.De.Rotulo(), r.Para.Rotulo())
	if r.PerdeuDupla {
		txt += ", e saiu da entrega em dupla"
	}
	return txt
}

// estadoAnterior fotografa entregas e vínculos antes da regravação, por
// exercício e por GRR. É com ele que a coleta preserva o que não conseguiu
// apurar e descobre o que piorou.
type estadoAnterior struct {
	entregas map[string]map[string]turma.Entrega
	vinculos map[string]map[string]turma.Vinculo
}

func fotografar(t *turma.Turma, exercicios []turma.Exercicio) estadoAnterior {
	ant := estadoAnterior{
		entregas: map[string]map[string]turma.Entrega{},
		vinculos: map[string]map[string]turma.Vinculo{},
	}
	for _, e := range exercicios {
		entregas := map[string]turma.Entrega{}
		for _, en := range t.EntregasDoExercicio(e.ID) {
			entregas[en.GRR] = en
		}
		ant.entregas[e.ID] = entregas
		ant.vinculos[e.ID] = t.VinculosDoExercicio(e.ID)
	}
	return ant
}

// afetados lista, por exercício, os alunos cuja apuração desta rodada saiu de
// uma consulta que não respondeu.
//
// Não basta marcar o dono do fork que não pôde ser lido: quem entregava dentro
// dele aparece como sem_fork justamente por causa da falha, e é essa a linha
// que o relatório publicado mostra errada.
func afetados(ant estadoAnterior, exercicios []turma.Exercicio, f coleta.Falhas) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	marcar := func(exercicio, grr string) {
		if out[exercicio] == nil {
			out[exercicio] = map[string]bool{}
		}
		out[exercicio][grr] = true
	}
	// Quem apontava para este dono no exercício também fica sem apuração.
	comDono := func(exercicio, dono string) {
		for grr, v := range ant.vinculos[exercicio] {
			if v.Dono == dono {
				marcar(exercicio, grr)
			}
		}
	}

	for _, fe := range f.Equipes {
		marcar(fe.Exercicio, fe.DonoGRR)
		comDono(fe.Exercicio, fe.DonoGRR)
	}
	// A resolução de grupo é por aluno, e não por exercício: quando ela falha,
	// o fork dele não é varrido em exercício nenhum.
	for _, fa := range f.Alunos {
		for _, e := range exercicios {
			marcar(e.ID, fa.GRR)
			comDono(e.ID, fa.GRR)
		}
	}
	return out
}

// Coletar percorre o GitLab e aplica na turma as entregas e os vínculos de
// equipe de cada exercício informado.
func Coletar(ctx context.Context, t *turma.Turma, cli gl.Cliente, exercicios []turma.Exercicio, prog AvisoProgresso) (ResumoColeta, error) {
	res := ResumoColeta{
		Situacoes:      map[string]map[turma.SituacaoEntrega]int{},
		Compartilhadas: map[string]int{},
	}
	if cli == nil {
		return res, fmt.Errorf("sem conexão com o GitLab")
	}
	// O cliente pode vir de uma operação anterior, com as listagens do GitLab
	// memorizadas. Descartar aqui é o que faz a coleta enxergar o grupo ou o
	// commit que apareceu desde a última.
	cli.Renovar()

	alunos := t.Ativos()
	if len(alunos) == 0 {
		return res, fmt.Errorf("nenhum aluno ativo: rode `classroom sync` para importar o cadastro")
	}

	col := &coleta.Coletor{
		Cliente: cli,
		Config:  t.Config,
		Progresso: func(feito, total int, rotulo string) {
			prog.avisar(feito, total, rotulo)
		},
	}
	saida, err := col.Coletar(ctx, alunos, exercicios)
	if err != nil {
		return res, err
	}

	// A foto do estado anterior é tirada antes de qualquer regravação. Ela
	// serve a duas coisas: repor o que a coleta não conseguiu apurar, e dizer
	// o que piorou nesta rodada.
	ant := fotografar(t, exercicios)
	semApuracao := afetados(ant, exercicios, saida.Falhas)

	AplicarAlunos(t, saida.Alunos)
	for _, e := range exercicios {
		var entregas []turma.Entrega
		for _, en := range saida.Entregas {
			if en.Exercicio != e.ID {
				continue
			}
			if anterior, ok := preservar(ant, semApuracao, en); ok {
				entregas = append(entregas, anterior)
				res.Preservadas++
				continue
			}
			entregas = append(entregas, en)
		}
		t.SubstituirEntregas(e.ID, entregas)

		vinculos := vinculosDoExercicio(saida.Vinculos, e.ID)
		vinculos = reporVinculos(vinculos, ant, semApuracao, e.ID)
		t.SubstituirVinculosDescobertos(e.ID, vinculos)

		contagem := map[turma.SituacaoEntrega]int{}
		for _, en := range entregas {
			contagem[en.Situacao]++
		}
		res.Situacoes[e.ID] = contagem
		res.Compartilhadas[e.ID] = len(t.VinculosDoExercicio(e.ID))
	}
	res.Desconhecidos = saida.Desconhecidos
	res.Falhas = saida.Falhas
	res.Regressoes = regressoes(t, ant, exercicios)
	return res, nil
}

// preservar decide se a linha apurada agora cede lugar à da rodada anterior.
//
// Só cede a que ficou pior por causa de uma consulta que falhou. Piora de
// verdade continua entrando, e resultado igual ou melhor também: o aluno que
// aparece como membro do fork do colega nesta rodada não pode ser escondido
// pelo sem_fork de antes.
func preservar(ant estadoAnterior, semApuracao map[string]map[string]bool, nova turma.Entrega) (turma.Entrega, bool) {
	if !semApuracao[nova.Exercicio][nova.GRR] {
		return turma.Entrega{}, false
	}
	anterior, ok := ant.entregas[nova.Exercicio][nova.GRR]
	if !ok {
		// Sem registro anterior não há o que preservar, e deixar a linha de
		// fora esconderia o aluno do relatório.
		return turma.Entrega{}, false
	}
	if !nova.Situacao.PiorQue(anterior.Situacao) {
		return turma.Entrega{}, false
	}
	return anterior, true
}

func vinculosDoExercicio(todos []turma.Vinculo, exercicio string) []turma.Vinculo {
	var out []turma.Vinculo
	for _, v := range todos {
		if v.Exercicio == exercicio {
			out = append(out, v)
		}
	}
	return out
}

// reporVinculos devolve os vínculos descobertos desta rodada mais os da
// anterior que a coleta não teve como confirmar.
//
// Vínculo e entrega andam juntos: a entrega preservada aponta para o fork do
// dono, e sem o vínculo o clone e a nota iriam para o lugar errado.
func reporVinculos(novos []turma.Vinculo, ant estadoAnterior, semApuracao map[string]map[string]bool, exercicio string) []turma.Vinculo {
	temNovo := map[string]bool{}
	for _, v := range novos {
		temNovo[v.GRR] = true
	}
	for grr := range semApuracao[exercicio] {
		if temNovo[grr] {
			continue
		}
		v, ok := ant.vinculos[exercicio][grr]
		if !ok || v.Origem != turma.VinculoDescoberto {
			continue
		}
		novos = append(novos, v)
	}
	return novos
}

// regressoes compara o que ficou gravado com a foto anterior e lista as
// pioras, em ordem estável.
//
// Coleta inicial não gera regressão: sem entrega anterior não há com o que
// comparar.
func regressoes(t *turma.Turma, ant estadoAnterior, exercicios []turma.Exercicio) []Regressao {
	var out []Regressao
	for _, e := range exercicios {
		vinculos := t.VinculosDoExercicio(e.ID)
		for _, nova := range t.EntregasDoExercicio(e.ID) {
			anterior, ok := ant.entregas[e.ID][nova.GRR]
			if !ok {
				continue
			}
			_, tinhaDupla := ant.vinculos[e.ID][nova.GRR]
			_, temDupla := vinculos[nova.GRR]
			perdeu := tinhaDupla && !temDupla
			if !perdeu && !nova.Situacao.PiorQue(anterior.Situacao) {
				continue
			}
			r := Regressao{
				Exercicio: e.ID, GRR: nova.GRR,
				De: anterior.Situacao, Para: nova.Situacao, PerdeuDupla: perdeu,
			}
			if a, ok := t.AlunoPorGRR(nova.GRR); ok {
				r.Nome = a.Nome
			}
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Exercicio != out[j].Exercicio {
			return out[i].Exercicio < out[j].Exercicio
		}
		return out[i].GRR < out[j].GRR
	})
	return out
}

// MembrosDesconhecidos lista quem foi adicionado aos forks da turma sem casar
// com nenhum aluno do cadastro, com a sugestão de quem pode ser.
func MembrosDesconhecidos(ctx context.Context, t *turma.Turma, cli gl.Cliente, exercicios []turma.Exercicio, prog AvisoProgresso) ([]MembroNaoReconhecido, error) {
	if cli == nil {
		return nil, fmt.Errorf("sem conexão com o GitLab")
	}
	cli.Renovar()

	alunos := t.Ativos()
	if len(alunos) == 0 {
		return nil, fmt.Errorf("nenhum aluno ativo: rode `classroom sync` para importar o cadastro")
	}
	col := &coleta.Coletor{
		Cliente: cli,
		Config:  t.Config,
		Progresso: func(feito, total int, rotulo string) {
			prog.avisar(feito, total, rotulo)
		},
	}
	achados, err := col.MembrosDesconhecidos(ctx, alunos, exercicios)
	if err != nil {
		return nil, err
	}
	return ComSugestao(t, achados), nil
}

// MembroNaoReconhecido junta o membro achado no GitLab com o palpite de quem
// ele é no cadastro.
type MembroNaoReconhecido struct {
	coleta.MembroDesconhecido
	// Sugestao é o aluno de nome parecido, quando há um só. Vazio quando o
	// palpite seria chute.
	Sugestao    turma.Aluno
	TemSugestao bool
}

// ComSugestao acrescenta a cada membro o aluno de nome parecido.
func ComSugestao(t *turma.Turma, achados []coleta.MembroDesconhecido) []MembroNaoReconhecido {
	ativos := t.Ativos()
	out := make([]MembroNaoReconhecido, 0, len(achados))
	for _, m := range achados {
		item := MembroNaoReconhecido{MembroDesconhecido: m}
		if a, ok := turma.Sugerir(ativos, m.Nome, m.Usuario); ok {
			item.Sugestao, item.TemSugestao = a, true
		}
		out = append(out, item)
	}
	return out
}

// --- clone ---

// OpcoesClone controla o que baixar.
type OpcoesClone struct {
	// SoEntregues ignora quem não entregou no prazo.
	SoEntregues bool
}

// ResumoClone conta o que aconteceu com os clones.
type ResumoClone struct {
	Novos       int
	Atualizados int
	Falhas      []repo.Resultado
	// Base é a pasta onde os clones do primeiro exercício ficaram.
	Base string
}

// Clonar baixa, ou atualiza, o fork de cada entrega e posiciona o clone no
// commit avaliado.
func Clonar(ctx context.Context, t *turma.Turma, pastaTurma string, exercicios []turma.Exercicio, o OpcoesClone, prog AvisoProgresso) (ResumoClone, error) {
	var res ResumoClone

	alvos := AlvosDeClone(t, pastaTurma, exercicios, o)
	if len(alvos) == 0 {
		return res, fmt.Errorf("nenhum fork a clonar: rode `classroom coletar` antes")
	}

	saida := repo.Sincronizar(ctx, alvos, t.Config.Host, t.Config.Paralelismo,
		func(feito, total int, a repo.Alvo) {
			prog.avisar(feito, total, a.Nome)
		})

	for _, r := range saida {
		switch {
		case r.Erro != nil:
			res.Falhas = append(res.Falhas, r)
		case r.Novo:
			res.Novos++
		default:
			res.Atualizados++
		}
	}
	if len(exercicios) > 0 {
		res.Base = repo.Base(pastaTurma, t.Config.PastaEntregas, exercicios[0].ID)
	}
	return res, nil
}

// AlvosDeClone monta a lista de repositórios a baixar, um por entrega.
//
// A entrega em dupla tem um fork só: clonar duas vezes na mesma pasta daria
// conflito, então o integrante que não é dono não gera alvo.
func AlvosDeClone(t *turma.Turma, pastaTurma string, exercicios []turma.Exercicio, o OpcoesClone) []repo.Alvo {
	var alvos []repo.Alvo
	vistos := map[string]bool{}

	for _, e := range exercicios {
		entregas := t.EntregasDoExercicio(e.ID)
		for _, a := range t.Ativos() {
			en, ok := entregas[a.GRR]
			if !ok || en.Projeto == "" || !strings.Contains(en.Projeto, "/") {
				continue // sem fork não há o que clonar
			}
			if o.SoEntregues && en.Situacao != turma.Entregue {
				continue
			}
			dono := DonoDaEntrega(t, e.ID, a)
			dir := repo.Caminho(pastaTurma, t.Config.PastaEntregas, e.ID, dono)
			if vistos[dir] {
				continue
			}
			vistos[dir] = true
			alvos = append(alvos, repo.Alvo{
				Exercicio: e.ID, GRR: dono.GRR, Nome: dono.Nome,
				Projeto: en.Projeto, Commit: en.Commit, Dir: dir,
			})
		}
	}
	return alvos
}

// --- verificação ---

// OpcoesVerificacao controla a execução da suíte.
type OpcoesVerificacao struct {
	// GRR restringe a um aluno só; vazio verifica a turma.
	GRR         string
	Imagem      string
	Runtime     string
	TempoLimite time.Duration
	SemSandbox  bool
	Escrita     bool
}

// ResumoVerificacao conta os vereditos, já por aluno.
type ResumoVerificacao struct {
	Contagem  map[turma.SituacaoVerificacao]int
	Problemas []turma.Verificacao
	PastaLogs string
}

// Verificar roda a suíte do exercício sobre os clones e aplica o resultado na
// turma.
//
// Roda uma vez por fork: a entrega em dupla tem um repositório só, e o
// veredito é gravado para cada integrante, de modo que o relatório continua
// tendo uma linha por aluno.
func Verificar(ctx context.Context, t *turma.Turma, pastaTurma string, e turma.Exercicio, o OpcoesVerificacao, prog AvisoProgresso) (ResumoVerificacao, error) {
	res := ResumoVerificacao{Contagem: map[turma.SituacaoVerificacao]int{}}
	if !e.TemSuite() {
		return res, fmt.Errorf(
			"exercício %s não tem suíte; cadastre com `classroom exercicios editar --id %s --verificacao <comando>`",
			e.ID, e.ID)
	}

	entregas := t.EntregasDoExercicio(e.ID)
	var alvos []verificacao.Alvo
	porDono := map[string][]string{}
	for _, a := range t.Ativos() {
		if o.GRR != "" && !strings.EqualFold(a.GRR, o.GRR) {
			continue
		}
		dono := DonoDaEntrega(t, e.ID, a)
		if _, visto := porDono[dono.GRR]; !visto {
			alvos = append(alvos, verificacao.Alvo{
				GRR:    dono.GRR,
				Nome:   dono.Nome,
				Dir:    repo.Caminho(pastaTurma, t.Config.PastaEntregas, e.ID, dono),
				Commit: entregas[dono.GRR].Commit,
			})
		}
		porDono[dono.GRR] = append(porDono[dono.GRR], a.GRR)
	}
	if len(alvos) == 0 {
		return res, fmt.Errorf("nenhum aluno a verificar")
	}

	opts := verificacao.Opcoes{
		Exercicio:   e,
		Imagem:      o.Imagem,
		Runtime:     o.Runtime,
		TempoLimite: o.TempoLimite,
		SemSandbox:  o.SemSandbox,
		Escrita:     o.Escrita,
		PastaLogs:   filepath.Join(repo.Base(pastaTurma, t.Config.PastaEntregas, e.ID), ".logs"),
	}
	if opts.TempoLimite <= 0 {
		opts.TempoLimite = time.Duration(t.Config.TempoLimiteVerificacao) * time.Second
	}
	if opts.Imagem == "" && e.Imagem == "" {
		opts.Imagem = t.Config.ImagemVerificacao
	}
	res.PastaLogs = opts.PastaLogs

	saida, err := verificacao.Executar(ctx, alvos, opts, t.Config.Paralelismo,
		func(feito, total int, a verificacao.Alvo) {
			prog.avisar(feito, total, a.Nome)
		})
	if err != nil {
		return res, err
	}

	for _, v := range saida {
		if v.Situacao == turma.Reprovado || v.Situacao == turma.ErroVerificacao {
			res.Problemas = append(res.Problemas, v)
		}
		for _, integrante := range porDono[v.GRR] {
			res.Contagem[v.Situacao]++
			copia := v
			copia.GRR = integrante
			t.RegistrarVerificacao(copia)
		}
	}
	return res, nil
}

// --- correção ---

// FiltroCorrecao restringe quem entra na tela de correção.
type FiltroCorrecao struct {
	SoEntregues bool
	SemNota     bool
}

// ItensDeCorrecao monta a lista da tela de correção de um exercício.
func ItensDeCorrecao(t *turma.Turma, pastaTurma string, e turma.Exercicio, f FiltroCorrecao) []correcao.Item {
	entregas := t.EntregasDoExercicio(e.ID)
	verificacoes := t.VerificacoesDoExercicio(e.ID)

	var itens []correcao.Item
	for _, a := range t.Ativos() {
		en := entregas[a.GRR]
		if f.SoEntregues && en.Situacao != turma.Entregue {
			continue
		}
		item := correcao.Item{
			Aluno:       a,
			Entrega:     en,
			Verificacao: verificacoes[a.GRR],
			Dir:         DirDaEntrega(t, pastaTurma, e.ID, a),
		}
		if n, ok := t.Nota(e.ID, a.GRR); ok {
			if f.SemNota {
				continue
			}
			item.Preencher(*n)
		}
		if equipe := t.Equipe(e.ID, a.GRR); len(equipe) > 1 {
			item.Equipe = NomesDaEquipe(t, equipe, a.GRR)
		}
		if d, ok := DevolutivaDaEntrega(t, e.ID, a.GRR); ok {
			item.Devolutiva = &d
		}
		itens = append(itens, item)
	}
	return itens
}

// AplicarCorrecao grava na turma o que a tela de correção devolveu.
func AplicarCorrecao(t *turma.Turma, exercicio string, r correcao.Resultado) (lancadas, apagadas int) {
	for _, n := range r.Notas {
		t.RegistrarNota(n)
	}
	for _, grr := range r.Removidas {
		if t.RemoverNota(exercicio, grr) {
			apagadas++
		}
	}
	return len(r.Notas), apagadas
}

// LancarNota grava a nota de um aluno e, por padrão, dos demais integrantes
// da mesma entrega.
//
// A entrega em dupla é um trabalho só, e duas notas diferentes para ela seriam
// acidente quase sempre.
func LancarNota(t *turma.Turma, exercicio, grr string, valor float64, comentario string, comentarioMudou, soEste bool) []string {
	alvos := []string{turma.NormalizarGRR(grr)}
	if !soEste {
		alvos = t.Equipe(exercicio, grr)
	}
	agora := time.Now()
	for _, alvo := range alvos {
		n := turma.Nota{Exercicio: exercicio, GRR: alvo, Valor: valor, Comentario: comentario}
		if anterior, ok := t.Nota(exercicio, alvo); ok && !comentarioMudou {
			n.Comentario = anterior.Comentario
		}
		n.CorrigidoEm = agora
		t.RegistrarNota(n)
	}
	return alvos
}

// ApagarNota remove a nota de um aluno e, por padrão, a dos demais
// integrantes da mesma entrega.
func ApagarNota(t *turma.Turma, exercicio, grr string, soEste bool) int {
	alvos := []string{turma.NormalizarGRR(grr)}
	if !soEste {
		alvos = t.Equipe(exercicio, grr)
	}
	apagadas := 0
	for _, alvo := range alvos {
		if t.RemoverNota(exercicio, alvo) {
			apagadas++
		}
	}
	return apagadas
}

// --- exportações ---

// Exportar grava o relatório de entregas em markdown e a planilha de notas na
// pasta da turma, com os nomes padrão. Devolve os dois caminhos.
//
// O relatório sai identificado por GRR, que é a versão publicável no material
// da disciplina.
func Exportar(t *turma.Turma, pastaTurma string) (markdown, planilha string, err error) {
	markdown = filepath.Join(pastaTurma, nomeBase(t.Config)+"_entregas.md")
	var buf bytes.Buffer
	if err := export.Markdown(&buf, t, export.Opcoes{Identificacao: export.PorGRR}); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(markdown, buf.Bytes(), 0o644); err != nil {
		return "", "", err
	}

	planilha = filepath.Join(pastaTurma, nomeBase(t.Config)+"_notas_exercicios.xlsx")
	if err := export.NotasXLSX(planilha, t, OpcoesNotas(t)); err != nil {
		return "", "", err
	}
	return markdown, planilha, nil
}

// OpcoesNotas monta as opções padrão da planilha de notas.
func OpcoesNotas(t *turma.Turma) export.OpcoesNotas {
	return export.OpcoesNotas{Hoje: turma.Hoje()}
}

func nomeBase(c turma.Config) string {
	partes := []string{c.Codigo}
	if c.Turma != "" {
		partes = append(partes, c.Turma)
	}
	return strings.Join(partes, "_")
}
