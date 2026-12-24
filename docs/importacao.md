# Importação do cadastro do CNPJ

Na raiz do repositório `cnpj`, com Go na versão do módulo e um `latest.json` do coletor `files-crawler/cmd/receita`, execute

```sh
go run ./cmd/import -manifest ../coleta/latest.json -data ./data
```

O comando trabalha só com arquivos locais. O manifesto deve vir de uma coleta confiável. O SHA-256 detecta divergência entre o ZIP e o manifesto, sem autenticar a origem de um manifesto substituído. Para a origem oficial e para os manifestos que incluem `observado_em`, o importador confere novamente os 37 nomes e tipos previstos, inclusive a última parte numerada. Amostras locais de origem própria sem esse campo exigem pelo menos um arquivo de cada um dos dez tipos. Mantenha essas amostras em outro diretório de dados.

## Entrada e publicação

- O manifesto em JSON (até 1 MiB) informa `competencia` em `AAAA-MM`, `origem` HTTP(S) sem credenciais ou parâmetros e `arquivos`. Cada parte informa `nome`, `caminho`, `tipo`, `tamanho` em bytes e `sha256` hexadecimal. Metadados adicionais do coletor são aceitos.
- O caminho relativo usa barras e começa pela competência. Exemplo de formato é `2026-07/<sha256>/Empresas0.zip`. A raiz de leitura é o diretório de `latest.json`, protegido por `os.OpenRoot`. Nomes repetidos, caminhos absolutos, travessia e entradas especiais são rejeitados. Cada ZIP pode ter até 5 GiB e até 64 GiB descompactados.
- A leitura confere tamanho e SHA-256 e usa o mesmo arquivo aberto para acessar o ZIP. Aceita de 1 a 1.000 entradas regulares por ZIP e confere o CRC-32 de cada uma sem extraí-las para o disco. O leitor de CSV entrega um registro por vez às instruções SQL preparadas. A memória de trabalho depende do manifesto, dos diretórios dos ZIPs, dos buffers de leitura e do cache SQLite. Não há coleção em memória com todas as empresas, sócios ou estabelecimentos.
- A carga constrói uma versão nova em `registry.Publish`, em uma transação. Empresas são processadas antes dos estabelecimentos e sócios, independentemente da ordem no JSON. O registro de cada parte indica quantidade processada, CNAEs secundários gravados e documentos omitidos, com progresso a cada milhão de linhas. A confirmação final ocorre só após a publicação de `CURRENT`.
- Uma reexecução com os mesmos arquivos, origem, competência e versão do importador reconfere os tamanhos e os hashes. O banco e os cursores permanecem válidos. A data de observação e o local de armazenamento podem mudar. Qualquer mudança no conteúdo gera nova versão. O importador também aceita `../coleta/AAAA-MM/manifesto.json` no diretório histórico do coletor.
- O importador impede duas publicações concorrentes e recusa uma competência anterior à que está ativa. Para reprocessar um período antigo, escolha outro `-data`. Erros mantêm a última versão disponível. Reserve espaço para o banco ativo, o candidato, os índices e os temporários.
- O arquivo `CURRENT` aponta para uma base imutável `rfb-AAAA-MM-*.sqlite`. A substituição atômica só acontece após a confirmação da transação e uma reabertura com o leitor. Leitores já abertos conservam a versão anterior. Em uma janela sem importadores ou leitores ativos, é possível arquivar as bases antigas, preservando a indicada por `CURRENT` e ao menos uma anterior para recuperação. Mantenha o conjunto em disco local com permissões restritas.

## Leiaute e descarte

O [leiaute da Receita Federal](https://www.gov.br/receitafederal/dados/cnpj-metadados.pdf) orienta a posição das colunas. O leitor aceita CSV sem cabeçalho, separado por ponto e vírgula, aspas duplas com escape por duplicação, LF ou CRLF e última linha sem quebra. Remove um BOM UTF-8 inicial e espaços externos de cada campo. Aceita UTF-8 válido e interpreta campos com sequências inválidas em UTF-8 como ISO-8859-1. Esta detecção é heurística quando bytes Latin-1 também formam UTF-8 válido.

| Tipo | Colunas | Destino |
| --- | ---: | --- |
| empresas | 7 | `companies`, chave textual de 8 caracteres |
| estabelecimentos | 30 | `establishments`, CNPJ de 14 caracteres, e `secondary_cnaes` |
| socios | 11 | `partners`, vínculo pela raiz, sem identificar representantes |
| simples | 7 | `simples`, opções e datas do Simples e MEI |
| cnaes, municipios, paises, naturezas, qualificacoes, motivos | 2 | `domains`, por tipo e código |

Os modelos e construtores de Empresas e Estabelecimentos da versão anterior foram reaproveitados. Os exemplos de teste foram substituídos por dados fictícios. A antiga leitura paralela juntava mapas do arquivo inteiro e usava só a raiz no hash do estabelecimento, com perda possível de filiais. A API de arquivo `New(...).Run` agora retorna erro e entrega lotes de até 1.024 registros com a posição ordinal como chave. O importador usa `parser.Read` diretamente e as chaves textuais no banco. Os antigos métodos de manipulação dos índices de bytes foram removidos.

Campos ausentes no cadastro ficam como texto vazio. Datas vazias ou `00000000` resultam em texto vazio, as demais passam de `AAAAMMDD` para `AAAA-MM-DD`. Capital social e códigos permanecem textuais. Simples e MEI aceitam `S`, `N` ou vazio. Linhas em branco são ignoradas. A lista de CNAEs secundários usa vírgulas, ignora itens vazios e elimina repetições por estabelecimento. Sócios não são deduplicados pelo documento mascarado.

Arquivo sem registros, coluna a mais ou a menos, aspas malformadas, byte nulo, registro maior que 64 KiB, data impossível, chave primária repetida, estabelecimento sem empresa ou CNPJ cadastral inválido abortam a carga. Não há descarte silencioso de linhas inválidas. Os erros de registro trazem a posição de leitura, sem copiar o conteúdo do CSV.

## CNPJ e privacidade

O [manual de cálculo](https://www.gov.br/receitafederal/pt-br/centrais-de-conteudo/publicacoes/documentos-tecnicos/cnpj/manual-dv-cnpj.pdf) especifica 12 caracteres alfanuméricos e dois dígitos numéricos. `identifier.Normalize` aceita a forma compacta e a máscara convencional, inclusive sem o hífen antes do DV. Aceita minúsculas ASCII como conveniência e normaliza para maiúsculas antes de validar. A raiz ocupa oito posições e a ordem quatro. A classificação matriz ou filial vem do campo próprio, sem dedução pela ordem. O cálculo usa ASCII menos 48, pesos de 2 a 9 da direita para a esquerda e módulo 11 em duas etapas. A raiz isolada só permite verificação estrutural. A raiz `00000000` é válida, o CNPJ inteiro zerado é rejeitado.

Nas naturezas 4120, 4138 e 4146 ficam vazios o nome empresarial, o nome fantasia e as duas chaves de busca, inclusive para filiais. A [verificação de dezembro de 2026](amostra-receita.md) detalha o recorte e suas limitações. A API não oferece filtro de pessoa física. Para empresário individual (2135), sequências de CPF completo, compactas ou pontuadas, são mascaradas antes de gerar a chave. A regra não altera a razão social de PJs comuns. O cadastro não permite deduzir opção pelo MEI somente pela natureza jurídica.

Sócios pessoas físicas e estrangeiros ficam sem nome, com documento somente se já vier mascarado no padrão público. CPF integral, identificação de representante, contatos e endereço detalhado não são gravados. Para sócio PJ, o nome só é considerado com CNPJ válido, respeitando as naturezas protegidas cadastradas. Um documento de sócio inválido é omitido e contado, preservando a linha e os campos públicos restantes. As máscaras não são revertidas.

## Verificação local

```sh
go test -mod=readonly -count=1 ./parser ./internal/identifier ./internal/importer ./cmd/import
go vet -mod=readonly ./parser ./internal/identifier ./internal/importer ./cmd/import
```

Os testes incluem os [vetores de referência da Receita](https://www.gov.br/receitafederal/pt-br/centrais-de-conteudo/publicacoes/documentos-tecnicos/cnpj/codigos-cnpj.zip/view) de `src/java/TesterCalculo.java` e `src/typescript/test.ts`, incluindo `12.ABC.345/01DE-35`. Usam também arquivos fictícios e ZIPs temporários, sem rede. Exercitam a publicação SQLite, reimportação, manutenção de leitor anterior, falhas até o último arquivo, privacidade e identificação de matriz e filial. O teste reduzido não mede desempenho nem comprova a qualidade de todas as linhas da base nacional.
