package acoes

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	gl "github.com/alexkutzke/gitlab-classroom/internal/gitlab"
	"github.com/alexkutzke/gitlab-classroom/internal/turma"
)

const professor = "alexkutzke"

func em(dia, hora int) time.Time {
	return time.Date(2026, time.September, dia, hora, 0, 0, 0, time.Local)
}

// turmaComDevolutivas põe uma issue publicada no fork de Ana e outra no de
// Beto, que é o mínimo para exercitar ordem e classificação.
func turmaComDevolutivas() *turma.Turma {
	tu := turmaExemplo()
	tu.Devolutivas = []turma.Devolutiva{
		{Exercicio: "html", GRR: "GRR20259001", Projeto: forkAna,
			Issue: 1, URL: "https://gitlab.com/" + forkAna + "/-/issues/1",
			PublicadoEm: em(20, 10), Hash: "aaaaaa"},
		{Exercicio: "html", GRR: "GRR20259002", Projeto: forkBeto,
			Issue: 1, URL: "https://gitlab.com/" + forkBeto + "/-/issues/1",
			PublicadoEm: em(20, 10), Hash: "bbbbbb"},
	}
	return tu
}

// clienteComRespostas monta o dublê com as duas issues abertas e os
// comentários informados.
func clienteComRespostas(notas map[string][]gl.ComentarioIssue) *clienteIssues {
	return &clienteIssues{
		issues: map[string][]gl.Issue{
			forkAna:  {{IID: 1, Titulo: "Devolutiva: HTML e CSS"}},
			forkBeto: {{IID: 1, Titulo: "Devolutiva: HTML e CSS"}},
		},
		notas: notas,
	}
}

func chave(projeto string, iid int64) string { return fmt.Sprintf("%s|%d", projeto, iid) }

func consultar(t *testing.T, tu *turma.Turma, cli *clienteIssues) ResumoRespostas {
	t.Helper()
	res, err := Respostas(context.Background(), tu, cli, exercicioHTML(t, tu), OpcoesRespostas{}, nil)
	if err != nil {
		t.Fatalf("consulta: %v", err)
	}
	return res
}

func acharResposta(t *testing.T, res ResumoRespostas, grr string) ItemResposta {
	t.Helper()
	for _, it := range res.Itens {
		if it.GRR == grr {
			return it
		}
	}
	t.Fatalf("aluno %s fora da consulta: %+v", grr, res.Itens)
	return ItemResposta{}
}

func TestRespostasClassificaCadaIssue(t *testing.T) {
	casos := []struct {
		nome        string
		comentarios []gl.ComentarioIssue
		esperada    SituacaoResposta
	}{
		{
			nome:     "issue sem comentário nenhum",
			esperada: SemResposta,
		},
		{
			nome: "o aluno falou por último",
			comentarios: []gl.ComentarioIssue{
				{Autor: professor, Data: em(21, 9), Texto: "complementando a correção"},
				{Autor: "grr20259001", Data: em(22, 9), Texto: "professor, não entendi o item 3"},
			},
			esperada: Aguardando,
		},
		{
			nome: "o professor falou por último",
			comentarios: []gl.ComentarioIssue{
				{Autor: "grr20259001", Data: em(21, 9), Texto: "não entendi o item 3"},
				{Autor: professor, Data: em(22, 9), Texto: "o item 3 pedia o label"},
			},
			esperada: Respondida,
		},
		{
			nome: "comentário de sistema depois do aluno",
			comentarios: []gl.ComentarioIssue{
				{Autor: "grr20259001", Data: em(21, 9), Texto: "não entendi o item 3"},
				{Autor: professor, Data: em(23, 9), Texto: "changed title", Sistema: true},
			},
			esperada: Aguardando,
		},
		{
			nome: "o colega da dupla comentou por último",
			comentarios: []gl.ComentarioIssue{
				{Autor: professor, Data: em(21, 9), Texto: "reforçando o combinado"},
				{Autor: "grr20259002", Data: em(22, 9), Texto: "fui eu que fiz essa parte"},
			},
			esperada: Aguardando,
		},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			tu := turmaComDevolutivas()
			cli := clienteComRespostas(map[string][]gl.ComentarioIssue{
				chave(forkAna, 1): c.comentarios,
			})
			res := consultar(t, tu, cli)

			it := acharResposta(t, res, "GRR20259001")
			if it.Situacao != c.esperada {
				t.Fatalf("situação = %q, esperado %q", it.Situacao, c.esperada)
			}
			if c.esperada == SemResposta && !it.Em.IsZero() {
				t.Errorf("issue sem comentário trouxe data de comentário: %v", it.Em)
			}
			if c.esperada == Aguardando {
				ultimo := c.comentarios[len(c.comentarios)-1]
				if it.Texto == "" || it.Autor == "" {
					t.Errorf("a fila não diz quem escreveu nem o quê: %+v", it)
				}
				if !ultimo.Sistema && it.Autor != ultimo.Autor {
					t.Errorf("autor = %q, esperado %q", it.Autor, ultimo.Autor)
				}
			}
		})
	}
}

func TestRespostasIgnoraIssueFechada(t *testing.T) {
	tu := turmaComDevolutivas()
	cli := clienteComRespostas(map[string][]gl.ComentarioIssue{
		chave(forkAna, 1): {{Autor: "grr20259001", Data: em(22, 9), Texto: "e a nota?"}},
	})
	// A listagem só traz issue aberta: sem a de Ana, ela está fechada.
	cli.issues[forkAna] = nil

	res := consultar(t, tu, cli)
	for _, it := range res.Itens {
		if it.GRR == "GRR20259001" {
			t.Fatalf("issue fechada continuou na fila: %+v", it)
		}
	}
	if res.Fechadas != 1 {
		t.Errorf("fechadas = %d, esperado 1", res.Fechadas)
	}
	if res.Aguardando != 0 {
		t.Errorf("aguardando = %d, esperado 0: a issue fechada não é fila", res.Aguardando)
	}
}

func TestRespostasOrdenaDoMaisAntigoParaOMaisRecente(t *testing.T) {
	tu := turmaComDevolutivas()
	cli := clienteComRespostas(map[string][]gl.ComentarioIssue{
		chave(forkAna, 1):  {{Autor: "grr20259001", Data: em(24, 8), Texto: "dúvida nova"}},
		chave(forkBeto, 1): {{Autor: "grr20259002", Data: em(21, 8), Texto: "dúvida antiga"}},
	})

	res := consultar(t, tu, cli)
	if len(res.Itens) != 2 {
		t.Fatalf("itens = %d, esperado 2", len(res.Itens))
	}
	if res.Itens[0].GRR != "GRR20259002" {
		t.Errorf("a fila começou por %s, e quem espera há mais tempo é GRR20259002",
			res.Itens[0].GRR)
	}
	if res.Aguardando != 2 {
		t.Errorf("aguardando = %d, esperado 2", res.Aguardando)
	}
}

func TestRespostasEntregaCompartilhadaSaiEmUmaLinha(t *testing.T) {
	tu := turmaComDevolutivas()
	// Os dois leem a mesma issue, que é o que a entrega em dupla produz.
	tu.Devolutivas[1].Projeto = forkAna
	tu.Devolutivas[1].URL = tu.Devolutivas[0].URL
	cli := clienteComRespostas(map[string][]gl.ComentarioIssue{
		chave(forkAna, 1): {{Autor: "grr20259002", Data: em(22, 9), Texto: "combinamos em dupla"}},
	})

	res := consultar(t, tu, cli)
	if len(res.Itens) != 1 {
		t.Fatalf("itens = %d, esperado 1: a issue é uma só", len(res.Itens))
	}
	if len(res.Itens[0].Equipe) != 1 {
		t.Fatalf("equipe = %v, esperado o colega junto", res.Itens[0].Equipe)
	}
	if nomes := res.Itens[0].Nomes(); nomes != "ANA SOUZA e BETO LIMA" {
		t.Errorf("nomes = %q", nomes)
	}
}

func TestRespostasNaoPublicaNada(t *testing.T) {
	tu := turmaComDevolutivas()
	cli := clienteComRespostas(map[string][]gl.ComentarioIssue{
		chave(forkAna, 1): {{Autor: "grr20259001", Data: em(22, 9), Texto: "dúvida"}},
	})

	consultar(t, tu, cli)
	if len(cli.criadas) > 0 || len(cli.comentada) > 0 {
		t.Fatalf("a consulta escreveu no GitLab: %d issue(s), %d comentário(s)",
			len(cli.criadas), len(cli.comentada))
	}
}

func TestRespostasFalhaEmUmaIssueNaoEsconderAsDemais(t *testing.T) {
	tu := turmaComDevolutivas()
	cli := clienteComRespostas(nil)
	cli.erroNotas = errors.New("limite de requisições")

	res := consultar(t, tu, cli)
	if len(res.Erros) != 2 {
		t.Fatalf("erros = %v, esperado um por issue", res.Erros)
	}
	if len(res.Itens) != 0 {
		t.Errorf("itens = %+v, esperado nenhum", res.Itens)
	}
}
