package gitlab

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Os testes daqui sobem um servidor local que imita as rotas da API. Nenhum
// deles toca o gitlab.com, que continua sendo a regra da aplicação inteira.
//
// A camada de API não tinha teste nenhum, e a paginação era uma das hipóteses
// levantadas para a entrega em dupla que sumia entre coletas.

// servidorPaginado devolve duas páginas para a rota informada, no formato que
// a biblioteca lê: o cabeçalho X-Next-Page vazio encerra a varredura.
func servidorPaginado(t *testing.T, rota string, paginas []string) *httptest.Server {
	t.Helper()
	var pedidos []string

	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, rota) {
			t.Errorf("rota inesperada: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		pedidos = append(pedidos, r.URL.RawQuery)

		pagina := 1
		if p := r.URL.Query().Get("page"); p != "" {
			fmt.Sscanf(p, "%d", &pagina)
		}
		if pagina < 1 || pagina > len(paginas) {
			t.Errorf("página fora da faixa: %d", pagina)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if pagina < len(paginas) {
			w.Header().Set("X-Next-Page", fmt.Sprint(pagina+1))
		} else {
			w.Header().Set("X-Next-Page", "")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, paginas[pagina-1])
	}))
	t.Cleanup(s.Close)
	return s
}

func clienteDeTeste(t *testing.T, url string) Cliente {
	t.Helper()
	c, err := Novo(url, "token-de-teste")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Fork com mais membros do que cabem numa página não pode perder ninguém: o
// integrante que ficasse na segunda página sumiria da entrega em dupla, e a
// gravação apagaria o vínculo dele.
func TestMembrosVarreTodasAsPaginas(t *testing.T) {
	s := servidorPaginado(t, "/members/all", []string{
		`[{"username":"grr20259001","name":"Ana Souza","access_level":50}]`,
		`[{"username":"grr20259002","name":"Bruno Lima","access_level":30}]`,
	})

	ms, err := clienteDeTeste(t, s.URL).Membros("grupo/fork")
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 {
		t.Fatalf("membros = %+v, queria os dois", ms)
	}
	if ms[0].Usuario != "grr20259001" || ms[1].Usuario != "grr20259002" {
		t.Errorf("membros = %+v, fora de ordem ou incompletos", ms)
	}
	if ms[1].Nome != "Bruno Lima" || ms[1].NivelAcesso != 30 {
		t.Errorf("membro da segunda página veio incompleto: %+v", ms[1])
	}
}

// Erro na segunda página não pode passar por lista curta: uma dupla cujo
// segundo integrante estivesse lá sumiria em silêncio.
func TestMembrosDevolveErroDePaginaIntermediaria(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("X-Next-Page", "2")
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `[{"username":"grr20259001","access_level":50}]`)
	}))
	defer s.Close()

	ms, err := clienteDeTeste(t, s.URL).Membros("grupo/fork")
	if err == nil {
		t.Fatalf("erro = nil, queria a falha da segunda página; membros = %+v", ms)
	}
	if !strings.Contains(err.Error(), "limite de requisições") {
		t.Errorf("erro = %v, queria a explicação do 429", err)
	}
}

// Projeto sem membros responde lista vazia, e isso é resposta, não falha.
func TestMembrosSemNinguem(t *testing.T) {
	s := servidorPaginado(t, "/members/all", []string{`[]`})

	ms, err := clienteDeTeste(t, s.URL).Membros("grupo/fork")
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 0 {
		t.Errorf("membros = %+v, queria nenhum", ms)
	}
}
