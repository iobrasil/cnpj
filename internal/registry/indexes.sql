-- Load the rows before building the secondary indexes. WITHOUT ROWID
-- tables already append the primary key to every secondary index.
CREATE INDEX companies_name ON companies(name_key,root);
CREATE INDEX companies_size ON companies(size,root);
CREATE INDEX establishments_root ON establishments(root,cnpj);
CREATE INDEX establishments_trade ON establishments(trade_key,cnpj);
CREATE INDEX establishments_uf_city ON establishments(uf,city,cnpj);
CREATE INDEX establishments_city ON establishments(city,cnpj);
CREATE INDEX establishments_status ON establishments(status,cnpj);
CREATE INDEX establishments_opened ON establishments(opened,cnpj);
CREATE INDEX establishments_cnae ON establishments(cnae,cnpj);
CREATE INDEX secondary_cnaes_code ON secondary_cnaes(cnae,cnpj);
CREATE INDEX partners_root ON partners(root);
PRAGMA analysis_limit=1000;
ANALYZE;
