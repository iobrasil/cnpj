"use strict";
const $ = (selector) => document.querySelector(selector);
const target = $("#result"),
  message = $("#message"),
  raw = $("#raw");
const form = $("#find"),
  batch = $("#batch"),
  lookup = $("#lookup");
const statusNames = { "01": "Nula", "02": "Ativa", "03": "Suspensa", "04": "Inapta", "08": "Baixada" };
const sourceNames = {
  ceis: "CEIS",
  cnep: "CNEP",
  pgfn_uniao: "PGFN · União",
  pgfn_fgts: "PGFN · FGTS",
  pncp: "PNCP",
};
const format = (id) => id.replace(/^(.{2})(.{3})(.{3})(.{4})(.{2})$/, "$1.$2.$3/$4-$5");
const date = (value) => (value ? value.split("-").reverse().join("/") : "Não informada");
const kind = (value) => ({ 1: "Matriz", 2: "Filial" })[value] || "Tipo desconhecido";
const option = (value) => (value == null ? "Não informado" : value ? "Optante" : "Não optante");

function element(tag, text, className) {
  const el = document.createElement(tag);
  if (text != null) el.textContent = text;
  if (className) el.className = className;
  return el;
}
function action(text, fn) {
  const el = element("button", text);
  el.type = "button";
  el.addEventListener("click", fn);
  return el;
}

let current;
function clear() {
  current?.abort();
  target.hidden = raw.hidden = true;
  raw.open = false;
  target.replaceChildren();
  $("pre").textContent = "";
  message.className = "";
  message.textContent = "";
}
function select(view) {
  clear();
  for (const button of document.querySelectorAll("nav button")) {
    button.setAttribute("aria-pressed", button.dataset.view === view);
    $("#" + button.dataset.view).hidden = button.dataset.view !== view;
  }
}
function openCompany(id) {
  select("lookup");
  $("#cnpj").value = format(id);
  lookup.requestSubmit();
}
async function load(task) {
  clear();
  current = new AbortController();
  const { signal } = current;
  message.textContent = "Consultando…";
  const request = async (path, body) => {
    const opts = body
      ? { method: "POST", body: JSON.stringify(body), headers: { "Content-Type": "application/json" } }
      : {};
    const res = await fetch(path, { ...opts, signal });
    const data = await res.json();
    if (!res.ok) throw new Error(data.mensagem || "A consulta não pôde ser concluída.");
    return data;
  };
  try {
    const { data, render } = await task(request);
    if (signal.aborted) return;
    message.textContent = "";
    render();
    $("pre").textContent = JSON.stringify(data, null, 2);
    target.hidden = raw.hidden = false;
  } catch (err) {
    if (signal.aborted) return;
    message.className = "error";
    message.textContent = err instanceof TypeError ? "Sem conexão com o servidor local." : err.message;
  }
}

function registryBlock(d) {
  $("#base").textContent = "Competência " + date(d.competencia);
  const block = element("div", null, "block"),
    header = element("div", null, "company");
  const info = element("div");
  info.append(
    element("h2", d.razao_social || "Nome não informado"),
    element("p", format(d.cnpj) + "  ·  " + kind(d.tipo), "muted"),
  );
  header.append(
    info,
    element(
      "span",
      d.situacao_descricao || d.situacao || "Sem situação",
      d.situacao === "02" ? "tag ok" : "tag",
    ),
  );
  const fields = element("dl");
  const field = (name, value, wide) => {
    const item = element("div", null, wide ? "wide" : "");
    item.append(element("dt", name), element("dd", value || "Não informado"));
    fields.append(item);
  };
  field("Nome fantasia", d.nome_fantasia);
  field("Município / UF", [d.municipio_descricao || d.municipio, d.uf].filter(Boolean).join(" · "));
  field("Início da atividade", date(d.data_abertura));
  field("CNAE principal", [d.cnae_principal, d.cnae_principal_descricao].filter(Boolean).join(" · "), true);
  field("Porte", d.porte_descricao);
  field("Simples Nacional", option(d.simples?.optante));
  field("MEI", option(d.simples?.mei));
  block.append(header, fields);
  const more = element("details", null, "entry");
  more.append(element("summary", "Atividades secundárias e quadro societário"));
  const facts = element("dl");
  for (const [title, items] of [
    [
      "CNAEs secundários",
      d.cnaes_secundarios.map((a) => [a.codigo, a.descricao].filter(Boolean).join(" · ")),
    ],
    [
      "Sócios e administradores",
      d.socios.map((s) =>
        [s.razao_social || s.tipo_descricao, s.qualificacao_descricao || s.qualificacao]
          .filter(Boolean)
          .join(" · "),
      ),
    ],
  ]) {
    const section = element("div", null, "wide");
    section.append(element("dt", title));
    for (const item of items.length ? items : ["Sem registro na carga"]) section.append(element("dd", item));
    facts.append(section);
  }
  more.append(facts);
  block.append(more);
  return block;
}

function evidence(report) {
  const group = element("div", null, "block");
  const head = element("div", null, "topline");
  head.append(element("h3", "Fontes complementares"), element("small", "Por estabelecimento"));
  group.append(head);
  const order = { com_ocorrencias: 0, sem_ocorrencias_na_carga: 1, indisponivel: 2 };
  for (const source of [...report.fontes].sort((a, b) => order[a.status] - order[b.status])) {
    const row = element("div", null, "row");
    const title = element("div", sourceNames[source.fonte] || source.fonte);
    const found = source.status === "com_ocorrencias",
      count = source.ocorrencias?.length;
    const status = found
      ? count + (source.truncado ? "+" : "") + (count === 1 ? " ocorrência" : " ocorrências")
      : source.status === "sem_ocorrencias_na_carga"
        ? "Sem ocorrências na carga"
        : "Indisponível";
    if (source.competencia)
      title.append(element("small", source.competencia + " · Cobertura " + source.cobertura));
    for (const record of source.ocorrencias || []) {
      title.append(element("small", record.referencia + " · " + record.situacao));
    }
    row.append(title, element("div", status, "status muted"));
    group.append(row);
  }
  return group;
}

lookup.addEventListener("submit", (event) => {
  event.preventDefault();
  const id = $("#cnpj").value.trim();
  load(async (request) => {
    if (!/^[0-9A-Za-z./-]{14,18}$/.test(id) || id.includes(".."))
      throw new Error("Confira o formato do CNPJ.");
    const path = "/v1/cnpj/" + encodeURIComponent(id);
    const d = await request(path);
    const report = await request(path + "/dossie");
    return {
      data: { cadastro: d, dossie: report },
      render() {
        target.append(registryBlock(d));
        if (d.competencia === report.receita.competencia && d.origem === report.receita.origem) {
          target.append(evidence(report));
        } else {
          target.append(element("p", "A base mudou durante a consulta. Consulte novamente.", "block"));
        }
      },
    };
  });
});

function search(filters, after = "") {
  const params = new URLSearchParams(filters);
  params.set("limite", "5");
  if (after) params.set("apos", after);
  load(async (request) => {
    const data = await request("/v1/empresas?" + params.toString());
    return {
      data,
      render() {
        $("#base").textContent = "Competência " + date(data.competencia);
        const block = element("div", null, "block");
        block.append(
          element(
            "h3",
            data.itens.length
              ? "Estabelecimentos · " + date(data.competencia)
              : "Nenhum resultado para estes filtros.",
          ),
        );
        for (const item of data.itens) {
          const row = element("div", null, "row");
          const open = action(item.razao_social || "Nome não informado", () => openCompany(item.cnpj));
          open.append(
            element("small", [format(item.cnpj), kind(item.tipo), item.uf].filter(Boolean).join(" · ")),
          );
          row.append(
            open,
            element(
              "span",
              statusNames[item.situacao] || item.situacao,
              item.situacao === "02" ? "tag ok" : "tag",
            ),
          );
          block.append(row);
        }
        if (after || data.proximo) {
          const actions = element("div", null, "actions");
          if (after) actions.append(action("Primeira página", () => search(filters)));
          if (data.proximo) actions.append(action("Próxima página", () => search(filters, data.proximo)));
          block.append(actions);
        }
        target.append(block);
      },
    };
  });
}

form.addEventListener("submit", (event) => {
  event.preventDefault();
  search([...new FormData(form)].map(([k, v]) => [k, v.trim()]).filter(([, v]) => v));
});
form.addEventListener("reset", clear);
for (const el of document.forms) el.addEventListener("input", clear);
batch.addEventListener("submit", (event) => {
  event.preventDefault();
  const cnpjs = $("#ids")
    .value.trim()
    .split(/[\s,;]+/)
    .filter(Boolean);
  load(async (request) => {
    const data = await request("/v1/triagem", { cnpjs });
    return {
      data,
      render() {
        const block = element("div", null, "block");
        block.append(
          element("h3", "Triagem · " + data.itens.length + (data.itens.length === 1 ? " CNPJ" : " CNPJs")),
        );
        for (const item of data.itens) {
          const details = element("details", null, "entry");
          const title = element(
            "summary",
            format(item.cnpj) +
              " · " +
              (item.receita.razao_social ||
                (item.receita.status === "nao_encontrado"
                  ? "Ausente na competência"
                  : item.receita.status === "indisponivel"
                    ? "Cadastro indisponível"
                    : "Nome não informado")),
          );
          details.append(title, evidence(item));
          if (item.receita.status === "encontrado")
            details.append(action("Abrir cadastro", () => openCompany(item.cnpj)));
          block.append(details);
        }
        target.append(block);
      },
    };
  });
});

for (const button of document.querySelectorAll("[data-view]"))
  button.addEventListener("click", () => select(button.dataset.view));
for (const button of document.querySelectorAll("[data-id]"))
  button.addEventListener("click", () => openCompany(button.dataset.id));
async function init() {
  try {
    const res = await fetch("/readyz");
    if (!res.ok) throw new Error();
    const meta = await res.json();
    $("#base").textContent = "Competência " + date(meta.competencia);
    if (meta.origem === "https://example.invalid/iobrasil/demonstracao") {
      $("#demo").hidden = $("#examples").hidden = false;
      form.elements.situacao.value = "02";
      $("#ids").value = "00123456000149\n00123456000220\n12ABC34501DE35";
      if (!current && !lookup.hidden && !$("#cnpj").value) openCompany("00123456000149");
    }
  } catch {
    $("#base").textContent = "Base cadastral indisponível";
  }
}
init();
