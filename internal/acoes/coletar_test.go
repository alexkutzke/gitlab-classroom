package acoes

import (
	"context"
	"errors"
	"testing"
	"time"

	gl "github.com/alexkutzke/gitlab-classroom/internal/gitlab"
	"github.com/alexkutzke/gitlab-classroom/internal/turma"
)

// clienteDupla dubla a parte da API que a coleta usa, no cenário da tarefa
// feita em dupla: só Ana bifurcou, no grupo dela, e adicionou Bruno como
// membro do projeto.
type clienteDupla struct {
	// erroMembros imita a consulta de membros indisponível, que é a falha do
	// relato: um 429 num fork só apagava o vínculo da dupla inteira.
	erroMembros error
	// membros permite tirar Bruno do fork, que é a perda de verdade.
	membros []gl.Membro
}

const (
	grupoAna   = "ds122-2026-2-n-grr20259001"
	grupoBruno = "ds122-2026-2-n-grr20259002"
	forkDaAna  = grupoAna + "/ds122-html-assignment"
	modeloHTML = "ds122-alexkutzke/ds122-html-assignment"
)

func (c *clienteDupla) Renovar() {}

func (c *clienteDupla) UsuarioExiste(string) (bool, error) { return true, nil }

func (c *clienteDupla) Grupo(caminho string) (*gl.Grupo, error) {
	for _, g := range c.gruposDoProfessor() {
		if g.Caminho == caminho {
			return &g, nil
		}
	}
	return nil, nil
}

func (c *clienteDupla) gruposDoProfessor() []gl.Grupo {
	return []gl.Grupo{
		{ID: 1, Caminho: grupoAna, Membro: true},
		{ID: 2, Caminho: grupoBruno, Membro: true},
	}
}

func (c *clienteDupla) GruposComAcesso(string) ([]gl.Grupo, error) {
	return c.gruposDoProfessor(), nil
}

func (c *clienteDupla) Eu() (string, error)                { return "alexkutzke", nil }
func (c *clienteDupla) MembroDoGrupo(string) (bool, error) { return true, nil }

func (c *clienteDupla) ProjetosDoGrupo(grupo string) ([]gl.Projeto, error) {
	if grupo != grupoAna {
		return nil, nil // o grupo de Bruno está vazio
	}
	return []gl.Projeto{{
		ID: 10, Caminho: "ds122-html-assignment", Completo: forkDaAna,
		RamoPadrao: "main", ForkDe: modeloHTML,
	}}, nil
}

func (c *clienteDupla) Commits(projeto, _ string, _ bool) ([]gl.Commit, error) {
	modelo := gl.Commit{SHA: "modelo1", Data: time.Date(2026, 8, 1, 10, 0, 0, 0, time.Local)}
	switch projeto {
	case modeloHTML:
		return []gl.Commit{modelo}, nil
	case forkDaAna:
		return []gl.Commit{
			modelo,
			{SHA: "aluno1", Data: time.Date(2026, 9, 1, 10, 0, 0, 0, time.Local)},
		}, nil
	}
	return nil, nil
}

func (c *clienteDupla) Ramos(string) ([]string, error) { return []string{"main"}, nil }

func (c *clienteDupla) Membros(string) ([]gl.Membro, error) {
	if c.erroMembros != nil {
		return nil, c.erroMembros
	}
	return c.membros, nil
}

func (c *clienteDupla) IssuesDoProjeto(string) ([]gl.Issue, error) { return nil, nil }

func (c *clienteDupla) CriarIssue(string, string, string) (gl.Issue, error) {
	return gl.Issue{}, nil
}

func (c *clienteDupla) ComentarIssue(string, int64, string) error { return nil }

func (c *clienteDupla) ComentariosDaIssue(string, int64) ([]gl.ComentarioIssue, error) {
	return nil, nil
}

func clienteDaDupla() *clienteDupla {
	return &clienteDupla{membros: []gl.Membro{
		{Usuario: "grr20259001", NivelAcesso: 50},
		{Usuario: "grr20259002", NivelAcesso: 30},
		{Usuario: "alexkutzke", NivelAcesso: 20},
	}}
}

// turmaComDuplaApurada monta o estado que uma coleta anterior deixou: Ana
// entregou no fork dela, e Bruno entregou dentro do mesmo fork.
func turmaComDuplaApurada() *turma.Turma {
	cfg := turma.Config{
		Codigo: "DS122", Semestre: "2026-02", Turno: "n",
		NamespaceModelos: "ds122-alexkutzke",
		PadraoGrupo:      "{codigo}-{ano}-{periodo}-{turno}-{grr}",
		Paralelismo:      2,
	}
	cfg.Padroes()

	t := &turma.Turma{
		Config: cfg,
		Exercicios: []turma.Exercicio{{
			ID: "html", Repo: "ds122-html-assignment",
			Prazo: turma.NovaData(2026, time.September, 5), Peso: 1,
			Situacao: turma.ExercicioAtivo,
		}},
		Alunos: []turma.Aluno{
			{GRR: "GRR20259001", Nome: "Ana Souza", Usuario: "grr20259001",
				Grupo: grupoAna, Situacao: turma.Ativo, SituacaoConta: turma.ContaOK},
			{GRR: "GRR20259002", Nome: "Bruno Lima", Usuario: "grr20259002",
				Grupo: grupoBruno, Situacao: turma.Ativo, SituacaoConta: turma.ContaOK},
		},
		Entregas: []turma.Entrega{
			{Exercicio: "html", GRR: "GRR20259001", Situacao: turma.Entregue,
				Projeto: forkDaAna, Commit: "aluno1"},
			{Exercicio: "html", GRR: "GRR20259002", Situacao: turma.Entregue,
				Projeto: forkDaAna, Commit: "aluno1",
				Detalhe: "entrega compartilhada, fork de Ana Souza"},
		},
		Vinculos: []turma.Vinculo{
			{Exercicio: "html", GRR: "GRR20259002", Dono: "GRR20259001",
				Origem: turma.VinculoDescoberto},
		},
	}
	t.Ordenar()
	return t
}

func coletarHTML(t *testing.T, tu *turma.Turma, cli gl.Cliente) ResumoColeta {
	t.Helper()
	res, err := Coletar(context.Background(), tu, cli, tu.ExerciciosAtivos(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func entregaDe(t *testing.T, tu *turma.Turma, grr string) turma.Entrega {
	t.Helper()
	for _, e := range tu.EntregasDoExercicio("html") {
		if e.GRR == grr {
			return e
		}
	}
	t.Fatalf("nenhuma entrega de html para %s", grr)
	return turma.Entrega{}
}

// O caso do relato de 25/09/2026: a consulta de membros falha, a descoberta da
// dupla não acontece, e a gravação apagava o vínculo e rebaixava o colega para
// sem_fork. A entrega anterior tem de ficar onde está.
func TestFalhaNaConsultaNaoApagaAEntregaEmDupla(t *testing.T) {
	tu := turmaComDuplaApurada()
	cli := clienteDaDupla()
	cli.erroMembros = errors.New("429: limite de requisições")

	res := coletarHTML(t, tu, cli)

	if e := entregaDe(t, tu, "GRR20259002"); e.Situacao != turma.Entregue {
		t.Errorf("situação de Bruno = %v, queria a anterior preservada", e.Situacao)
	}
	if got := tu.Dono("html", "GRR20259002"); got != "GRR20259001" {
		t.Errorf("dono = %q, queria o vínculo da rodada anterior preservado", got)
	}
	if res.Preservadas != 1 {
		t.Errorf("preservadas = %d, queria 1", res.Preservadas)
	}
	if len(res.Falhas.Equipes) != 1 {
		t.Errorf("falhas de equipe = %+v, queria uma", res.Falhas.Equipes)
	}
	if len(res.Regressoes) != 0 {
		t.Errorf("nada piorou de verdade: %+v", res.Regressoes)
	}
	if e := entregaDe(t, tu, "GRR20259001"); e.Situacao != turma.Entregue {
		t.Errorf("a entrega de quem tem fork próprio não depende da fase 2: %v", e.Situacao)
	}
}

// A defesa não pode congelar o arquivo: quando o aluno de fato sai do fork do
// colega, o vínculo cai e a piora é avisada.
func TestSaidaDaDuplaDerrubaOVinculoEAvisa(t *testing.T) {
	tu := turmaComDuplaApurada()
	cli := clienteDaDupla()
	cli.membros = []gl.Membro{{Usuario: "grr20259001", NivelAcesso: 50}}

	res := coletarHTML(t, tu, cli)

	if e := entregaDe(t, tu, "GRR20259002"); e.Situacao != turma.SemFork {
		t.Errorf("situação de Bruno = %v, queria sem_fork", e.Situacao)
	}
	if got := tu.Dono("html", "GRR20259002"); got != "GRR20259002" {
		t.Errorf("dono = %q, queria ele mesmo: o vínculo tinha de cair", got)
	}
	if res.Preservadas != 0 {
		t.Errorf("preservadas = %d, queria 0: não houve falha nenhuma", res.Preservadas)
	}
	if len(res.Regressoes) != 1 {
		t.Fatalf("regressões = %+v, queria a de Bruno", res.Regressoes)
	}
	r := res.Regressoes[0]
	if r.GRR != "GRR20259002" || r.De != turma.Entregue || r.Para != turma.SemFork {
		t.Errorf("regressão = %+v", r)
	}
	if !r.PerdeuDupla {
		t.Error("a perda do vínculo precisa aparecer na regressão")
	}
	if r.Nome != "Bruno Lima" {
		t.Errorf("nome = %q, queria o do cadastro, que é o que o professor lê", r.Nome)
	}
}

// Vínculo cadastrado à mão não entra nessa contabilidade: a coleta nunca o
// toca, então ele não é preservado nem some. A entrega continua saindo do que
// a API respondeu, e por isso a piora é avisada sem marca de perda de dupla.
func TestVinculoManualNaoDependeDaDefesa(t *testing.T) {
	tu := turmaComDuplaApurada()
	tu.RegistrarVinculo(turma.Vinculo{
		Exercicio: "html", GRR: "GRR20259002", Dono: "GRR20259001",
		Origem: turma.VinculoManual,
	})
	cli := clienteDaDupla()
	cli.membros = []gl.Membro{{Usuario: "grr20259001", NivelAcesso: 50}}

	res := coletarHTML(t, tu, cli)

	if got := tu.Dono("html", "GRR20259002"); got != "GRR20259001" {
		t.Errorf("dono = %q, o vínculo manual tinha de permanecer", got)
	}
	if len(res.Regressoes) != 1 {
		t.Fatalf("regressões = %+v, queria a queda de situação", res.Regressoes)
	}
	if res.Regressoes[0].PerdeuDupla {
		t.Error("o vínculo manual permaneceu, então não houve perda de dupla")
	}
}

// Coleta inicial não tem com o que comparar, e não pode inventar regressão
// nem preservar o que não existe.
func TestColetaInicialNaoGeraRegressao(t *testing.T) {
	tu := turmaComDuplaApurada()
	tu.Entregas = nil
	tu.Vinculos = nil
	cli := clienteDaDupla()
	cli.erroMembros = errors.New("indisponível")

	res := coletarHTML(t, tu, cli)

	if len(res.Regressoes) != 0 {
		t.Errorf("regressões = %+v, queria nenhuma", res.Regressoes)
	}
	if res.Preservadas != 0 {
		t.Errorf("preservadas = %d, queria 0", res.Preservadas)
	}
	if e := entregaDe(t, tu, "GRR20259002"); e.Situacao != turma.SemFork {
		t.Errorf("sem registro anterior, vale o que a coleta apurou: %v", e.Situacao)
	}
}
