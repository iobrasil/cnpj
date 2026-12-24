# Busca de empresas por filtros cadastrais

`GET /v1/empresas` consulta a competência publicada no início da requisição. Em Go, use `search.Validate(f)` antes de abrir a base e `search.Find(ctx, snap, f)` com um snapshot aberto pelo `registry`. O chamador fecha o snapshot. A rota é registrada por `search.Register(mux, dir)`.

## Exemplos

Para encontrar estabelecimentos ativos em SP que declaram a atividade 6201501, use

```http
GET /v1/empresas?cnae=6201501&uf=SP&situacao=02&limite=20
```

Para listar os que abriram em julho de 2026 no município 7107, use

```http
GET /v1/empresas?uf=SP&municipio=7107&abertura_de=2026-07-01&abertura_ate=2026-07-31
```

O segundo exemplo inclui qualquer situação cadastral. Acrescente `&situacao=02` para considerar apenas ativos na competência consultada. Guarde os parâmetros, a origem, a competência e a versão do arquivo usado para reproduzir o levantamento.

## Filtros

Informe ao menos um filtro cadastral. Todos se aplicam ao mesmo estabelecimento e são combinados com **E**. Uma combinação válida sem correspondências devolve HTTP 200 com `itens: []` e `proximo: ""`. Use códigos como texto para preservar zeros à esquerda.

| Parâmetro | Regra |
| --- | --- |
| `nome` | Prefixo da razão social **ou** do nome fantasia. De 3 a 150 caracteres após normalizar espaços, acentos e caixa, até 600 bytes na entrada. Os caracteres `%` e `_` são literais. |
| `cnae` | Sete dígitos, sem pontuação. Considera a atividade principal e as secundárias declaradas pelo estabelecimento. |
| `uf` | Sigla de duas letras, aceita minúsculas e `EX` para exterior. |
| `municipio` | Quatro dígitos do domínio de municípios da Receita. O código IBGE de sete dígitos é rejeitado. |
| `situacao` | `01` nula, `02` ativa, `03` suspensa, `04` inapta ou `08` baixada. |
| `porte` | `00` não informado, `01` microempresa, `03` empresa de pequeno porte ou `05` demais. |
| `abertura_de`, `abertura_ate` | Datas válidas em `AAAA-MM-DD`, inclusive. Aceita um único extremo. Qualquer extremo exclui datas ausentes. |
| `limite` | De 1 a 100 por página, padrão 20. Em Go, zero significa omissão. |
| `apos` | Copie o valor de `proximo` da página anterior. Mantenha os mesmos filtros. O tamanho da página pode mudar. |

## Resultado e cobertura

Exemplo ilustrativo com dados fictícios e uma correspondência secundária

```json
{
  "itens": [
    {
      "cnpj": "00000001000200",
      "razao_social": "Ação Digital",
      "nome_fantasia": "Loja Norte",
      "tipo": "2",
      "situacao": "02",
      "porte": "01",
      "data_abertura": "2026-07-31",
      "cnae_principal": "4711302",
      "cnae_correspondencia": "secundario",
      "uf": "SP",
      "municipio": "6291"
    }
  ],
  "proximo": "",
  "origem": "https://example.org/base",
  "competencia": "2026-07"
}
```

Cada CNPJ completo aparece uma vez. Uma empresa pode ter matriz (`tipo=1`) e várias filiais (`tipo=2`). Todas compartilham razão social e porte pela raiz. Os demais critérios pertencem ao estabelecimento, inclusive a data de início da atividade. Uma filial nova pode pertencer a uma empresa antiga.

`cnae_principal` sempre contém o código principal cadastrado. Com o filtro `cnae`, o campo `cnae_correspondencia` indica `principal` ou `secundario`. A principal prevalece se o código constar nas duas listas. Coincidências nos dois nomes também geram um só item.

`origem` e `competencia` vêm do arquivo publicado, inclusive em páginas vazias. A busca descreve os dados disponíveis nessa carga. O filtro de abertura seleciona estabelecimentos pela data cadastral. Ele não recupera a situação histórica na data de abertura. Alterações posteriores à competência podem estar ausentes.

A busca usa somente os nomes preservados na [importação](importacao.md). Para as naturezas jurídicas `4120`, `4138` e `4146`, a carga omite razão social, nome fantasia e suas chaves de busca. Esses estabelecimentos podem aparecer nos outros filtros com nomes vazios.

## Paginação, índices e limites

A primeira linha aplicável define a ordem crescente. O CNPJ completo desempata em ordem textual, inclusive para identificadores alfanuméricos. Os demais filtros restringem o resultado sem mudar a ordem.

| Filtro presente | Ordem | Índices do registry |
| --- | --- | --- |
| Nome | Chave normalizada do nome correspondente, CNPJ. A razão social tem preferência quando ambos coincidem. | `companies_name`, `establishments_root`, `establishments_trade` |
| CNAE | CNPJ | `establishments_cnae`, `secondary_cnaes_code` |
| Município | CNPJ | `establishments_city` ou `establishments_uf_city` com UF |
| Abertura | Data, CNPJ | `establishments_opened` |
| UF | Município, CNPJ | `establishments_uf_city` |
| Situação | CNPJ | `establishments_status` |
| Porte | Raiz, CNPJ | `companies_size`, `establishments_root` |

Cada página usa uma comparação estrita com a última chave entregue. O servidor solicita até `limite + 1` linhas, sem contagem total ou `OFFSET`. O fim é indicado por `proximo` vazio. O cursor em base64url identifica posição, filtros normalizados e versão do arquivo. É opaco para o cliente e não é uma credencial. Se a base for republicada, mesmo na mesma competência, reinicie sem `apos`.

Os valores são parâmetros SQL. A consulta por prefixo usa intervalos nas chaves de busca. Os ramos de nome e CNAE usam `UNION ALL` com exclusão de duplicatas pelos predicados. Nome combinado com CNAE verifica as atividades secundárias pela chave primária `(cnpj, cnae)`. Os índices são referenciados explicitamente por nome em `query.go`. Atualize as referências e os testes de plano ao alterar o esquema.

O limite de linhas não restringe sozinho os candidatos examinados. Combinações seletivas sobre prefixos ou atividades comuns podem exigir muitas leituras. A busca no SQLite tem prazo de 3 segundos por página e respeita prazos menores do chamador. Em caso de falha, refine os filtros. Não há página parcial.

* HTTP 400, `erro=filtros_invalidos`, para entrada inválida, parâmetros vazios, repetidos ou desconhecidos, consulta acima de 8192 bytes, cursor acima de 4096 bytes ou incompatível.
* HTTP 503, `erro=fonte_indisponivel`, para falhas de abertura, leitura ou tempo excedido. O JSON de erro inclui `mensagem`.

## Verificação local

Na raiz de `cnpj`, execute `go test -count=1 -cover -v ./internal/search`. Os testes publicam dados sintéticos em diretórios temporários pelo `registry`, percorrem páginas de um item, exercitam a rota HTTP, simulam republicação e inspecionam os índices com `EXPLAIN QUERY PLAN`.

Na amostra de quatro empresas e cinco estabelecimentos, a busca de fornecedores ativos em SP encontra três estabelecimentos, dois pelo CNAE principal e um pelo secundário. A consulta de julho em 7107 encontra dois estabelecimentos abertos no mesmo dia. Os testes de plano cobrem a primeira página e a continuação de oito combinações. O SQLite pode ordenar temporariamente os empates de razão social e de raiz no filtro de porte. Para dimensionar o serviço, meça latência e concorrência com uma competência completa.
