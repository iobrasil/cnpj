# Amostra de naturezas jurídicas na competência 2026-12

A consulta de 24/12/2026 usou o [compartilhamento público da Receita Federal](https://arquivos.receitafederal.gov.br/index.php/s/YggdBLfdninEJX9). A tabela `Naturezas.zip` tem 1.567 bytes. A análise de Empresas usou o primeiro MiB comprimido de cada uma das dez partes. Somente contagens agregadas são apresentadas.

| Código no terceiro campo de Empresas | Descrição da tabela de naturezas | Linhas no recorte |
| --- | --- | ---: |
| 4120 | Produtor Rural (Pessoa Fisica) | 6.883 |
| 4138 | Pessoas fisicas contribuintes da CBS e do IBS | 0 |
| 4146 | Transportador autônomo de carga (TAC) | 0 |

Foram lidos **514.589 registros completos**, todos com sete campos. Nas 6.883 linhas de natureza 4120 a raiz tinha oito caracteres e o campo de nome estava preenchido, sem asteriscos. A base cadastral pode carregar informação pessoal legível. Não há amostra identificável neste relatório.

O recorte de início dos arquivos não é aleatório. O zero significa que o código não foi observado nessas linhas. A tabela de domínio, por si só, não demonstra como todas as categorias de pessoa física com atividade econômica estão preenchidas no cadastro nem que correspondam a um único código. O [guia da Receita sobre a inscrição de pessoas físicas](https://www.gov.br/receitafederal/pt-br/acesso-a-informacao/acoes-e-programas/programas-e-atividades/cnpj-da-pessoa-fisica) descreve as categorias cadastrais. Não há filtro específico de pessoa física, de produtor ou de beneficiário final na API. Nomes e chaves de busca das naturezas 4120, 4138 e 4146 são omitidos na carga. O teste alfanumérico usa vetores independentes deste recorte.

## Reprodução sem exportar registros

1. Consultar a listagem WebDAV pública da [competência 2026-12](https://arquivos.receitafederal.gov.br/public.php/dav/files/YggdBLfdninEJX9/2026-12/) com `PROPFIND`, cabeçalhos `Depth: 1` e `X-Requested-With: XMLHttpRequest`. Conferir as descrições no ZIP de naturezas.
2. Para `Empresas0.zip` a `Empresas9.zip`, solicitar `Range: bytes=0-1048575`. Exigir HTTP 206. Os membros observados foram `K3241.K03200Y{0..9}.D61212.EMPRECSV`.
3. Pular o cabeçalho local ZIP, o nome e os campos extras. Descomprimir o prefixo DEFLATE, descartando a linha final incompleta. Ler o CSV entre aspas com separador `;`. Contar os campos e agrupar pelo terceiro. Não registrar nomes ou identificadores. As contagens de linhas completas por parte, em ordem, foram 48.339, 61.923, 59.493, 56.370, 50.159, 47.974, 48.076, 47.931, 47.266 e 47.058.
4. Para a parte 0, o SHA-256 do prefixo comprimido foi `8280a03a1a308ce6b7ee03807fbe5e5a5b7ea693334d2e32ca155590be69d627`. Mudanças na publicação podem alterar os resultados.

O prefixo parcial serve apenas para descrever o leiaute. O coletor e o importador exigem arquivos íntegros para publicar uma base.

## Teste da cadeia de importação e consulta

O teste local criou ZIPs íntegros para um recorte separado da base oficial. Além das 514.589 linhas de Empresas, foram lidos os primeiros 1.048.576 bytes de cada parte de Estabelecimentos e dos arquivos `Socios0.zip` e `Simples.zip`. Só entraram os registros completos com raiz presente no recorte de Empresas. As seis tabelas de referência foram lidas integralmente.

| Grupo | Registros carregados |
| --- | ---: |
| Estabelecimentos | 3.125 |
| CNAEs secundários distintos por estabelecimento | 1.644 |
| Sócios | 464 |
| Simples / MEI | 9.523 |
| CNAEs, municípios, países, naturezas, qualificações e motivos | 1.359, 5.572, 255, 94, 68 e 63 |

Oito documentos de sócio foram omitidos sem descartar as relações. Uma segunda importação conferiu os dez arquivos da amostra sem substituir o banco. A base de teste tinha origem própria e ficou isolada de qualquer competência nacional.

Uma instância em loopback percorreu as cinco situações cadastrais com páginas de até 100 resultados. Os 3.125 CNPJs retornaram uma única vez. Em 25 estabelecimentos ativos, consulta exata e busca concordaram quanto ao CNPJ, situação e razão social. Os 25 apresentaram descrições de município e CNAE e foram localizados com os filtros combinados de UF, município, situação e CNAE principal. Um lote de 20 retornou 20 relatórios. CEIS, CNEP e PNCP foram importados como fontes parciais. As duas fontes da PGFN, sem carga nesse teste, ficaram indisponíveis.

Essa verificação cobre os formatos de entrada e as operações locais. Não mede a representatividade, a integridade ou o tempo de processamento da base nacional completa.
