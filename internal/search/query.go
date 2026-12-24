package search

import "strings"

// Each branch walks an index in page order. CROSS JOIN pins the driving
// table so a common residual filter (such as status) cannot displace it.
const (
	companyJoin       = " CROSS JOIN companies c ON c.root=e.root"
	establishmentJoin = " CROSS JOIN establishments e INDEXED BY establishments_root ON e.root=c.root"
	columns           = ", e.cnpj, c.name, e.trade_name, e.kind, e.status, c.size, e.opened, e.cnae, e.uf, e.city"
)

type predicates struct {
	parts []string
	args  []any
}

func (p *predicates) add(condition string, values ...any) {
	p.parts = append(p.parts, condition)
	p.args = append(p.args, values...)
}

func query(f Filters, pos cursor) (string, []any) {
	var branches []string
	var args []any
	order := " ORDER BY 1, 2 LIMIT ?"
	branch := func(from, key string, p predicates) {
		for _, pair := range []struct{ column, value string }{
			{"e.uf", f.UF}, {"e.city", f.City}, {"e.status", f.Status}, {"c.size", f.Size},
		} {
			if pair.value != "" {
				p.add(pair.column+" = ?", pair.value)
			}
		}
		// Avoid competing lower bounds. With both a date range and a seek
		// SQLite may start at the original date again on every page.
		if key != "e.opened" || pos.Key == "" || pos.Key < f.OpenedFrom {
			if f.OpenedFrom != "" {
				p.add("e.opened >= ?", f.OpenedFrom)
			} else if f.OpenedTo != "" {
				p.add("e.opened > ''")
			}
		}
		if f.OpenedTo != "" {
			p.add("e.opened <= ?", f.OpenedTo)
		}
		if key == "e.cnpj" || key == "s.cnpj" {
			order = " ORDER BY 1 LIMIT ?"
			if pos.CNPJ != "" {
				p.add(key+" > ?", pos.CNPJ)
			}
		} else if pos.CNPJ != "" {
			p.add("("+key+", e.cnpj) > (?, ?)", pos.Key, pos.CNPJ)
		}
		branches = append(branches, "SELECT "+key+columns+" FROM "+from+" WHERE "+strings.Join(p.parts, " AND "))
		args = append(args, p.args...)
	}
	var p predicates
	switch {
	case f.Name != "":
		// BINARY range on a folded UTF-8 key. FF sorts after every valid
		// UTF-8 suffix. Percent and underscore are ordinary characters.
		end := f.Name + "\xff"
		for _, trade := range []bool{false, true} {
			var name predicates
			from, key := "companies c INDEXED BY companies_name"+establishmentJoin, "c.name_key"
			if trade {
				from, key = "establishments e INDEXED BY establishments_trade"+companyJoin, "e.trade_key"
				name.add("NOT (c.name_key >= ? AND c.name_key < ?)", f.Name, end)
			}
			// The tuple seek already implies the prefix lower bound once
			// we are inside the range, including when both names match.
			if pos.Key < f.Name {
				name.add(key+" >= ?", f.Name)
			}
			name.add(key+" < ?", end)
			if f.CNAE != "" {
				name.add("(e.cnae = ? OR EXISTS (SELECT 1 FROM secondary_cnaes s WHERE s.cnpj=e.cnpj AND s.cnae=?))", f.CNAE, f.CNAE)
			}
			branch(from, key, name)
		}
	case f.CNAE != "":
		p.add("e.cnae = ?", f.CNAE)
		branch("establishments e INDEXED BY establishments_cnae"+companyJoin, "e.cnpj", p)
		var secondary predicates
		secondary.add("s.cnae = ? AND e.cnae <> ?", f.CNAE, f.CNAE)
		branch("secondary_cnaes s INDEXED BY secondary_cnaes_code CROSS JOIN establishments e ON e.cnpj=s.cnpj"+companyJoin, "s.cnpj", secondary)
	case f.City != "":
		index := "establishments_city"
		if f.UF != "" {
			index = "establishments_uf_city"
		}
		branch("establishments e INDEXED BY "+index+companyJoin, "e.cnpj", p)
	case f.OpenedFrom != "" || f.OpenedTo != "":
		branch("establishments e INDEXED BY establishments_opened"+companyJoin, "e.opened", p)
	case f.UF != "":
		branch("establishments e INDEXED BY establishments_uf_city"+companyJoin, "e.city", p)
	case f.Status != "":
		branch("establishments e INDEXED BY establishments_status"+companyJoin, "e.cnpj", p)
	default:
		branch("companies c INDEXED BY companies_size"+establishmentJoin, "c.root", p)
	}
	// The branches are disjoint by construction. SQLite can merge them
	// in order and stop after the lookahead row, without UNION DISTINCT.
	return strings.Join(branches, " UNION ALL ") + order, append(args, f.Limit+1)
}
