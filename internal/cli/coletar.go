package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/alexkutzke/gitlab-classroom/internal/acoes"
	"github.com/alexkutzke/gitlab-classroom/internal/coleta"
	"github.com/alexkutzke/gitlab-classroom/internal/relatorio"
	"github.com/alexkutzke/gitlab-classroom/internal/turma"
)

func cmdColetar() *cobra.Command {
	var ids []string
	var dryRun, detalhado bool

	c := &cobra.Command{
		Use:   "coletar",
		Short: "Percorre o GitLab e classifica a entrega de cada aluno",
		Long: "Para cada aluno e cada exercício, localiza o fork, separa os commits do\n" +
			"aluno dos que vieram do repositório-modelo e decide a situação da entrega\n" +
			"pelo commit mais recente até o prazo.\n\n" +
			"Sem --exercicio, coleta todos os exercícios ativos. A coleta regrava as\n" +
			"entregas dos exercícios coletados e nunca toca nas notas lançadas.",
		Example: "  classroom coletar\n" +
			"  classroom coletar --exercicio html\n" +
			"  classroom coletar --exercicio html --exercicio prepare --detalhado",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, t, err := abrir()
			if err != nil {
				return err
			}

			exercicios, err := acoes.EscolherExercicios(t, ids)
			if err != nil {
				return err
			}

			cli, err := cliente(t.Config)
			if err != nil {
				return err
			}
			res, err := acoes.Coletar(cmd.Context(), t, cli, exercicios, progressoTerminal())
			if err != nil {
				return err
			}
			limparProgresso()
			relatarEquipes(t, exercicios)
			relatarDesconhecidos(res.Desconhecidos)
			relatarFalhas(res)
			relatarRegressoes(res.Regressoes)

			for _, e := range exercicios {
				entregas := t.EntregasDoExercicio(e.ID)
				if detalhado {
					relatorio.Entregas(os.Stdout, t, e, t.Ativos(), entregas)
					fmt.Println()
					continue
				}
				fmt.Printf("%s  prazo %s\n  ", e.ID, e.Prazo.String())
				relatorio.Resumo(os.Stdout, entregas)
			}

			if dryRun {
				fmt.Println("\nNada foi gravado (--dry-run).")
				return nil
			}
			return s.Gravar(t)
		},
	}
	c.Flags().StringArrayVar(&ids, "exercicio", nil, "exercício a coletar (repetível; padrão: todos os ativos)")
	c.Flags().BoolVar(&detalhado, "detalhado", false, "listar aluno a aluno em vez do resumo")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "mostrar o resultado sem gravar")
	return c
}

// relatarEquipes avisa quais entregas são de mais de um aluno, porque isso
// muda o que o professor vai abrir e quantas notas vai lançar.
func relatarEquipes(t *turma.Turma, exercicios []turma.Exercicio) {
	for _, e := range exercicios {
		vinculos := t.VinculosEmOrdem(e.ID)
		if len(vinculos) == 0 {
			continue
		}
		fmt.Printf("Entregas compartilhadas em %s:\n", e.ID)
		for _, v := range vinculos {
			integrante, _ := t.AlunoPorGRR(v.GRR)
			dono, _ := t.AlunoPorGRR(v.Dono)
			marca := ""
			if v.Origem == turma.VinculoManual {
				marca = " (cadastrada à mão)"
			}
			fmt.Printf("  %s entregou no fork de %s%s\n",
				nomeOuGRR(integrante, v.GRR), nomeOuGRR(dono, v.Dono), marca)
		}
	}
}

// relatarDesconhecidos avisa dos membros de fork que não casam com aluno
// nenhum. Cada um é uma entrega em dupla que ficou sem dono, e o aviso é a
// única chance de o professor perceber antes de publicar o relatório.
func relatarDesconhecidos(ds []coleta.MembroDesconhecido) {
	if len(ds) == 0 {
		return
	}
	avisar("%d membro(s) de fork sem correspondência no cadastro. "+
		"Veja `classroom equipes desconhecidos`.", len(ds))
}

// relatarFalhas avisa das consultas que não responderam.
//
// Elas não são veredito sobre aluno nenhum: as linhas que dependiam delas
// ficaram como estavam, e recoletar costuma resolver. Sem o aviso, o professor
// não teria como distinguir uma coleta inteira de uma coleta pela metade.
func relatarFalhas(res acoes.ResumoColeta) {
	if res.Falhas.Vazio() {
		return
	}
	avisar("\n%d consulta(s) ao GitLab não responderam. Recoletar costuma resolver.", res.Falhas.Total())
	for _, f := range res.Falhas.Alunos {
		avisar("  grupo de %s (%s) não apurado: %s", f.Nome, f.GRR, f.Erro)
	}
	for _, f := range res.Falhas.Equipes {
		alvo := f.Projeto
		if alvo == "" {
			alvo = f.Grupo
		}
		avisar("  membros de %s (fork de %s) não lidos: %s", alvo, f.DonoNome, f.Erro)
	}
	if res.Preservadas > 0 {
		avisar("  %d entrega(s) mantida(s) como estavam, em vez de apuradas às cegas.", res.Preservadas)
	}
}

// relatarRegressoes lista o que piorou desde a coleta anterior. Quase toda
// piora vira e-mail de aluno, e o professor precisa vê-la antes de publicar a
// tabela de entregas no material.
func relatarRegressoes(rs []acoes.Regressao) {
	if len(rs) == 0 {
		return
	}
	avisar("\n%d entrega(s) pioraram desde a coleta anterior:", len(rs))
	for _, r := range rs {
		avisar("  %s", r.Descricao())
	}
}

func nomeOuGRR(a *turma.Aluno, grr string) string {
	if a == nil {
		return grr
	}
	return a.Nome
}
