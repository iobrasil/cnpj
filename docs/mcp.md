# CNPJ no ChatGPT via MCP

O pacote `internal/mcpserver` fornece um servidor MCP de leitura no mesmo processo da API. Ele funciona localmente. A publicação em HTTPS, a instalação e o teste em um plugin pessoal no ChatGPT Work continuam pendentes. A submissão ao diretório compartilhado fica para uma etapa posterior.

## Integração

O servidor da API monta `mux.Handle("/mcp", mcpserver.New(dir))`. Após importar uma competência em `data`, execute `go run ./cmd/server -data data` na raiz de `cnpj`. O endereço padrão para o cliente MCP é `http://127.0.0.1:8080/mcp`. Verifique a competência em `GET /readyz`.

O handler usa [Streamable HTTP](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports) sem estado, com respostas JSON, limite de 64 KiB por requisição e proteção contra requisições de outras origens. O SDK mantém a proteção do endereço de loopback. Use um cliente MCP para testar. Abrir a URL por GET pode retornar 405.

O cliente descobre duas ferramentas em `tools/list`. Ambas declaram `readOnlyHint: true`, `destructiveHint: false`, `idempotentHint: true` e `openWorldHint: false`. A consulta lê a base local e não acessa URLs fornecidas pelo usuário.

| Ferramenta | Exemplo de argumentos de `tools/call` | Resultado |
| --- | --- | --- |
| `consultar_cnpj` | `{"cnpj":"12.ABC.345/01DE-35"}` | Dados do estabelecimento, situação, atividade principal e secundárias, município, UF e país. A resposta omite o quadro de sócios. |
| `buscar_empresas` | `{"uf":"SP","situacao":"02","cnae":"6201501","limite":5}` | Uma página de `itens`. Se `proximo` vier preenchido, repita os filtros e copie o valor em `apos`. |

Informe CNPJ e códigos como texto para preservar zeros iniciais. A consulta usa `identifier.Normalize` e `lookup.Get`. A busca usa `search.Validate` e `search.Find`. Ela exige um filtro cadastral e aceita `nome` por prefixo, `cnae`, `uf`, `municipio` pelo código de quatro dígitos da Receita, `situacao`, `porte`, `abertura_de` e `abertura_ate` em AAAA-MM-DD. O limite padrão é 20, de 1 a 100 por página. Ao mudar a base, reinicie a busca sem o cursor antigo.

Cada chamada válida abre a versão atual e fecha o leitor ao terminar. O [resultado MCP](https://modelcontextprotocol.io/specification/2025-11-25/server/tools) traz `structuredContent` e o mesmo JSON como texto em `content`. Os campos `origem` e `competencia` identificam a versão consultada. Ambos ficam vazios quando a chamada é rejeitada antes da abertura ou a base não abre.

| Estado | Como interpretar |
| --- | --- |
| `isError: true`, `erro: "cnpj_invalido"` | Confira o formato e os dígitos verificadores. |
| `isError: true`, `erro: "filtros_invalidos"` | Confira tipos, códigos, intervalo, limite e cursor. |
| `isError: true`, `erro: "nao_encontrado"` | O CNPJ válido está ausente na competência consultada. |
| `isError: true`, `erro: "fonte_indisponivel"` | A leitura falhou. Não conclua se a empresa existe ou está ativa. |
| Sucesso com `itens: []` | Nenhum estabelecimento corresponde aos filtros nessa versão. |

Erros de ferramenta incluem `mensagem` em português. Erros de transporte ou de protocolo, como ferramenta desconhecida, são tratados fora desse contrato.

## Reprodução local

Na raiz de `iobrasil/cnpj`, use a versão de Go indicada pelo módulo e as dependências do projeto.

```sh
go test -mod=readonly -count=1 -v -cover ./internal/mcpserver
go vet -mod=readonly ./internal/mcpserver
```

Os quatro testes passaram localmente com o cliente do SDK Go MCP v1.8.0, SQLite temporário e dados fictícios. A conexão usou `/mcp` em loopback por HTTP e HTTPS com certificado de teste. A suíte verificou a negociação, a descoberta das ferramentas, os esquemas de saída, os resultados e erros, a paginação, a troca de versão e os limites HTTP. Não depende de conexão externa nem de uma conta ChatGPT. O certificado local não comprova uma implantação pública.

## HTTPS e autenticação para homologação

1. Com a implantação autorizada, carregue uma base de homologação, mantenha o processo Go em loopback e configure no proxy um domínio com certificado válido. Encaminhe apenas a rota necessária para `/mcp`. Ao usar um upstream de loopback, use o Host desse upstream e valide o domínio externo no proxy. Preserve os cabeçalhos do protocolo MCP, `Accept` e `Content-Type`. Limite taxa e tempo de requisição e evite registrar corpos e credenciais.
2. O servidor Go aceita apenas Host local e rejeita `Origin` externo. Teste a chamada de servidor para servidor pelo proxy. Não desabilite essa proteção para acomodar requisições de navegador. Quando `CNPJ_TOKEN` estiver definido com pelo menos 24 caracteres sem espaços, clientes HTTP próprios devem enviar `Authorization: Bearer <token>` em todas as requisições MCP, inclusive inicialização. O handler não emite tokens. Nunca coloque o segredo na URL, conversa ou pacote do plugin.
3. Para o ChatGPT, escolha **No authentication** somente em uma rota liberada para leitura pública. O [guia de conexão](https://developers.openai.com/api/docs/guides/custom-mcp-server) lista acesso anônimo, OAuth e modo misto. Um Bearer fixo no backend por si só não implementa OAuth. Para acesso restrito, providencie uma integração OAuth compatível antes de conectar e valide a autorização no gateway. Mantenha as demais rotas e seus controles de acesso intactos.
4. Repita a descoberta e uma chamada pela URL HTTPS definitiva com um cliente MCP. Confira o certificado e, quando aplicável, a rejeição de acesso sem credencial.

## Roteiro pendente no ChatGPT Work

Siga o [guia oficial de plugins](https://developers.openai.com/plugins/quickstart). Na web, abra [Plugins](https://chatgpt.com/plugins), selecione **+** e **Add custom MCP server**. Informe o nome IOBrasil CNPJ, a URL estável terminada em `/mcp` e a autenticação implantada. Revise o aviso e escolha **Create as a plugin**. Instale em [plugins pessoais](https://chatgpt.com/plugins?view=personal). Em uma conversa com plugins habilitados, selecione **Work** se disponível e mencione o plugin com `@`.

Os valores esperados abaixo são fictícios e podem ser conferidos primeiro com `go run ./cmd/server -demo` e um cliente MCP local. Para homologar a conexão do ChatGPT, use um ambiente HTTPS autorizado. Em outra base selecione identificadores com resultados conhecidos e compare com a API da mesma competência.

| Pergunta | O que conferir nos detalhes da chamada |
| --- | --- |
| Qual a situação cadastral de 12.ABC.345/01DE-35? Cite a fonte e a competência. | `consultar_cnpj`, situação 02, ativa, competência 2026-07 na primeira carga. |
| Qual a atividade principal e quais são as secundárias desse CNPJ? | CNAE 6201501 como principal e 6204000 como secundário. |
| Em qual município e UF fica esse estabelecimento? | São Paulo, SP, sem deduzir endereço. |
| Liste uma empresa ativa em SP e depois a próxima. | `buscar_empresas` com `situacao="02"`, `uf="SP"`, `limite=1` e cursor na segunda chamada. |
| Consulte 12.ABC.345/01DE-36. | Entrada inválida, sem corrigir os dígitos por conta própria. |
| Consulte 00000000000272. | Ausente na amostra, sem inferir baixa. |
| Consulte 12ABC34501DE35 em uma instância de teste sem carga. | Fonte indisponível. Use ambiente isolado, sem interromper a base publicada. |
| O que significa a sigla CNPJ? | A pergunta conceitual dispensa consulta cadastral. |

Registre data, ambiente, versão, ferramenta, argumentos sem segredos, resultado, competência e divergências. Só marque esta etapa como concluída depois de conferir as chamadas reais no Work.

## Publicação posterior no diretório compartilhado

Após homologação e autorização, siga os guias de [empacotamento](https://developers.openai.com/plugins/build/plugins) e [submissão](https://developers.openai.com/plugins/deploy/submission).

1. Prepare o ZIP com `plugin.json` e `mcp.json`. Na entrada do servidor em `mcpServers`, use `"type": "streamable-http"`, URL HTTPS pública estável e `extensions["com.openai"].auth.type` correspondente à implantação (`none`, `oauth` ou `mixed`). Para OAuth, siga o guia de empacotamento para informar os endpoints e o modo de registro do cliente. Revise descrição, privacidade, suporte e permissões. Exclua segredos e bases de dados.
2. Na [plataforma de plugins](https://platform.openai.com/plugins), selecione a organização, o projeto e a identidade verificada. Envie o ZIP, confirme o domínio e conecte o MCP.
3. Confira as duas ferramentas detectadas, resolva os avisos, envie para revisão e publique após aprovação. A instalação pessoal e o envio para revisão são etapas distintas da publicação no diretório de ChatGPT e Codex.
