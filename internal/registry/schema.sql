CREATE TABLE metadata (
    id INTEGER PRIMARY KEY CHECK(id=1),
    source TEXT NOT NULL, period TEXT NOT NULL
);

CREATE TABLE companies (
    root TEXT PRIMARY KEY CHECK(length(root)=8),
    name TEXT NOT NULL DEFAULT '', name_key TEXT NOT NULL DEFAULT '',
    nature TEXT NOT NULL DEFAULT '', qualification TEXT NOT NULL DEFAULT '',
    capital TEXT NOT NULL DEFAULT '', size TEXT NOT NULL DEFAULT '', entity TEXT NOT NULL DEFAULT ''
) WITHOUT ROWID;

CREATE TABLE establishments (
    cnpj TEXT PRIMARY KEY CHECK(length(cnpj)=14 AND substr(cnpj,1,8)=root),
    root TEXT NOT NULL REFERENCES companies(root) DEFERRABLE INITIALLY DEFERRED,
    kind TEXT NOT NULL DEFAULT '', trade_name TEXT NOT NULL DEFAULT '', trade_key TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT '', status_date TEXT NOT NULL DEFAULT '', reason TEXT NOT NULL DEFAULT '',
    foreign_city TEXT NOT NULL DEFAULT '', country TEXT NOT NULL DEFAULT '',
    opened TEXT NOT NULL DEFAULT '', cnae TEXT NOT NULL DEFAULT '',
    uf TEXT NOT NULL DEFAULT '', city TEXT NOT NULL DEFAULT '',
    special_status TEXT NOT NULL DEFAULT '', special_date TEXT NOT NULL DEFAULT ''
) WITHOUT ROWID;

CREATE TABLE secondary_cnaes (
    cnpj TEXT NOT NULL REFERENCES establishments(cnpj) DEFERRABLE INITIALLY DEFERRED,
    cnae TEXT NOT NULL, PRIMARY KEY(cnpj,cnae)
) WITHOUT ROWID;

CREATE TABLE partners (
    root TEXT NOT NULL, kind TEXT NOT NULL DEFAULT '', name TEXT NOT NULL DEFAULT '',
    document TEXT NOT NULL DEFAULT '', qualification TEXT NOT NULL DEFAULT '',
    joined TEXT NOT NULL DEFAULT '', country TEXT NOT NULL DEFAULT '', age_band TEXT NOT NULL DEFAULT ''
);

CREATE TABLE simples (
    root TEXT PRIMARY KEY, opted TEXT NOT NULL DEFAULT '', since TEXT NOT NULL DEFAULT '',
    until_date TEXT NOT NULL DEFAULT '', mei TEXT NOT NULL DEFAULT '',
    mei_since TEXT NOT NULL DEFAULT '', mei_until TEXT NOT NULL DEFAULT ''
) WITHOUT ROWID;

CREATE TABLE domains (
    kind TEXT NOT NULL, code TEXT NOT NULL, label TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(kind,code)
) WITHOUT ROWID;
