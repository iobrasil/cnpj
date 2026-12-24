package parser

type EnterpriseData struct {
	persist func(map[uint64]any) error

	BasicCNPJ                string
	CorporateName            string
	LegalNature              string
	ResponsibleQualification string
	SocialCapital            string
	CompanySize              string
	FederativeEntity         string
}

var _ Parser = (*EnterpriseData)(nil)

func NewEnterprise(persist func(map[uint64]any) error) Parser {
	return &EnterpriseData{persist: persist}
}

func (d *EnterpriseData) columns() int {
	return 7
}

func (d *EnterpriseData) decode(row []string) any {
	return &EnterpriseData{
		BasicCNPJ:                row[0],
		CorporateName:            row[1],
		LegalNature:              row[2],
		ResponsibleQualification: row[3],
		SocialCapital:            row[4],
		CompanySize:              row[5],
		FederativeEntity:         row[6],
	}
}

func (d *EnterpriseData) Persist(data map[uint64]any) error {
	return d.persist(data)
}
