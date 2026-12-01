package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/alexkutzke/gitlab-classroom/internal/acoes"
)

func resumoDeRespostas() (acoes.ResumoRespostas, time.Time) {
	agora := time.Date(2026, time.September, 24, 22, 0, 0, 0, time.Local)
	res := acoes.ResumoRespostas{
		Itens: []acoes.ItemResposta{
			{Exercicio: "html", TituloExercicio: "HTML e CSS", GRR: "GRR20259001",
				Nome: "ANA SOUZA", Projeto: "grupo/ana", Issue: 1,
				Situacao: acoes.Aguardando, Autor: "grr20259001",
				Em:    agora.Add(-25 * time.Hour),
				Texto: "professor, o bloco 3 eu fiz mas não subiu junto"},
			{Exercicio: "html", TituloExercicio: "HTML e CSS", GRR: "GRR20259002",
				Nome: "BETO LIMA", Projeto: "grupo/beto", Issue: 1,
				Situacao: acoes.Respondida, Autor: "grr20259002",
				Em: agora.Add(-3 * time.Hour), Texto: "entendi, obrigado"},
			{Exercicio: "html", TituloExercicio: "HTML e CSS", GRR: "GRR20259003",
				Nome: "CARLA DIAS", Projeto: "grupo/carla", Issue: 2,
				Situacao: acoes.SemResposta},
		},
		Aguardando: 1, Respondidas: 1, SemResposta: 1,
	}
	return res, agora
}

func TestRelatarRespostasMostraSoAFila(t *testing.T) {
	res, agora := resumoDeRespostas()
	var b bytes.Buffer
	relatarRespostas(&b, res, agora, false, false)
	saida := b.String()

	if !strings.Contains(saida, "ANA SOUZA") {
		t.Errorf("quem espera resposta ficou de fora:\n%s", saida)
	}
	for _, fora := range []string{"BETO LIMA", "CARLA DIAS"} {
		if strings.Contains(saida, fora) {
			t.Errorf("%s apareceu sem --todas, e a saída padrão é só a fila:\n%s", fora, saida)
		}
	}
	if !strings.Contains(saida, "html  HTML e CSS") {
		t.Errorf("cabeçalho do exercício ausente:\n%s", saida)
	}
	if !strings.Contains(saida, "1 dia") {
		t.Errorf("a saída não diz há quanto tempo o aluno espera:\n%s", saida)
	}
	if !strings.Contains(saida, "1 aguardando resposta, 1 respondidas, 1 sem resposta do aluno.") {
		t.Errorf("contagem final ausente:\n%s", saida)
	}
}

func TestRelatarRespostasComTodasTrazAsTresSecoes(t *testing.T) {
	res, agora := resumoDeRespostas()
	var b bytes.Buffer
	relatarRespostas(&b, res, agora, true, false)
	saida := b.String()

	for _, secao := range []string{"aguardando resposta", "sem resposta do aluno", "respondidas"} {
		if !strings.Contains(saida, "  "+secao+"\n") {
			t.Errorf("seção %q ausente:\n%s", secao, saida)
		}
	}
	for _, nome := range []string{"ANA SOUZA", "BETO LIMA", "CARLA DIAS"} {
		if !strings.Contains(saida, nome) {
			t.Errorf("%s ficou de fora com --todas:\n%s", nome, saida)
		}
	}
}

func TestRelatarRespostasComTextoMostraOComentarioInteiro(t *testing.T) {
	res, agora := resumoDeRespostas()
	var b bytes.Buffer
	relatarRespostas(&b, res, agora, false, true)
	saida := b.String()

	if !strings.Contains(saida, "professor, o bloco 3 eu fiz mas não subiu junto") {
		t.Errorf("o comentário do aluno saiu cortado:\n%s", saida)
	}
	if !strings.Contains(saida, "grupo/ana #1") {
		t.Errorf("o bloco não diz em que issue a conversa está:\n%s", saida)
	}
}

func TestRespostasRecusaPublicacaoJunto(t *testing.T) {
	for _, flag := range []string{"--aplicar", "--confirmar", "--refazer"} {
		c := cmdDevolutiva()
		c.SetOut(io.Discard)
		c.SetErr(io.Discard)
		c.SetArgs([]string{"--respostas", flag})

		err := c.Execute()
		if err == nil {
			t.Fatalf("--respostas %s foi aceito, e consulta não publica nada", flag)
		}
		if !strings.Contains(err.Error(), "--respostas") {
			t.Errorf("--respostas %s: o erro não explica a recusa: %v", flag, err)
		}
	}
}

func TestPrimeiraLinhaCortaOComentario(t *testing.T) {
	longo := strings.Repeat("a", larguraTrecho+10)
	if got := primeiraLinha("\n\n"+longo+"\nresto", larguraTrecho); got != strings.Repeat("a", larguraTrecho)+"..." {
		t.Errorf("trecho = %q", got)
	}
	if got := primeiraLinha("uma linha só", larguraTrecho); got != "uma linha só" {
		t.Errorf("trecho = %q", got)
	}
}

func TestDesdeDizOTempoEmUnidadeLegivel(t *testing.T) {
	agora := time.Date(2026, time.September, 24, 22, 0, 0, 0, time.Local)
	casos := []struct {
		atras    time.Duration
		esperado string
	}{
		{30 * time.Second, "agora"},
		{45 * time.Minute, "45 min"},
		{7 * time.Hour, "7 h"},
		{25 * time.Hour, "1 dia"},
		{72 * time.Hour, "3 dias"},
	}
	for _, c := range casos {
		if got := desde(agora.Add(-c.atras), agora); got != c.esperado {
			t.Errorf("desde(%v) = %q, esperado %q", c.atras, got, c.esperado)
		}
	}
}
