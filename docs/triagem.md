# Dossiê e triagem por estabelecimento

A consulta responde **o que a carga local contém para o CNPJ informado**. Um registro no PNCP pode ser um contrato. Uma inscrição na PGFN pode ter diferentes situações. A ausência em qualquer recorte não demonstra regularidade. Para comprovação fiscal use o [serviço oficial de certidões](https://www.gov.br/pt-br/servicos/emitir-certidao-de-regularidade-fiscal-perante-a-fazenda-nacional).

## Operação

Execute no repositório `cnpj`, apontando `-data` para o mesmo diretório do servidor. O [coletor de fontes complementares](https://github.com/iobrasil/files-crawler/blob/main/docs/fontes-complementares.md) entrega um arquivo JSON Lines por fonte. O servidor registra as duas rotas com `screening.Register(mux, dir)`. As consultas usam apenas arquivos locais.

```sh
go run ./cmd/enrich -input ceis.jsonl -data ./dados
go test -count=1 ./internal/screening ./cmd/enrich
go vet ./internal/screening ./cmd/enrich
```

Exemplo fictício de `ceis.jsonl` para um diretório de testes isolado. Os identificadores de teste servem apenas para exercitar a validação. Não use esta amostra como evidência real.

```jsonl
{"fonte":"ceis","origem":"https://example.org/ceis","competencia":"2026-07-31","coletado_em":"2026-08-01T00:00:00Z","cobertura":"parcial","escopo":"Amostra sintética de PJ"}
{"cnpj":"12ABC34501DE35","referencia":"registro-123","situacao":"Exemplo sintético","url":"https://example.org/123"}
```

- A primeira linha declara a fonte, URL de origem, competência (`AAAA-MM`, `AAAA-MM-DD` ou `AAAA-Q1` a `AAAA-Q4`), coleta em RFC 3339, cobertura e escopo. `completa` se refere só ao escopo declarado. `parcial` pode representar um único dia, lote ou subconjunto.
- A carga substitui o recorte anterior da **mesma fonte**, inclusive quando parcial ou sem linhas. Não concatene os lotes da União por importações sucessivas. Para SIDA e previdenciário juntos gere um arquivo consolidado no coletor. PNCP não acumula histórico de dias.
- A importação percorre o arquivo UTF-8 em fluxo, até 32 GiB e linhas menores que 16 KiB. Verifica campos, CNPJ e dígitos, rejeita caracteres de controle, padrões comuns de CPF e e-mail e URLs com credenciais ou chaves usuais de segredo. Aceita `descricao` no intercâmbio, mas não a grava nem a publica. `url` é opcional. A validação não autentica arquivos, não detecta todo dado pessoal ou segredo e não prova completude. Aceite somente publicações finais do coletor confiável, com referências públicas e rótulos revisados. A interrupção na fronteira de uma linha pode produzir JSONL aparentemente válido.
- `screening.sqlite` é independente de `CURRENT` e da Receita. O índice e a deduplicação usam fonte, CNPJ normalizado, referência, situação e URL. A publicação é transacional em WAL, com um escritor por vez. Reserve espaço para o banco e o WAL durante a troca. Preserve a pasta com permissões restritas e considere os arquivos auxiliares do SQLite no provisionamento. Use backup consistente do SQLite ou refaça a importação.
- Falha de leitura, entrada inválida ou coleta mais antiga que a última importada não substitui a carga. Se o coletor falhar sem gerar outro arquivo, continuam visíveis a competência e a coleta anteriores. Para sinalizar indisponibilidade explicitamente importe só o cabeçalho com `cobertura` igual a `indisponivel` e o momento da tentativa. Isso mantém os registros anteriores armazenados, mas os oculta até uma nova carga válida. Não há expiração automática.

## API

```http
GET /v1/cnpj/12ABC34501DE35/dossie
```

```http
POST /v1/triagem
Content-Type: application/json

{"cnpjs":["12ABC34501DE35","00000000000272"]}
```

O GET devolve um relatório. O POST devolve `{"itens":[...]}` na ordem recebida. O corpo de até 4096 bytes deve conter só `cnpjs`, com **1 a 20 CNPJs distintos** após normalização. O limite restringe o trabalho por chamada. Não representa uma cota de conta. O lote inteiro é validado antes de abrir os bancos.

Cada relatório contém `cnpj`, `receita`, `fontes` e `aviso`. A projeção de `lookup.Get` inclui os nomes empresariais, tipo, situação cadastral, CNAE principal, município e UF quando encontrados. A Receita tem sua própria origem, competência e status (`encontrado`, `nao_encontrado` ou `indisponivel`). Mesmo sem o estabelecimento na Receita, um complemento pode ter evidência do CNPJ. A consulta não transfere ocorrências entre matriz e filial. Cada requisição fixa uma versão da Receita e uma transação de leitura dos complementos, sem pressupor datas coincidentes.

Cada uma das cinco fontes informa `fonte`, `origem`, `competencia`, `cobertura`, `status`, `ocorrencias` e `truncado`. Quando há metadados, inclui também `coletado_em` e `escopo`.

| Status | Ocorrências | Interpretação |
| --- | --- | --- |
| `com_ocorrencias` | Até 10, ordenadas por referência, situação e URL | A ocorrência inclui o CNPJ completo, a referência, o rótulo da fonte e a URL quando disponível. `truncado=true` indica mais linhas. |
| `sem_ocorrencias_na_carga` | `[]` | Nenhuma linha para essa chave na carga consultada. Verificar sempre escopo e cobertura. |
| `indisponivel` | `null` | Sem carga, indisponibilidade declarada ou falha de leitura. Origem e competência ficam vazias se desconhecidas. |

Uma resposta 200 significa que ao menos uma fonte respondeu. `400` indica CNPJ ou lote inválido, `413` indica corpo excessivo e `503` indica que nenhuma fonte respondeu. No último caso `erro` e `mensagem` acompanham `itens` inclusive no GET. As respostas orientam `Cache-Control: no-store`. Configure autenticação e controle de frequência no servidor ou proxy antes de qualquer exposição externa.

## Decisões por recurso

| Recurso | Decisão e evidência |
| --- | --- |
| [CEIS e CNEP da CGU](https://api.portaldatransparencia.gov.br/swagger-ui/index.html) | Implementados em separado. O coletor identifica a PJ sancionada. Exibimos a referência e a categoria da sanção sem concluir vigência, impedimento ou aptidão. |
| [PGFN União e FGTS](https://www.gov.br/pgfn/pt-br/assuntos/divida-ativa-da-uniao/transparencia-fiscal-1/dados-abertos) | Implementados por base trimestral. A inscrição e o papel do devedor vêm na referência. A situação vem da carga. A existência de inscrição não substitui a interpretação da situação nem a certidão. |
| [PNCP](https://pncp.gov.br/manual-consulta/pt-br/latest/singlehtml/) | Implementado para fornecedor PJ. O CNPJ do órgão contratante não identifica o fornecedor. A referência identifica a publicação. Não gera penalidade nem pontuação. |
| [QSA da Receita](https://www.gov.br/receitafederal/dados/cnpj-metadados.pdf/view) | Busca reversa adiada. A empresa do quadro usa CNPJ básico. Sócio pode ser PJ, PF com CPF descaracterizado ou estrangeiro sem documento. Descartada a associação automática por nome, CPF parcial ou raiz. Homônimos e coincidências continuam ambíguos. Participação ou qualificação isolada não demonstra controle. A triagem omite o QSA. |
| [Marcas do INPI](https://dadosabertos.inpi.gov.br/index/marcas/) | Adiado até validar a ligação, mudanças de titular e condições de redistribuição descritas abaixo. Correspondência textual com razão social, nome fantasia ou marca é só indício. |
| [Domínios .br](https://www.registro.br/politica-de-privacidade/) | Descartada a republicação via Whois. A política permite consulta individual. O [aviso de uso](https://registro.br/tecnologia/ferramentas/whois) restringe distribuição, comercialização e reprodução. [RDAP](https://registro.br/RDAP) é um protocolo de consulta e por si só não autoriza redistribuição. |
| Consulta de cotas | Adiada. Não há conta individual com limite e consumo atribuível por usuário. Um token global não satisfaz esse requisito. |

Para reconsiderar o QSA, exigir finalidade definida, controle de acesso e limitação por usuário. Proposta inicial de limite de um salto e até 20 relações diretas por consulta, apenas com CNPJ de sócio PJ completo, válido e explícito. Mostrar a raiz da investida como entidade, qualificação, competência e referência, sem expandir filiais. Ausência de documento, conflito ou múltiplos candidatos por nome ficam sem atribuição. Excluir PF, representantes e consultas nominais.

O [dicionário de marcas](https://dadosabertos.inpi.gov.br/download/marcas/dicionario_marcas.odt) distingue `cnpj_cpf_titular` e `tipo_pfpj_titular` do documento do representante. Em 24/12/2026, nos primeiros 131.072 bytes do [CSV de depositantes](https://dadosabertos.inpi.gov.br/download/marcas/MARCAS_DEPOSITANTES.csv), excluída a linha final incompleta, 1.051 linhas de PJ tinham documento com 14 dígitos. A amostra confirma o formato nesse recorte. Não houve validação dos dígitos ou cruzamento com a base integral. Uma futura ligação precisaria filtrar PJ, validar o CNPJ completo do titular, associar `numero_inpi` ao processo, tratar cotitulares e conferir transferências e atos na [RPI oficial](https://www.gov.br/inpi/pt-br/central-de-conteudo/noticias/inpi-lanca-versao-beta-da-rpi-online). Documento ausente, mascarado ou só do representante não estabelece vínculo. O [anúncio do INPI](https://www.gov.br/inpi/pt-br/central-de-conteudo/noticias/inpi-disponibiliza-dados-abertos-sobre-cinco-servicos) indica dados abertos com crédito à fonte. O catálogo também exibe uma licença geral de atribuição sem derivações. Confirmar a licença específica do conjunto e registrar a atribuição antes de distribuir cruzamentos.

Para domínio, uma futura integração depende de fonte que autorize o uso pretendido, domínio exato e CNPJ integral do titular PJ no registro datado. Coincidência de nome, e-mail corporativo, DNS, contato técnico, titular oculto ou agência intermediária não verifica titularidade pela empresa analisada. Nenhuma consulta automática foi ativada.

## Verificações locais

`TestOnboarding` separa ausência e indisponibilidade, confere metadados e limita a exposição. `TestSuppliers` separa matriz, filial e fornecedor alfanumérico com publicação fora da competência cadastral. Outros testes cobrem reimportação, falha no fim do arquivo, indisponibilidade explícita, cancelamento, banco ilegível, limites e execução da CLI com arquivo temporário. As amostras são sintéticas e os testes não usam rede. Não medem desempenho ou completude de uma carga nacional.

Em 24/12/2026, no Windows com Go 1.26.5, passaram os nove testes dos dois pacotes e o `go vet`. A cobertura de instruções foi de 92,6% em `internal/screening` e 61,1% em `cmd/enrich`. Em `TestPinnedReadDuringReplacement`, uma consulta iniciada em julho manteve a ocorrência durante a troca e outra consulta já leu o recorte vazio de agosto.

Também executei as duas CLIs em sequência com uma linha sintética de fornecedor PJ alfanumérico em CSV local CEIS. O coletor produziu um JSONL com cobertura parcial e referência `123`. O importador aceitou o arquivo e criou o banco separado. Para reproduzir em diretórios de teste, grave este conteúdo em `amostra.csv` no diretório de trabalho temporário e substitua `DIR` pelo caminho absoluto desse diretório.

```csv
TIPO DE PESSOA;CPF OU CNPJ DO SANCIONADO;CODIGO DA SANCAO;CATEGORIA DA SANCAO;CADASTRO
PJ;12ABC34501DE35;123;Exemplo;CEIS
```

```sh
# Em files-crawler
go run ./cmd/complementos -fonte ceis -competencia 2026-07-31 -input DIR/amostra.csv -out DIR/ceis.jsonl
# Em cnpj
go run ./cmd/enrich -input DIR/ceis.jsonl -data DIR/dados
```
