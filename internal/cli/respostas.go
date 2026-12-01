package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/alexkutzke/gitlab-classroom/internal/acoes"
	"github.com/alexkutzke/gitlab-classroom/internal/turma"
)

// consultarRespostas lê as issues publicadas e mostra a fila de quem comentou
// e continua esperando o professor.
//
// Sem exercício, a varredura pega tudo o que já foi publicado, o que custa uma
// requisição por issue. Depois de publicar uma rodada, o uso esperado é com
// --exercicio.
func consultarRespostas(cmd *cobra.Command, t *turma.Turma, ids, grrs []string, todas, texto bool) error {
	if len(t.Devolutivas) == 0 {
		fmt.Println("Nenhuma devolutiva publicada, então não há issue para consultar.")
		return nil
	}
	var exercicios []turma.Exercicio
	if len(ids) > 0 {
		es, err := acoes.EscolherExercicios(t, ids)
		if err != nil {
			return err
		}
		exercicios = es
	}
	cli, err := cliente(t.Config)
	if err != nil {
		return err
	}

	res, erroConsulta := acoes.Respostas(cmd.Context(), t, cli, exercicios,
		acoes.OpcoesRespostas{GRRs: grrs}, progressoTerminal())
	limparProgresso()
	relatarRespostas(os.Stdout, res, time.Now(), todas, texto)
	return erroConsulta
}

// situacoesVisiveis é a ordem das seções com --todas. A fila vem primeiro
// porque é a única que pede trabalho.
var situacoesVisiveis = []acoes.SituacaoResposta{
	acoes.Aguardando, acoes.SemResposta, acoes.Respondida,
}

// rotuloSituacao nomeia a seção de cada situação.
var rotuloSituacao = map[acoes.SituacaoResposta]string{
	acoes.Aguardando:  "aguardando resposta",
	acoes.SemResposta: "sem resposta do aluno",
	acoes.Respondida:  "respondidas",
}

// relatarRespostas imprime a consulta. Sem todas, sai só a fila de quem
// espera; com ela, as três situações, cada uma em sua seção.
func relatarRespostas(w io.Writer, res acoes.ResumoRespostas, agora time.Time, todas, texto bool) {
	mostradas := 0
	for _, exercicio := range exerciciosDasRespostas(res.Itens) {
		cabecalho := false
		for _, s := range situacoesVisiveis {
			if !todas && s != acoes.Aguardando {
				continue
			}
			itens := filtrarRespostas(res.Itens, exercicio, s)
			if len(itens) == 0 {
				continue
			}
			if !cabecalho {
				fmt.Fprintln(w)
				fmt.Fprintln(w, tituloDoExercicio(itens[0]))
				cabecalho = true
			}
			if todas {
				fmt.Fprintf(w, "\n  %s\n", rotuloSituacao[s])
			}
			mostradas += len(itens)
			if texto {
				for _, it := range itens {
					fmt.Fprintln(w, blocoResposta(it, agora))
				}
				continue
			}
			imprimirTabelaRespostas(w, itens, agora)
		}
	}

	if mostradas == 0 {
		fmt.Fprintln(w)
		if todas {
			fmt.Fprintln(w, "Nenhuma issue aberta entre as devolutivas publicadas.")
		} else {
			fmt.Fprintln(w, "Ninguém esperando resposta.")
		}
	}

	fmt.Fprintln(w)
	fmt.Fprintf(w, "%d aguardando resposta, %d respondidas, %d sem resposta do aluno.\n",
		res.Aguardando, res.Respondidas, res.SemResposta)
	if res.Fechadas > 0 {
		fmt.Fprintf(w, "%d issue(s) fechada(s) ficaram de fora.\n", res.Fechadas)
	}
	for _, e := range res.Erros {
		avisar("  %s", e)
	}
}

// imprimirTabelaRespostas escreve uma linha por issue, com o começo do que o
// aluno escreveu.
//
// A seção sem resposta sai só com os nomes: as colunas de data e de trecho
// existem para descrever um comentário que ali não há.
func imprimirTabelaRespostas(w io.Writer, itens []acoes.ItemResposta, agora time.Time) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if semComentario(itens) {
		for _, it := range itens {
			fmt.Fprintf(tw, "  %s\t%s #%d\n", it.Nomes(), it.Projeto, it.Issue)
		}
		tw.Flush()
		return
	}
	fmt.Fprintln(tw, "  ALUNO\tCOMENTOU EM\tHÁ\tCOMENTÁRIO")
	for _, it := range itens {
		quando, ha, trecho := "", "", ""
		if !it.Em.IsZero() {
			quando = it.Em.Format("02/01 15:04")
			ha = desde(it.Em, agora)
			trecho = fmt.Sprintf("%q", primeiraLinha(it.Texto, larguraTrecho))
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", it.Nomes(), quando, ha, trecho)
	}
	tw.Flush()
}

func semComentario(itens []acoes.ItemResposta) bool {
	for _, it := range itens {
		if !it.Em.IsZero() {
			return false
		}
	}
	return true
}

// blocoResposta mostra o comentário inteiro do aluno, com o link da issue, no
// mesmo formato que --texto usa na publicação.
func blocoResposta(it acoes.ItemResposta, agora time.Time) string {
	var b strings.Builder
	b.WriteString(strings.Repeat("─", larguraDevolutiva) + "\n")
	fmt.Fprintf(&b, "%s  %s\n", it.Nomes(), it.GRR)
	fmt.Fprintf(&b, "%s #%d\n", it.Projeto, it.Issue)
	if it.URL != "" {
		fmt.Fprintf(&b, "%s\n", it.URL)
	}
	if it.Em.IsZero() {
		fmt.Fprintf(&b, "\n%s\n", rotuloSituacao[it.Situacao])
		return b.String()
	}
	fmt.Fprintf(&b, "\n%s, por %s, em %s (%s)\n\n",
		rotuloSituacao[it.Situacao], it.Autor, it.Em.Format("02/01 15:04"), desde(it.Em, agora))
	b.WriteString(quebrar(it.Texto, larguraTexto))
	return b.String()
}

// larguraTrecho corta o comentário na tabela. O texto inteiro sai com --texto.
const larguraTrecho = 60

// exerciciosDasRespostas devolve os exercícios na ordem em que a consulta os
// entregou, que já é a do cadastro.
func exerciciosDasRespostas(itens []acoes.ItemResposta) []string {
	var out []string
	visto := map[string]bool{}
	for _, it := range itens {
		if visto[it.Exercicio] {
			continue
		}
		visto[it.Exercicio] = true
		out = append(out, it.Exercicio)
	}
	return out
}

func filtrarRespostas(itens []acoes.ItemResposta, exercicio string, s acoes.SituacaoResposta) []acoes.ItemResposta {
	var out []acoes.ItemResposta
	for _, it := range itens {
		if it.Exercicio == exercicio && it.Situacao == s {
			out = append(out, it)
		}
	}
	return out
}

func tituloDoExercicio(it acoes.ItemResposta) string {
	if it.TituloExercicio == "" {
		return it.Exercicio
	}
	return it.Exercicio + "  " + it.TituloExercicio
}

// primeiraLinha resume o comentário: a primeira linha com texto, cortada.
func primeiraLinha(texto string, largura int) string {
	for _, l := range strings.Split(texto, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		r := []rune(l)
		if len(r) > largura {
			return string(r[:largura]) + "..."
		}
		return l
	}
	return ""
}

// desde diz há quanto tempo o aluno escreveu, que é o que ordena a fila.
func desde(em, agora time.Time) string {
	d := agora.Sub(em)
	switch {
	case d < time.Minute:
		return "agora"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	case d < 48*time.Hour:
		return "1 dia"
	}
	return fmt.Sprintf("%d dias", int(d.Hours()/24))
}
