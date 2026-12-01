// Package coleta percorre o GitLab e classifica a situação de cada aluno em
// cada exercício.
package coleta

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	gl "github.com/alexkutzke/gitlab-classroom/internal/gitlab"
	"github.com/alexkutzke/gitlab-classroom/internal/turma"
)

// Coletor executa a coleta contra um cliente do GitLab.
type Coletor struct {
	Cliente gl.Cliente
	Config  turma.Config
	// Progresso é chamado a cada item concluído, de qualquer goroutine. O
	// rótulo diz em que fase a coleta está, porque as três levam tempo e o
	// silêncio de uma delas parece travamento.
	Progresso func(feito, total int, rotulo string)
}

// Resultado é o que a coleta apurou.
type Resultado struct {
	Entregas []turma.Entrega
	// Alunos traz o cadastro com grupo e situação da conta atualizados: a
	// coleta descobre isso de graça, e gravar poupa um sync depois.
	Alunos []turma.Aluno
	// Vinculos são as entregas compartilhadas descobertas no GitLab, uma
	// linha por integrante que não é dono do fork.
	Vinculos []turma.Vinculo
	// Desconhecidos são os membros de fork que não casam com nenhum aluno.
	Desconhecidos []MembroDesconhecido
	// Falhas são as consultas que não chegaram a responder. Elas não são
	// veredito sobre aluno nenhum, e quem grava precisa saber disso para não
	// apagar o que já estava apurado.
	Falhas Falhas
}

// Falhas reúne as consultas que a coleta não conseguiu fazer, separadas por
// fase, porque o alcance do estrago é diferente em cada uma.
type Falhas struct {
	Alunos  []FalhaAluno
	Equipes []FalhaEquipe
}

// Vazio informa se a coleta correu inteira.
func (f Falhas) Vazio() bool { return len(f.Alunos) == 0 && len(f.Equipes) == 0 }

// Total conta as consultas perdidas nas duas fases.
func (f Falhas) Total() int { return len(f.Alunos) + len(f.Equipes) }

// FalhaAluno é a resolução de grupo que terminou sem resposta por erro de
// consulta, e não por o grupo não existir.
//
// Sem essa distinção, um 429 na listagem vira grupo_invisivel, o grupo some do
// cadastro e na coleta seguinte o fork do aluno deixa de ser varrido, o que
// derruba também a dupla de quem entregou dentro dele.
type FalhaAluno struct {
	GRR   string
	Nome  string
	Grupo string // o que estava gravado no cadastro, e foi preservado
	Erro  string
}

// FalhaEquipe é o fork cuja lista de membros não pôde ser lida.
//
// É a falha que faz a entrega em dupla sumir: sem os membros, o colega que não
// é dono do fork passa a sem_fork, e a gravação apaga o vínculo.
type FalhaEquipe struct {
	Exercicio string
	DonoGRR   string
	DonoNome  string
	Grupo     string
	// Projeto fica vazio quando a falha foi antes de achar o fork, na
	// listagem dos projetos do grupo.
	Projeto string
	Erro    string
}

// MembroDesconhecido é alguém adicionado ao fork de um aluno cujo login não
// corresponde a nenhum cadastro da turma.
//
// Costuma ser o colega de dupla que não conseguiu criar a conta com o GRR e
// usou outro login. Enquanto o login não for cadastrado, a entrega em dupla
// não é atribuída a ele, e o relatório publicado o mostra como quem não
// entregou.
type MembroDesconhecido struct {
	Exercicio string
	Usuario   string
	Nome      string
	Projeto   string
	// DonoGRR e DonoNome identificam o aluno em cujo fork o membro está.
	DonoGRR  string
	DonoNome string
}

// Reconciliar resolve o grupo e a situação da conta de cada aluno, sem olhar
// exercício nenhum. É o que o comando sync usa.
func (c *Coletor) Reconciliar(ctx context.Context, alunos []turma.Aluno) ([]turma.Aluno, error) {
	out, _ := c.resolverGrupos(ctx, alunos, "")
	return out, ctx.Err()
}

// Coletar apura as entregas dos alunos nos exercícios informados.
//
// São três fases: resolver o grupo de cada aluno, descobrir os forks
// compartilhados por mais de um aluno, e classificar cada entrega. A do meio
// existe porque a entrega em dupla mora no grupo de um só dos integrantes, e
// só a lista de membros do fork revela o outro.
func (c *Coletor) Coletar(ctx context.Context, alunos []turma.Aluno, exercicios []turma.Exercicio) (Resultado, error) {
	atualizados, falhasDeAluno := c.resolverGrupos(ctx, alunos, "grupos")
	if err := ctx.Err(); err != nil {
		return Resultado{}, err
	}
	equipes, desconhecidos, falhasDeEquipe := c.descobrirEquipes(ctx, atualizados, exercicios)
	if err := ctx.Err(); err != nil {
		return Resultado{}, err
	}

	entregas, vinculos := c.coletarTodos(ctx, atualizados, exercicios, equipes)
	if err := ctx.Err(); err != nil {
		// Coleta interrompida deixaria fora quem não foi visitado, e aplicar
		// isso apagaria a entrega deles. Melhor não devolver nada.
		return Resultado{}, err
	}
	return Resultado{
		Entregas: entregas, Alunos: atualizados,
		Vinculos: vinculos, Desconhecidos: desconhecidos,
		Falhas: Falhas{Alunos: falhasDeAluno, Equipes: falhasDeEquipe},
	}, nil
}

// --- fase 1: grupos ---

// resolverGrupos descobre o grupo e a situação da conta de cada aluno, em
// paralelo.
// A consulta que falha não rebaixa ninguém: o aluno fica com o grupo e a
// situação que já estavam no cadastro, e a falha é devolvida para quem grava
// saber que aquela linha não foi apurada nesta rodada.
func (c *Coletor) resolverGrupos(ctx context.Context, alunos []turma.Aluno, fase string) ([]turma.Aluno, []FalhaAluno) {
	out := make([]turma.Aluno, len(alunos))
	copy(out, alunos)
	// Uma posição por aluno, preenchida pelo próprio trabalhador, para a lista
	// final sair na ordem do cadastro e não na de quem terminou primeiro.
	falhas := make([]*FalhaAluno, len(out))

	c.emParalelo(ctx, len(out), func(i int) {
		a := out[i]
		grupo, sit, err := c.resolverGrupo(a)
		if err != nil {
			falhas[i] = &FalhaAluno{
				GRR: a.GRR, Nome: a.Nome, Grupo: a.Grupo, Erro: err.Error(),
			}
			return // preserva o que o cadastro já dizia, VerificadoEm incluído
		}
		a.Grupo, a.SituacaoConta, a.VerificadoEm = grupo, sit, time.Now()
		out[i] = a
	}, func(feito, total, i int) {
		c.avisar(feito, total, fase, out[i].Nome)
	})

	var lista []FalhaAluno
	for _, f := range falhas {
		if f != nil {
			lista = append(lista, *f)
		}
	}
	return out, lista
}

// avisar monta o rótulo do progresso, com a fase na frente quando há mais de
// uma.
func (c *Coletor) avisar(feito, total int, fase, item string) {
	if c.Progresso == nil {
		return
	}
	rotulo := item
	if fase != "" {
		rotulo = fase + ": " + item
	}
	c.Progresso(feito, total, rotulo)
}

// resolverGrupo procura o grupo do aluno e classifica o que foi encontrado.
//
// A ordem das tentativas é: o nome do padrão com o GRR, o nome do padrão com
// o usuário cadastrado (que difere do GRR quando o aluno não conseguiu criar
// a conta com ele), o grupo já gravado, e por último a lista de grupos do
// professor, que é onde aparece quem batizou o grupo de outro jeito.
//
// O nome esperado vem antes do gravado por causa do aluno que erra o nome,
// descobre o erro e cria um grupo novo em vez de mudar a URL do primeiro. Os
// dois passam a existir, e insistir no gravado deixaria a coleta presa no
// grupo abandonado enquanto o fork está no outro. Fixar à mão um nome fora do
// padrão continua valendo: nesse caso não há grupo com o nome esperado para
// competir.
// O terceiro retorno é o erro que impediu de concluir. Ele vem preenchido só
// quando a consulta não respondeu: grupo que de fato não existe devolve
// grupo_invisivel com erro nulo, como sempre. A separação existe porque o
// rótulo grupo_invisivel gravado por causa de um 429 apaga o grupo do
// cadastro, e na coleta seguinte o fork do aluno deixa de ser varrido.
func (c *Coletor) resolverGrupo(a turma.Aluno) (string, turma.SituacaoConta, error) {
	esperados := c.esperados(a)

	var candidatos []string
	for _, e := range esperados {
		if e != "" {
			candidatos = append(candidatos, e)
		}
	}
	if a.Grupo != "" && !contem(esperados, a.Grupo) {
		candidatos = append(candidatos, a.Grupo)
	}

	// falha guarda o primeiro erro encontrado. Ele só é devolvido se nenhuma
	// tentativa posterior chegar a uma resposta: achar o grupo depois de um
	// erro numa via mais barata é resposta conclusiva.
	var falha error

	// A listagem dos grupos da turma responde de uma vez, para todos os
	// alunos, a pergunta cara: em quais deles o professor é reporter.
	meus, err := c.gruposDaTurma()
	if err != nil {
		falha = err
	}
	for _, cand := range candidatos {
		g, ok := meus[strings.ToLower(cand)]
		if !ok {
			continue
		}
		if contem(esperados, g.Caminho) {
			return g.Caminho, turma.ContaOK, nil
		}
		// Associação a um grupo fora do padrão. Antes de aceitar, conferir se
		// existe um com o nome esperado: o aluno que erra o nome costuma
		// criar um grupo novo em vez de mudar a URL, e esquecer de repetir o
		// convite. O trabalho fica no grupo novo, e apontar para o antigo
		// esconderia a entrega.
		outro, err := c.grupoEsperadoVisivel(esperados)
		if outro != "" {
			return outro, turma.ContaSemAcesso, nil
		}
		if err != nil {
			// Sem saber se o grupo do padrão existe, não dá para decidir entre
			// sem_acesso e grupo_divergente.
			return g.Caminho, turma.ContaGrupoDivergente, err
		}
		return g.Caminho, turma.ContaGrupoDivergente, nil
	}

	// Fora da listagem da turma: o grupo pode ter nome que não casa com o
	// prefixo, ou existir sem a associação do professor. A consulta direta,
	// mais a checagem dirigida de associação, separa os dois casos sem gastar
	// busca por texto.
	for _, cand := range candidatos {
		g, err := c.Cliente.Grupo(cand)
		if err != nil {
			if falha == nil {
				falha = err
			}
			continue
		}
		if g == nil {
			continue
		}
		membro, err := c.Cliente.MembroDoGrupo(g.Caminho)
		if err != nil {
			// Não dá para dizer se o professor está associado, e sem_acesso
			// bloquearia a entrega de quem talvez esteja tudo certo.
			return g.Caminho, turma.ContaSemAcesso, err
		}
		if !membro {
			return g.Caminho, turma.ContaSemAcesso, nil
		}
		if !contem(esperados, g.Caminho) {
			return g.Caminho, turma.ContaGrupoDivergente, nil
		}
		return g.Caminho, turma.ContaOK, nil
	}

	// Sobrou o grupo com nome fora do padrão. A busca por texto vem antes da
	// checagem da conta porque o aluno que não conseguiu criar a conta com o
	// GRR ainda pode ter um grupo com o GRR no nome: perguntar primeiro pela
	// conta o marcaria como sem conta e esconderia a entrega dele.
	if login := turma.UsuarioGitLab(a.GRR); login != "" {
		grupos, err := c.Cliente.GruposComAcesso(login)
		if err != nil && falha == nil {
			falha = err
		}
		for _, g := range grupos {
			if strings.Contains(strings.ToLower(g.Caminho), login) {
				return g.Caminho, turma.ContaGrupoDivergente, nil
			}
		}
	}

	existe, err := c.Cliente.UsuarioExiste(a.UsuarioEsperado())
	if err != nil {
		if falha == nil {
			falha = err
		}
	} else if !existe {
		return "", turma.ContaSemUsuario, nil
	}
	return "", turma.ContaGrupoInvisivel, falha
}

// grupoEsperadoVisivel devolve o primeiro nome do padrão que existe no
// GitLab, mesmo sem o professor associado. Só é consultado para o aluno cuja
// associação caiu num grupo fora do padrão, que são poucos por turma.
//
// O erro devolvido significa que a pergunta ficou sem resposta, e não que o
// grupo do padrão não existe.
func (c *Coletor) grupoEsperadoVisivel(esperados []string) (string, error) {
	var falha error
	for _, e := range esperados {
		if e == "" {
			continue
		}
		g, err := c.Cliente.Grupo(e)
		if err != nil {
			if falha == nil {
				falha = err
			}
			continue
		}
		if g != nil {
			return g.Caminho, nil
		}
	}
	return "", falha
}

// gruposDaTurma devolve, por caminho em minúsculas, os grupos da turma em que
// o professor tem acesso de reporter ou mais.
func (c *Coletor) gruposDaTurma() (map[string]gl.Grupo, error) {
	grupos, err := c.Cliente.GruposComAcesso(c.Config.PrefixoGrupo())
	if err != nil {
		return nil, err
	}
	out := make(map[string]gl.Grupo, len(grupos))
	for _, g := range grupos {
		out[strings.ToLower(g.Caminho)] = g
	}
	return out, nil
}

// esperados devolve os nomes de grupo aceitos como dentro do padrão para o
// aluno. São dois quando o usuário cadastrado difere do GRR: o aluno que
// precisou de outro login pode ter batizado o grupo com qualquer um dos dois.
func (c *Coletor) esperados(a turma.Aluno) []string {
	out := []string{c.Config.CaminhoGrupo(a.GRR)}
	if u := a.UsuarioEsperado(); turma.UsuarioGitLab(u) != turma.UsuarioGitLab(a.GRR) {
		out = append(out, c.Config.CaminhoGrupo(u))
	}
	return out
}

// --- fase 2: equipes ---

// convite é a possibilidade de o aluno ter entregado dentro do fork de outro.
type convite struct {
	Dono    turma.Aluno
	Projeto gl.Projeto
}

// equipes indexa, por exercício e por GRR do integrante, o fork de outro
// aluno em que ele foi adicionado como membro.
type equipes map[string]map[string]convite

func (e equipes) convite(exercicio, grr string) (convite, bool) {
	if e == nil {
		return convite{}, false
	}
	c, ok := e[exercicio][grr]
	return c, ok
}

// descobrirEquipes procura, nos forks que os alunos têm em seus grupos, quem
// mais foi adicionado como membro.
//
// Nas tarefas em dupla, só um dos dois faz o fork, no grupo dele, e adiciona o
// colega como membro do projeto. Procurar apenas no grupo de cada aluno
// deixaria o colega marcado como quem não entregou, que é falso e chega ao
// aluno pelo relatório publicado.
//
// A varredura é pelos grupos da turma, e não pelos forks do repositório
// modelo: o modelo acumula os forks de todos os semestres, e listá-los custa
// dezenas de segundos para depois descartar quase tudo. Os projetos de cada
// grupo já são consultados na fase seguinte, então aqui eles saem do cache.
//
// Falha aqui não interrompe a coleta: sem a descoberta, cada aluno é avaliado
// pelo próprio grupo, que era o comportamento anterior. O que ela não pode
// fazer é passar por resposta negativa. O fork cuja lista de membros não foi
// lida sai como FalhaEquipe, e quem grava preserva o vínculo já apurado em vez
// de apagá-lo: era assim que um 429 tirava a entrega em dupla do relatório
// publicado e a devolvia na coleta seguinte.
func (c *Coletor) descobrirEquipes(ctx context.Context, alunos []turma.Aluno, exercicios []turma.Exercicio) (equipes, []MembroDesconhecido, []FalhaEquipe) {
	if len(exercicios) == 0 {
		return nil, nil, nil
	}
	porUsuario := map[string]turma.Aluno{}
	for _, a := range alunos {
		porUsuario[turma.UsuarioGitLab(a.UsuarioEsperado())] = a
		porUsuario[turma.UsuarioGitLab(a.GRR)] = a
	}
	// O dono do token entra na lista de membros de todo fork, por herança do
	// grupo, e não é aluno nenhum.
	eu, _ := c.Cliente.Eu()

	comGrupo := make([]turma.Aluno, 0, len(alunos))
	for _, a := range alunos {
		if a.Grupo != "" {
			comGrupo = append(comGrupo, a)
		}
	}
	if len(comGrupo) == 0 {
		return nil, nil, nil
	}

	var desconhecidos []MembroDesconhecido
	var falhas []FalhaEquipe
	out := equipes{}
	for _, e := range exercicios {
		type achado struct {
			fork    gl.Projeto
			dono    turma.Aluno
			membros []gl.Membro
			// erro marca a consulta que não respondeu, para separá-la do fork
			// que de fato não tem colega dentro.
			erro error
		}
		achados := make([]achado, len(comGrupo))

		c.emParalelo(ctx, len(comGrupo), func(i int) {
			a := comGrupo[i]
			projetos, err := c.Cliente.ProjetosDoGrupo(a.Grupo)
			if err != nil {
				achados[i] = achado{dono: a, erro: err}
				return
			}
			p, ok := acharProjeto(projetos, e, c.Config)
			if !ok {
				// Ausência de verdade: o aluno não bifurcou este exercício.
				return
			}
			membros, err := c.Cliente.Membros(p.Completo)
			if err != nil {
				achados[i] = achado{fork: p, dono: a, erro: err}
				return
			}
			achados[i] = achado{fork: p, dono: a, membros: membros}
		}, func(feito, total, i int) {
			c.avisar(feito, total, "duplas em "+e.ID, comGrupo[i].Nome)
		})

		doExercicio := map[string]convite{}
		for _, ac := range achados {
			if ac.dono.GRR == "" {
				continue
			}
			if ac.erro != nil {
				falhas = append(falhas, FalhaEquipe{
					Exercicio: e.ID, DonoGRR: ac.dono.GRR, DonoNome: ac.dono.Nome,
					Grupo: ac.dono.Grupo, Projeto: ac.fork.Completo,
					Erro: ac.erro.Error(),
				})
				continue
			}
			for _, m := range ac.membros {
				login := turma.UsuarioGitLab(m.Usuario)
				colega, ok := porUsuario[login]
				if !ok {
					if login != turma.UsuarioGitLab(eu) {
						desconhecidos = append(desconhecidos, MembroDesconhecido{
							Exercicio: e.ID, Usuario: m.Usuario, Nome: m.Nome,
							Projeto: ac.fork.Completo,
							DonoGRR: ac.dono.GRR, DonoNome: ac.dono.Nome,
						})
					}
					continue
				}
				if colega.GRR == ac.dono.GRR {
					continue
				}
				doExercicio[colega.GRR] = convite{Dono: ac.dono, Projeto: ac.fork}
			}
		}
		if len(doExercicio) > 0 {
			out[e.ID] = doExercicio
		}
	}
	ordenarDesconhecidos(desconhecidos)
	return out, desconhecidos, falhas
}

// ordenarDesconhecidos deixa a lista estável para o comando e o relatório não
// mudarem de ordem entre execuções.
func ordenarDesconhecidos(ds []MembroDesconhecido) {
	sort.SliceStable(ds, func(i, j int) bool {
		if ds[i].Exercicio != ds[j].Exercicio {
			return ds[i].Exercicio < ds[j].Exercicio
		}
		if ds[i].DonoNome != ds[j].DonoNome {
			return ds[i].DonoNome < ds[j].DonoNome
		}
		return ds[i].Usuario < ds[j].Usuario
	})
}

// MembrosDesconhecidos varre os forks da turma e devolve só os membros que
// não casam com nenhum aluno. É a fase 2 da coleta, isolada, para o professor
// poder rodar sem mexer no que já foi apurado.
func (c *Coletor) MembrosDesconhecidos(ctx context.Context, alunos []turma.Aluno, exercicios []turma.Exercicio) ([]MembroDesconhecido, error) {
	comGrupo, _ := c.resolverGrupos(ctx, alunos, "grupos")
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	_, desconhecidos, _ := c.descobrirEquipes(ctx, comGrupo, exercicios)
	return desconhecidos, ctx.Err()
}

// --- fase 3: entregas ---

func (c *Coletor) coletarTodos(ctx context.Context, alunos []turma.Aluno, exercicios []turma.Exercicio, eq equipes) ([]turma.Entrega, []turma.Vinculo) {
	porAluno := make([][]turma.Entrega, len(alunos))
	vinculosPorAluno := make([][]turma.Vinculo, len(alunos))

	c.emParalelo(ctx, len(alunos), func(i int) {
		porAluno[i], vinculosPorAluno[i] = c.coletarAluno(alunos[i], exercicios, eq)
	}, func(feito, total, i int) {
		c.avisar(feito, total, "entregas", alunos[i].Nome)
	})

	var entregas []turma.Entrega
	var vinculos []turma.Vinculo
	for i := range alunos {
		entregas = append(entregas, porAluno[i]...)
		vinculos = append(vinculos, vinculosPorAluno[i]...)
	}
	sort.SliceStable(entregas, func(i, j int) bool {
		if entregas[i].Exercicio != entregas[j].Exercicio {
			return entregas[i].Exercicio < entregas[j].Exercicio
		}
		return entregas[i].GRR < entregas[j].GRR
	})
	sort.SliceStable(vinculos, func(i, j int) bool {
		if vinculos[i].Exercicio != vinculos[j].Exercicio {
			return vinculos[i].Exercicio < vinculos[j].Exercicio
		}
		return vinculos[i].GRR < vinculos[j].GRR
	})
	return entregas, vinculos
}

// coletarAluno apura a entrega do aluno em cada exercício.
func (c *Coletor) coletarAluno(a turma.Aluno, exercicios []turma.Exercicio, eq equipes) ([]turma.Entrega, []turma.Vinculo) {
	agora := time.Now()
	var entregas []turma.Entrega
	var vinculos []turma.Vinculo

	projetos, erroDoGrupo := c.projetosDoAluno(a)

	for _, e := range exercicios {
		entrega, achou := c.coletarNoGrupo(a, e, projetos, erroDoGrupo, agora)
		conv, temConvite := eq.convite(e.ID, a.GRR)
		// Sem fork no próprio grupo, ou com fork que não rendeu entrega: pode
		// ser entrega em dupla, dentro do fork de quem adicionou o aluno como
		// membro.
		if !temConvite || (achou && !podeMelhorar(entrega.Situacao)) {
			entregas = append(entregas, entrega)
			continue
		}

		compartilhada := c.coletarNoProjeto(a, e, conv.Projeto, agora)
		compartilhada.Detalhe = "entrega compartilhada, fork de " + conv.Dono.Nome
		// Empate fica com o fork próprio: é o repositório do aluno, e trocá-lo
		// por um alheio de mesmo veredito só confundiria a correção.
		if achou && compartilhada.Situacao.Precedencia() >= entrega.Situacao.Precedencia() {
			entregas = append(entregas, entrega)
			continue
		}
		if achou {
			// O fork abandonado explica por que o clone do aluno pode apontar
			// para outro lugar do que ele mesmo criou.
			compartilhada.Detalhe += " (fork próprio em " + entrega.Situacao.Rotulo() + ")"
		}
		entregas = append(entregas, compartilhada)
		vinculos = append(vinculos, turma.Vinculo{
			Exercicio: e.ID, GRR: a.GRR, Dono: conv.Dono.GRR,
			Origem: turma.VinculoDescoberto, AtualizadoEm: agora,
		})
	}
	return entregas, vinculos
}

// podeMelhorar diz se vale consultar o convite mesmo com o fork próprio já
// classificado.
//
// O aluno que bifurca por conta e depois vai trabalhar no repositório do colega
// deixa para trás um fork vazio, ou só com os commits do modelo. Fechar o
// veredito nesse fork faria a entrega em dupla passar despercebida, que foi o
// que aconteceu no exercício prepare de 2026/2. O fork que rende entrega, e o
// veredito que não é sobre o repositório (erro, bloqueio de conta), encerram a
// busca.
//
// sem_ramo também segue para o convite: na reentrega em dupla, o ramo pode ter
// sido criado só no fork de quem bifurcou.
func podeMelhorar(s turma.SituacaoEntrega) bool {
	return s == turma.ForkSemCommit || s == turma.SemCommitNoPrazo || s == turma.SemRamo
}

// projetosDoAluno devolve os repositórios do grupo do aluno, ou o erro que
// impediu de olhar.
func (c *Coletor) projetosDoAluno(a turma.Aluno) ([]gl.Projeto, error) {
	if a.Grupo == "" {
		return nil, nil
	}
	// sem_acesso não impede de olhar: grupo sem a associação do professor
	// costuma continuar legível quando o repositório é fork de um modelo da
	// disciplina, e nesse caso a entrega conta.
	if sit, bloqueado := situacaoBloqueio(a.SituacaoConta); bloqueado && sit != turma.SemAcesso {
		return nil, nil
	}
	return c.Cliente.ProjetosDoGrupo(a.Grupo)
}

// coletarNoGrupo classifica a entrega olhando só o grupo do aluno. O segundo
// retorno diz se o fork foi encontrado ali; quando não foi, quem chama adota a
// entrega compartilhada se houver convite. Encontrar o fork não fecha o
// veredito sozinho: se ele não rendeu entrega, quem chama ainda compara com o
// fork do colega.
func (c *Coletor) coletarNoGrupo(a turma.Aluno, e turma.Exercicio, projetos []gl.Projeto, erroDoGrupo error, agora time.Time) (turma.Entrega, bool) {
	base := turma.Entrega{Exercicio: e.ID, GRR: a.GRR, ColetadoEm: agora}

	if sit, bloqueado := situacaoBloqueio(a.SituacaoConta); bloqueado {
		if sit != turma.SemAcesso || erroDoGrupo != nil || len(projetos) == 0 {
			base.Situacao, base.Projeto = sit, a.Grupo
			// Aluno sem grupo próprio ainda pode ter entregado no fork do
			// colega.
			return base, false
		}
		// Grupo legível apesar da falta de associação: segue a coleta normal.
	}
	if erroDoGrupo != nil {
		base.Situacao, base.Detalhe = turma.Erro, erroDoGrupo.Error()
		return base, true
	}

	p, ok := acharProjeto(projetos, e, c.Config)
	if !ok {
		base.Situacao = turma.SemFork
		return base, false
	}
	return c.coletarNoProjeto(a, e, p, agora), true
}

// coletarNoProjeto apura a entrega de um aluno dentro de um fork concreto.
func (c *Coletor) coletarNoProjeto(a turma.Aluno, e turma.Exercicio, p gl.Projeto, agora time.Time) turma.Entrega {
	base := turma.Entrega{
		Exercicio: e.ID, GRR: a.GRR, ColetadoEm: agora, Projeto: p.Completo,
	}

	if p.Vazio {
		base.Situacao = turma.ForkSemCommit
		base.Detalhe = "repositório vazio"
		return base
	}

	modelo, err := c.shasDoModelo(e)
	if err != nil {
		base.Situacao = turma.Erro
		base.Detalhe = err.Error()
		return base
	}

	ramo, ok, err := c.ramoDaEntrega(e, p)
	if err != nil {
		base.Situacao = turma.Erro
		base.Detalhe = err.Error()
		return base
	}
	if !ok {
		base.Situacao = turma.SemRamo
		base.Detalhe = "ramo " + e.Ramo + " não existe no fork"
		return base
	}

	commits, err := c.Cliente.Commits(p.Completo, ramo, false)
	if err != nil {
		base.Situacao = turma.Erro
		base.Detalhe = err.Error()
		return base
	}

	proprios := semOsDoModelo(commits, modelo)
	if len(proprios) == 0 {
		base.Situacao = turma.ForkSemCommit
		// Aluno que trabalhou fora do ramo padrão perderia a entrega sem
		// nenhum aviso. Vale conferir antes de dizer que não fez nada.
		if todos, err := c.Cliente.Commits(p.Completo, "", true); err == nil {
			if fora := semOsDoModelo(todos, modelo); len(fora) > 0 {
				base.Detalhe = fmt.Sprintf("%d commit(s) fora do ramo %s", len(fora), ramo)
				base.Commits = len(fora)
			}
		}
		return base
	}

	sort.SliceStable(proprios, func(i, j int) bool { return proprios[i].Data.After(proprios[j].Data) })
	base.Commits = len(proprios)
	base.UltimoCommit = proprios[0].SHA
	base.DataUltimo = proprios[0].Data
	base.AtrasoDias = turma.AtrasoEmDias(e.Prazo, proprios[0].Data)

	limite := e.Prazo.FimDoDia()
	for _, cm := range proprios {
		if !cm.Data.After(limite) {
			base.Situacao = turma.Entregue
			base.Commit = cm.SHA
			base.DataCommit = cm.Data
			return base
		}
	}
	base.Situacao = turma.SemCommitNoPrazo
	return base
}

// ramoDaEntrega decide de que ramo do fork a entrega sai: o do exercício,
// quando a coluna ramo está preenchida, ou o padrão do fork. O segundo
// retorno é falso quando o fork não tem o ramo pedido.
//
// Com o ramo do exercício, o ramo padrão não conta. A reentrega de uma parte
// do trabalho é corrigida num ramo próprio porque o ramo padrão já avançou
// para a parte seguinte, e olhar os dois juntos traria esse trabalho novo
// para a parte antiga. A existência é conferida pela lista de ramos, e não
// pela lista de commits: pedir commits de um ramo que não existe não
// distingue, em toda versão da API, ramo ausente de ramo sem commit.
func (c *Coletor) ramoDaEntrega(e turma.Exercicio, p gl.Projeto) (string, bool, error) {
	if e.Ramo == "" {
		return p.RamoPadrao, true, nil
	}
	ramos, err := c.Cliente.Ramos(p.Completo)
	if err != nil {
		return "", false, err
	}
	return e.Ramo, contem(ramos, e.Ramo), nil
}

// shasDoModelo devolve os commits do repositório-modelo, para separar o que é
// trabalho do aluno do que veio junto no fork.
//
// Comparar com o modelo é mais confiável que filtrar por nome do autor, que
// era o que os scripts antigos faziam: o aluno que deixa o git configurado com
// outro nome, ou o modelo que recebeu commit de terceiro, quebravam o filtro.
//
// A varredura é por ramo, e não por todas as refs. O modelo que recebeu merge
// request guarda refs/merge-requests/<iid>/head e /merge, que apontam para os
// commits do fork de origem: contá-las como do modelo apagava o histórico
// inteiro do aluno que abriu o MR, e a entrega virava fork_sem_commit.
func (c *Coletor) shasDoModelo(e turma.Exercicio) (map[string]bool, error) {
	caminho := c.Config.CaminhoModelo(e.Repo)
	ramos, err := c.Cliente.Ramos(caminho)
	if err != nil {
		return nil, err
	}
	m := map[string]bool{}
	for _, ramo := range ramos {
		commits, err := c.Cliente.Commits(caminho, ramo, false)
		if err != nil {
			return nil, err
		}
		for _, cm := range commits {
			m[cm.SHA] = true
		}
	}
	return m, nil
}

func semOsDoModelo(commits []gl.Commit, modelo map[string]bool) []gl.Commit {
	var out []gl.Commit
	for _, c := range commits {
		if !modelo[c.SHA] {
			out = append(out, c)
		}
	}
	return out
}

// acharProjeto localiza o fork do exercício dentro do grupo do aluno.
//
// O nome costuma ser igual ao do modelo, mas o aluno pode renomear. Por isso
// a origem do fork também serve de chave.
func acharProjeto(projetos []gl.Projeto, e turma.Exercicio, cfg turma.Config) (gl.Projeto, bool) {
	alvo := strings.ToLower(e.Repo)
	for _, p := range projetos {
		if strings.ToLower(p.Caminho) == alvo {
			return p, true
		}
	}
	modelo := strings.ToLower(cfg.CaminhoModelo(e.Repo))
	for _, p := range projetos {
		if strings.ToLower(p.ForkDe) == modelo {
			return p, true
		}
	}
	for _, p := range projetos {
		if strings.Contains(strings.ToLower(p.Caminho), alvo) {
			return p, true
		}
	}
	return gl.Projeto{}, false
}

// situacaoBloqueio traduz um problema de conta em situação de entrega.
func situacaoBloqueio(s turma.SituacaoConta) (turma.SituacaoEntrega, bool) {
	switch s {
	case turma.ContaSemUsuario:
		return turma.SemConta, true
	case turma.ContaSemAcesso:
		return turma.SemAcesso, true
	case turma.ContaGrupoInvisivel:
		return turma.GrupoInvisivel, true
	}
	return "", false
}

// emParalelo roda tarefa sobre os índices de 0 a n, com o pool do tamanho
// configurado, chamando concluido a cada item terminado.
func (c *Coletor) emParalelo(ctx context.Context, n int, tarefa func(i int), concluido func(feito, total, i int)) {
	if n == 0 {
		return
	}
	trabalhadores := c.Config.Paralelismo
	if trabalhadores <= 0 {
		trabalhadores = 8
	}
	if trabalhadores > n {
		trabalhadores = n
	}

	indices := make(chan int)
	var wg sync.WaitGroup
	var mu sync.Mutex
	feito := 0

	for w := 0; w < trabalhadores; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range indices {
				if ctx.Err() != nil {
					continue // desiste do que falta, sem matar o que já roda
				}
				tarefa(i)
				mu.Lock()
				feito++
				concluido(feito, n, i)
				mu.Unlock()
			}
		}()
	}
	for i := 0; i < n; i++ {
		indices <- i
	}
	close(indices)
	wg.Wait()
}

func contem(lista []string, valor string) bool {
	for _, v := range lista {
		if v == valor {
			return true
		}
	}
	return false
}
