# IOBrasil · CNPJ

Consulta cadastral, busca de estabelecimentos e triagem de fornecedores em uma base local. A página de consulta, a API HTTP e as ferramentas de leitura MCP usam os mesmos dados. Os identificadores numéricos e alfanuméricos são tratados como texto.

## Experimentar sem baixar a base nacional

Com Go 1.25 ou posterior, na raiz deste repositório, execute

```powershell
go run ./cmd/server -demo
```

Abra [127.0.0.1:8080](http://127.0.0.1:8080). A demonstração cria 37 ZIPs fictícios, executa o importador e carrega exemplos de fontes complementares em um diretório temporário. O primeiro build pode baixar módulos Go. Nenhuma consulta da demonstração acessa os portais de dados. Encerre com `Ctrl+C`.

| Exemplo fictício | O que verificar |
| --- | --- |
| `00123456000149` | Matriz em São Paulo, com uma publicação de exemplo no PNCP |
| `00123456000220` | Filial no Rio de Janeiro, sem herdar o contrato da matriz |
| `12ABC34501DE35` | CNPJ alfanumérico e pesquisa pelo prefixo `ipe` |
| `12ABC34501DE36` | Dígito inválido, HTTP 400 |

## Consultar pela API

Em outra janela PowerShell, com a demonstração ativa, execute

```powershell
$base = 'http://127.0.0.1:8080'
Invoke-RestMethod "$base/readyz"
Invoke-RestMethod "$base/v1/cnpj/12ABC34501DE35"
Invoke-RestMethod "$base/v1/empresas?uf=SP&situacao=02&cnae=6201501&limite=5"
Invoke-RestMethod "$base/v1/cnpj/00123456000149/dossie"
$lote = @{ cnpjs = @('00123456000149', '00123456000220') } | ConvertTo-Json
Invoke-RestMethod "$base/v1/triagem" -Method Post -ContentType 'application/json' -Body $lote
```

| Rota | Uso |
| --- | --- |
| `GET /healthz` e `GET /readyz` | Processo ativo e disponibilidade da versão cadastral |
| [`GET /v1/cnpj/{cnpj}`](docs/consulta.md) | Situação, localização, atividade econômica, Simples/MEI e quadro societário |
| [`GET /v1/empresas`](docs/busca.md) | Combinações de filtros com paginação por cursor |
| [`GET /v1/cnpj/{cnpj}/dossie`](docs/triagem.md) | Evidências por fonte, competência e cobertura |
| [`POST /v1/triagem`](docs/triagem.md) | De 1 a 20 estabelecimentos distintos por solicitação, somente leitura |
| [`/mcp`](docs/mcp.md) | MCP Streamable HTTP com `consultar_cnpj` e `buscar_empresas` |

A API distingue CNPJ inválido (400), ausência na competência consultada (404) e fonte indisponível (503). Consulte a data de cada fonte. A ausência de ocorrências em um recorte não comprova regularidade fiscal ou cadastral.

## Carregar arquivos oficiais

O [coletor](https://github.com/iobrasil/files-crawler) é um repositório separado. Com as duas pastas lado a lado, execute a partir de `cnpj`. O comando sem `-listar` baixa todos os ZIPs do mês. Confira o espaço disponível para downloads, versões anteriores, índices e arquivos temporários. Use diretórios privados. Interrompa o processo se uma etapa retornar erro.

```powershell
Set-Location ../files-crawler
go run ./cmd/receita -listar
go run ./cmd/receita -listar -competencia 2026-12
go run ./cmd/receita -out ../coleta -competencia 2026-12
Set-Location ../cnpj
go run ./cmd/import -manifest ../coleta/latest.json -data ./data
go run ./cmd/server -data ./data
```

Para renovar a base, repita a coleta e a importação em outro terminal. Uma nova versão válida passa a atender as próximas consultas sem reiniciar o servidor. Se o conteúdo coincidir, o importador reconfere os arquivos e mantém o banco atual. [Leiaute, tratamento de erros, privacidade e retenção](docs/importacao.md) · [Validação com amostras oficiais](docs/amostra-receita.md).

Os complementos são independentes. Este exemplo adiciona uma página do PNCP com cobertura parcial.

```powershell
Set-Location ../files-crawler
go run ./cmd/complementos -fonte pncp -competencia 2026-07-01 -paginas 1 -out ../coleta/pncp.jsonl
Set-Location ../cnpj
go run ./cmd/enrich -input ../coleta/pncp.jsonl -data ./data
```

Para outras fontes, consulte o [catálogo dos adaptadores](https://github.com/iobrasil/files-crawler/blob/main/docs/fontes-complementares.md) e as [regras de triagem](docs/triagem.md).

## Acesso local

O servidor escuta somente em IPs de loopback. Para mudar a porta, acrescente `-addr 127.0.0.1:8090`. Por padrão a interface local dispensa login. Com `CNPJ_TOKEN` configurado, use um cliente que envie `Authorization: Bearer <token>` a cada requisição, exceto `/healthz`. O token deve ter 24 ou mais caracteres sem espaços. A página não guarda nem solicita credenciais.

O [MCP local](docs/mcp.md) foi testado pelo SDK. A publicação HTTPS e a homologação em um plugin pessoal no ChatGPT Work permanecem pendentes.

## Testes

```powershell
go mod verify
go test -count=1 ./...
go vet ./...
go build ./cmd/...
```

O teste opcional entre repositórios inicia um compartilhamento WebDAV de teste em loopback e processa uma página fictícia do PNCP. Verifica as duas execuções do coletor, reuso de arquivos e banco, importação, consulta e a distinção entre fornecedor e órgão contratante. Para reproduzi-lo, a partir de `cnpj`, execute

```powershell
$bin = (New-Item -ItemType Directory -Force ./bin).FullName
go -C ../files-crawler build -o "$bin/" ./cmd/...
$env:IOBRASIL_CRAWLER_BIN = $bin
go test -count=1 -v ./cmd/server
```

A CI também executa a suíte com `-race`. Para rodar esse modo localmente, use Go com CGO habilitado e um compilador C compatível.
