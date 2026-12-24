package parser

type EstablishmentData struct {
	persist func(map[uint64]any) error

	CNPJBasico            string // Número base de inscrição no CNPJ (oito primeiros caracteres do CNPJ)
	CNPJOrdem             string // Número do estabelecimento de inscrição no CNPJ (caracteres 9 a 12)
	CNPJDV                string // Dígito verificador do CNPJ (dois últimos dígitos)
	IdentificadorMatriz   string // Código identificador: 1 - Matriz, 2 - Filial
	NomeFantasia          string // Nome fantasia do estabelecimento
	SituacaoCadastral     string // Código da situação cadastral: 01 - Nula, 2 - Ativa, etc.
	DataSituacaoCadastral string // Data do evento da situação cadastral
	MotivoSituacao        string // Código do motivo da situação cadastral
	CidadeExterior        string // Nome da cidade no exterior, se aplicável
	Pais                  string // Código do país
	DataInicioAtividade   string // Data de início da atividade
	CNAEPrincipal         string // Código da atividade econômica principal do estabelecimento
	CNAESecundaria        string // Códigos das atividades econômicas secundárias
	TipoLogradouro        string // Descrição do tipo de logradouro
	Logradouro            string // Nome do logradouro onde está o estabelecimento
	Numero                string // Número do endereço, ou "S/N" se não houver
	Complemento           string // Complemento do endereço
	Bairro                string // Bairro onde está localizado o estabelecimento
	CEP                   string // Código de endereço postal (CEP)
	UF                    string // Unidade da federação (estado)
	Municipio             string // Código do município
	DDD1                  string // Código DDD do telefone 1
	Telefone1             string // Número do telefone 1
	DDD2                  string // Código DDD do telefone 2
	Telefone2             string // Número do telefone 2
	DDDFax                string // Código DDD do fax
	Fax                   string // Número do fax
	Email                 string // E-mail do contribuinte
	SituacaoEspecial      string // Situação especial da empresa
	DataSituacaoEspecial  string // Data em que a empresa entrou em situação especial
}

var _ Parser = (*EstablishmentData)(nil)

func NewEstablishment(persist func(map[uint64]any) error) Parser {
	return &EstablishmentData{persist: persist}
}

func (d *EstablishmentData) columns() int {
	return 30
}

func (d *EstablishmentData) decode(row []string) any {
	return &EstablishmentData{
		CNPJBasico:            row[0],
		CNPJOrdem:             row[1],
		CNPJDV:                row[2],
		IdentificadorMatriz:   row[3],
		NomeFantasia:          row[4],
		SituacaoCadastral:     row[5],
		DataSituacaoCadastral: row[6],
		MotivoSituacao:        row[7],
		CidadeExterior:        row[8],
		Pais:                  row[9],
		DataInicioAtividade:   row[10],
		CNAEPrincipal:         row[11],
		CNAESecundaria:        row[12],
		TipoLogradouro:        row[13],
		Logradouro:            row[14],
		Numero:                row[15],
		Complemento:           row[16],
		Bairro:                row[17],
		CEP:                   row[18],
		UF:                    row[19],
		Municipio:             row[20],
		DDD1:                  row[21],
		Telefone1:             row[22],
		DDD2:                  row[23],
		Telefone2:             row[24],
		DDDFax:                row[25],
		Fax:                   row[26],
		Email:                 row[27],
		SituacaoEspecial:      row[28],
		DataSituacaoEspecial:  row[29],
	}
}

func (d *EstablishmentData) Persist(data map[uint64]any) error {
	return d.persist(data)
}
