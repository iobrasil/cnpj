# Consulta exata por CNPJ e dossiê cadastral

O servidor expõe `GET /v1/cnpj/{cnpj}` com resposta JSON em UTF-8. A consulta usa a competência local publicada pelo importador. Cada requisição abre a versão indicada por `CURRENT` e lê todos os campos dessa mesma versão.

## Como consultar

Informe o CNPJ completo como **texto**. Use 12 caracteres alfanuméricos e dois dígitos verificadores numéricos. Letras minúsculas são aceitas. Para usar a máscara, codifique a barra como `%2F` no segmento da URL. Prefira o formato compacto se o proxy decodificar barras antes de encaminhar a requisição.

Na raiz de `cnpj`, inicie o servidor com `go run ./cmd/server -data .\data`, ajustando o diretório para a base importada. Em outro terminal PowerShell, use os exemplos abaixo com identificadores de teste ou substitua-os por CNPJs da sua base.

```powershell
$base = 'http://127.0.0.1:8080'
Invoke-RestMethod "$base/v1/cnpj/00000000000191"
Invoke-RestMethod "$base/v1/cnpj/12ABC34501DE35"
Invoke-RestMethod "$base/v1/cnpj/12.abc.345%2F01de-35"
```

Se o servidor exigir autenticação, acrescente `-Headers @{ Authorization = "Bearer $env:CNPJ_TOKEN" }` com o token do cliente nessa variável de ambiente.

### Exemplo de resposta 200 com dados fictícios

```json
{
  "cnpj": "00000000000191",
  "razao_social": "Exemplo Ltda",
  "nome_fantasia": "Sede",
  "tipo": "1",
  "tipo_descricao": "Matriz",
  "data_abertura": "2019-01-02",
  "situacao": "02",
  "situacao_descricao": "Ativa",
  "data_situacao": "2020-01-02",
  "motivo_situacao": "00",
  "motivo_situacao_descricao": "",
  "situacao_especial": "",
  "data_situacao_especial": "",
  "cnae_principal": "6201501",
  "cnae_principal_descricao": "Desenvolvimento de programas sob encomenda",
  "cnaes_secundarios": [
    {"codigo": "0111301", "descricao": ""},
    {"codigo": "6204000", "descricao": "Consultoria em tecnologia da informação"}
  ],
  "municipio": "7107",
  "municipio_descricao": "São Paulo",
  "uf": "SP",
  "cidade_exterior": "",
  "pais": "",
  "pais_descricao": "",
  "natureza_juridica": "2062",
  "natureza_juridica_descricao": "Sociedade empresária limitada",
  "porte": "03",
  "porte_descricao": "Empresa de pequeno porte",
  "capital_social": "1200,00",
  "simples": {
    "optante": true,
    "data_opcao": "2020-02-01",
    "data_exclusao": "",
    "mei": false,
    "data_opcao_mei": "",
    "data_exclusao_mei": "2023-12-31"
  },
  "socios": [
    {
      "tipo": "1", "tipo_descricao": "Pessoa jurídica",
      "razao_social": "Exemplo Alfa", "documento": "12.ABC.345/01DE-35",
      "qualificacao": "22", "qualificacao_descricao": "Sócio", "data_entrada": "2021-01-01"
    },
    {
      "tipo": "2", "tipo_descricao": "Pessoa física", "documento": "***000001**",
      "qualificacao": "22", "qualificacao_descricao": "Sócio", "data_entrada": "2022-01-01"
    },
    {
      "tipo": "3", "tipo_descricao": "Estrangeiro",
      "qualificacao": "99", "qualificacao_descricao": "", "data_entrada": ""
    }
  ],
  "origem": "https://example.org/2026-07",
  "competencia": "2026-07"
}
```

## Conferência de fornecedor

Confira o CNPJ completo e a razão social do documento recebido. O campo `tipo` identifica a matriz (`1`) ou filial (`2`). O serviço nunca substitui uma filial ausente por outro estabelecimento da mesma raiz.

| Pergunta | Campos para conferir |
| --- | --- |
| Qual atividade está registrada? | `cnae_principal`, `cnae_principal_descricao` e `cnaes_secundarios` do estabelecimento. |
| Qual a situação cadastral? | `situacao`, `situacao_descricao`, `data_situacao`, motivo e situação especial. Os códigos são 01 nula, 02 ativa, 03 suspensa, 04 inapta e 08 baixada. |
| Onde fica o estabelecimento? | `municipio` é o código da Receita. Use `municipio_descricao` com `uf` ou, no exterior, `cidade_exterior` e `pais_descricao`. |

A empresa compartilha razão social, natureza jurídica, porte, capital social, Simples/MEI e quadro societário entre estabelecimentos da mesma raiz. O capital é texto conforme a carga. As datas seguem `AAAA-MM-DD`. A competência usa `AAAA-MM`. Códigos permanecem em texto, inclusive quando não há descrição disponível.

- Campos textuais sem informação usam `""`. Listas sem linhas usam `[]`. Uma lista vazia indica ausência de dados na versão consultada.
- `simples: null` indica falta da linha de regime. Dentro de `simples`, os indicadores usam `true` para S, `false` para N e `null` para outra indicação ou campo vazio.
- Em `socios`, somente uma pessoa jurídica com CNPJ válido pode trazer razão social e documento empresarial. Para pessoa física, somente o documento já mascarado no padrão da Receita pode aparecer, preservado como recebido. O serviço omite nomes de pessoas físicas, representantes, faixa etária e identidades de tipo desconhecido ou estrangeiro.
- `origem` e `competencia` identificam a carga da Receita para todo o dossiê básico. A situação ativa, por si só, não comprova regularidade fiscal ou ausência de sanções. Na [triagem complementar](triagem.md), confira separadamente origem, cobertura e competência de cada fonte.

Referência dos códigos e máscaras no [leiaute de dados abertos do CNPJ da Receita Federal](https://www.gov.br/receitafederal/dados/cnpj-metadados.pdf).

## Erros da consulta

| HTTP | `erro` | Quando ocorre |
| --- | --- | --- |
| 400 | `cnpj_invalido` | Formato ou dígitos verificadores inválidos. A validação ocorre antes de abrir a base. |
| 404 | `nao_encontrado` | Identificador válido, sem estabelecimento correspondente na versão lida. |
| 503 | `fonte_indisponivel` | Falha ao abrir ou ler a base, inclusive ao consultar as tabelas auxiliares. |

```json
{"erro":"nao_encontrado","mensagem":"CNPJ não encontrado na competência consultada.","origem":"https://example.org/2026-07","competencia":"2026-07"}
```

## Integração e testes

`lookup.Register(mux, dir)` registra a rota. Para reutilização em Go, abra uma versão com `registry.Open(ctx, dir)`, programe `defer snap.Close()` após verificar o erro e invoque `lookup.Get(ctx, snap, raw)`. Use `errors.Is` com `registry.ErrInvalid`, `registry.ErrNotFound` e `registry.ErrUnavailable`. Valide a entrada antes de abrir a base caso o chamador também seja responsável pelo transporte.

Execute os testes na raiz do repositório `cnpj`, com as dependências Go disponíveis.

```powershell
go test -mod=readonly -count=1 -cover ./internal/lookup
go vet -mod=readonly ./internal/lookup
```

Os testes usam SQLite em diretórios temporários, publicação real de versões reduzidas e requisições locais via `httptest`. Não exigem baixar a base nacional.
