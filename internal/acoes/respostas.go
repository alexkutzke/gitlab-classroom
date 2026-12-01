package acoes

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	gl "github.com/alexkutzke/gitlab-classroom/internal/gitlab"
	"github.com/alexkutzke/gitlab-classroom/internal/turma"
)

// SituacaoResposta diz em que pé está a conversa de uma devolutiva.
//
// A classificação sai da própria issue, e não de marca gravada aqui: se
// houvesse um "respondida" local, a verdade passaria a morar em dois lugares
// e o arquivo envelheceria em silêncio.
type SituacaoResposta string

const (
	// SemResposta é a issue que ninguém além do professor comentou.
	SemResposta SituacaoResposta = "sem resposta"
	// Aguardando é a fila de trabalho: o aluno falou por último.
	Aguardando SituacaoResposta = "aguardando"
	// Respondida é a issue cujo comentário mais recente é do professor.
	Respondida SituacaoResposta = "respondida"
)

// OpcoesRespostas restringe a varredura das issues publicadas.
type OpcoesRespostas struct {
	// GRRs limita a consulta a alguns alunos. Vazio vale todo mundo que tem
	// devolutiva publicada.
	GRRs []string
}

// ItemResposta é o que uma issue de devolutiva tem a dizer.
type ItemResposta struct {
	Exercicio string
	// TituloExercicio é o nome do exercício, para o cabeçalho da lista.
	TituloExercicio string
	GRR             string
	Nome            string
	// Equipe são os nomes dos demais integrantes da mesma entrega. A issue é
	// uma só, e a linha também.
	Equipe   []string
	Projeto  string
	Issue    int64
	URL      string
	Situacao SituacaoResposta
	// Autor, Em e Texto descrevem o comentário mais recente que não é do
	// professor. Ficam vazios quando ninguém comentou.
	Autor string
	Em    time.Time
	Texto string
}

// Nomes junta quem lê a issue, que na entrega em dupla é mais de um.
func (it ItemResposta) Nomes() string {
	return strings.Join(append([]string{it.Nome}, it.Equipe...), " e ")
}

// ResumoRespostas descreve a varredura inteira.
type ResumoRespostas struct {
	Itens []ItemResposta
	// Contagens por situação, em issues e não em alunos.
	Aguardando  int
	Respondidas int
	SemResposta int
	// Fechadas são as issues que o professor encerrou: saem da lista porque
	// assunto encerrado não é fila.
	Fechadas int
	// Erros são as falhas de consulta, uma por issue. Uma issue que não
	// respondeu não pode esconder as demais.
	Erros []string
}

// Respostas lê as issues publicadas e diz quem comentou e continua esperando.
//
// Lista de exercícios vazia vale tudo o que já foi publicado. Nada é gravado:
// devolutivas.csv guarda o que foi publicado, e a conversa vive no GitLab.
// Custa uma requisição de comentários por issue, então a consulta rotineira é
// a de um exercício, logo depois de publicar a rodada.
func Respostas(ctx context.Context, t *turma.Turma, cli gl.Cliente, exercicios []turma.Exercicio, o OpcoesRespostas, prog AvisoProgresso) (ResumoRespostas, error) {
	res := ResumoRespostas{}
	if cli == nil {
		return res, fmt.Errorf("sem conexão com o GitLab")
	}
	// A conversa muda entre uma consulta e outra, e o cliente da TUI dura a
	// sessão: sem descartar, a segunda consulta responderia a primeira.
	cli.Renovar()

	eu, err := cli.Eu()
	if err != nil {
		return res, err
	}

	alvos := issuesPublicadas(t, exercicios, o.GRRs)
	if len(alvos) == 0 {
		return res, nil
	}

	for i := range alvos {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		it := &alvos[i]
		prog.avisar(i+1, len(alvos), it.Nome)

		aberta, err := issueAberta(cli, it.Projeto, it.Issue)
		if err != nil {
			res.Erros = append(res.Erros, fmt.Sprintf("%s: %v", it.Nomes(), err))
			continue
		}
		if !aberta {
			res.Fechadas++
			continue
		}

		comentarios, err := cli.ComentariosDaIssue(it.Projeto, it.Issue)
		if err != nil {
			res.Erros = append(res.Erros, fmt.Sprintf("%s: %v", it.Nomes(), err))
			continue
		}
		classificar(it, comentarios, eu)

		switch it.Situacao {
		case Aguardando:
			res.Aguardando++
		case Respondida:
			res.Respondidas++
		default:
			res.SemResposta++
		}
		res.Itens = append(res.Itens, *it)
	}

	ordenarRespostas(res.Itens, t.Exercicios)
	return res, nil
}

// classificar decide a situação da issue pelo que há nela.
//
// Comentário de sistema é mudança de rótulo e afins, e não fala de ninguém.
// Quem não é o professor conta como aluno de propósito: na entrega em dupla
// quem comenta costuma ser o colega, e a pergunta continua sendo dele.
func classificar(it *ItemResposta, comentarios []gl.ComentarioIssue, professor string) {
	var ultimoAluno, ultimoProfessor *gl.ComentarioIssue
	for i := range comentarios {
		c := &comentarios[i]
		if c.Sistema {
			continue
		}
		if c.Autor == professor {
			if ultimoProfessor == nil || c.Data.After(ultimoProfessor.Data) {
				ultimoProfessor = c
			}
			continue
		}
		if ultimoAluno == nil || c.Data.After(ultimoAluno.Data) {
			ultimoAluno = c
		}
	}

	if ultimoAluno == nil {
		it.Situacao = SemResposta
		return
	}
	it.Autor, it.Em, it.Texto = ultimoAluno.Autor, ultimoAluno.Data, ultimoAluno.Texto
	if ultimoProfessor != nil && ultimoProfessor.Data.After(ultimoAluno.Data) {
		it.Situacao = Respondida
		return
	}
	it.Situacao = Aguardando
}

// issueAberta confere se a issue continua aberta, pela listagem de issues do
// projeto, que só traz as abertas e já está memorizada por projeto.
func issueAberta(cli gl.Cliente, projeto string, iid int64) (bool, error) {
	issues, err := cli.IssuesDoProjeto(projeto)
	if err != nil {
		return false, err
	}
	for _, i := range issues {
		if i.IID == iid {
			return true, nil
		}
	}
	return false, nil
}

// issuesPublicadas monta um alvo por issue, e não por aluno: na entrega em
// dupla as duas linhas de devolutivas.csv apontam para a mesma issue.
func issuesPublicadas(t *turma.Turma, exercicios []turma.Exercicio, grrs []string) []ItemResposta {
	pedidos := map[string]bool{}
	for _, e := range exercicios {
		pedidos[e.ID] = true
	}
	escolhidos := map[string]bool{}
	for _, grr := range grrs {
		escolhidos[strings.ToUpper(strings.TrimSpace(grr))] = true
	}

	var out []ItemResposta
	posicao := map[string]int{}
	for _, d := range t.Devolutivas {
		if len(pedidos) > 0 && !pedidos[d.Exercicio] {
			continue
		}
		if len(escolhidos) > 0 && !escolhidos[strings.ToUpper(d.GRR)] {
			continue
		}
		nome := d.GRR
		if a, ok := t.AlunoPorGRR(d.GRR); ok {
			nome = a.Nome
		}

		chave := fmt.Sprintf("%s|%s|%d", d.Exercicio, d.Projeto, d.Issue)
		if i, visto := posicao[chave]; visto {
			out[i].Equipe = append(out[i].Equipe, nome)
			continue
		}
		// Exercício apagado do cadastro depois da publicação ainda tem issue
		// viva, e o identificador basta para nomeá-la.
		titulo := ""
		if e, ok := t.Exercicio(d.Exercicio); ok {
			titulo = strings.TrimSpace(e.Titulo)
		}
		posicao[chave] = len(out)
		out = append(out, ItemResposta{
			Exercicio: d.Exercicio, TituloExercicio: titulo,
			GRR: d.GRR, Nome: nome, Projeto: d.Projeto,
			Issue: d.Issue, URL: d.URL,
		})
	}
	return out
}

// ordenarRespostas agrupa por exercício, na ordem do cadastro, e dentro de
// cada um põe o comentário mais antigo primeiro: quem espera há mais tempo é
// quem interessa, e não quem acabou de escrever.
func ordenarRespostas(itens []ItemResposta, exercicios []turma.Exercicio) {
	ordem := map[string]int{}
	for i, e := range exercicios {
		ordem[e.ID] = i
	}
	posicao := func(id string) int {
		if i, ok := ordem[id]; ok {
			return i
		}
		return len(ordem)
	}
	sort.SliceStable(itens, func(i, j int) bool {
		a, b := itens[i], itens[j]
		if pa, pb := posicao(a.Exercicio), posicao(b.Exercicio); pa != pb {
			return pa < pb
		}
		if a.Exercicio != b.Exercicio {
			return a.Exercicio < b.Exercicio
		}
		if !a.Em.Equal(b.Em) {
			return a.Em.Before(b.Em)
		}
		return a.Nome < b.Nome
	})
}
