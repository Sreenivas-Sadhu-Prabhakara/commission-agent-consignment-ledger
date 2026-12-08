/* Commission-Agent Consignment Ledger — the local interface.
 *
 * Every rule and every sum lives in the Go package behind /api. This page sends
 * what was typed — weights, rates and amounts as the text the owner entered —
 * and draws the answers. It does no money arithmetic of its own; formatting an
 * integer number of paise for display is all it does with amounts.
 *
 * Everything is built with createElement and textContent, never innerHTML: a
 * farmer's name or a note is whatever was typed, and goes in as text. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function byId(id) { return document.getElementById(id); }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function val(id) { return byId(id).value.trim(); }
  function int(id) { var n = parseInt(byId(id).value, 10); return isNaN(n) ? 0 : n; }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (k) {
      if (params[k] === undefined || params[k] === null || params[k] === "") return;
      parts.push(encodeURIComponent(k) + "=" + encodeURIComponent(params[k]));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  /* Indian digit grouping on an integer string: 1234567 → 12,34,567. */
  function group(digits) {
    if (digits.length <= 3) return digits;
    var head = digits.slice(0, -3), tail = digits.slice(-3), parts = [];
    while (head.length > 2) { parts.unshift(head.slice(-2)); head = head.slice(0, -2); }
    parts.unshift(head);
    return parts.join(",") + "," + tail;
  }
  /* Paise (an integer) to rupees text, by integer division only. */
  function rupees(paise) {
    var neg = paise < 0, abs = Math.abs(paise);
    var frac = String(abs % 100);
    return (neg ? "-" : "") + group(String((abs - abs % 100) / 100)) + "." + (frac.length < 2 ? "0" + frac : frac);
  }
  function kg(grams) {
    var rest = grams % 1000, out = group(String((grams - rest) / 1000));
    if (rest) out += ("." + ("00" + rest).slice(-3)).replace(/0+$/, "");
    return out;
  }
  function pct(bps) {
    var rest = bps % 100, out = String((bps - rest) / 100);
    if (rest) out += ("." + ("0" + rest).slice(-2)).replace(/0+$/, "");
    return out;
  }
  /* A tariff rate back into the text the owner would type. */
  function rateText(rule) {
    if (rule.basis === "percent") return pct(rule.rate);
    var r = rule.rate % 100;
    return String((rule.rate - r) / 100) + "." + ("0" + r).slice(-2);
  }

  function cell(row, text, className) { var td = el("td", className, text); row.appendChild(td); return td; }
  function head(table, labels) {
    var thead = el("thead"), tr = el("tr");
    labels.forEach(function (l) {
      var th = el("th", l.charAt(0) === "#" ? "num" : null, l.charAt(0) === "#" ? l.slice(1) : l);
      tr.appendChild(th);
    });
    thead.appendChild(tr);
    table.appendChild(thead);
    var tbody = el("tbody");
    table.appendChild(tbody);
    return tbody;
  }
  function emptyRow(tbody, cols, text) {
    var tr = el("tr"), td = el("td", "empty", text);
    td.colSpan = cols;
    tr.appendChild(td);
    tbody.appendChild(tr);
  }
  function deleteButton(id, label) {
    var b = el("button", null, "Delete");
    b.type = "button";
    b.setAttribute("aria-label", "Delete " + label);
    b.addEventListener("click", function () {
      if (!window.confirm("Delete " + label + "? This cannot be undone.")) return;
      api("DELETE", "/api/record" + query({ id: id })).then(function () {
        flash("Deleted " + label + ".", "ok");
        return load();
      }).catch(fail);
    });
    return b;
  }

  /* ---------- state ---------- */

  var state = null;
  var tariff = [];
  var names = {};

  function option(select, value, text) {
    var o = el("option", null, text);
    o.value = String(value);
    select.appendChild(o);
  }
  function fillParties(select, list, placeholder) {
    var keep = select.value;
    clear(select);
    option(select, "", list.length ? placeholder : "— add one under Farmers & traders —");
    list.forEach(function (p) { option(select, p.id, p.name + (p.place ? " · " + p.place : "")); });
    select.value = keep;
  }

  function load() {
    return api("GET", "/api/state").then(function (s) {
      state = s;
      names = {};
      s.farmers.concat(s.traders).forEach(function (p) { names[p.id] = p.name; });
      byId("data-file").textContent = s.dataFile;
      document.querySelectorAll("[data-farmers]").forEach(function (sel) { fillParties(sel, s.farmers, "Choose a farmer"); });
      document.querySelectorAll("[data-traders]").forEach(function (sel) { fillParties(sel, s.traders, "Choose a trader"); });
      fillEntryParties();
      fillStatementParties();
      fillConsignmentSelect();
      fillCommodities();
      drawConsignments();
      drawSales();
      drawEntries();
      drawParties();
      drawSettings();
    }).catch(fail);
  }

  /* ---------- arrivals & sales ---------- */

  function fillCommodities() {
    var list = byId("commodities"), seen = {};
    clear(list);
    state.consignments.forEach(function (c) {
      var k = c.commodity.toLowerCase();
      if (!seen[k]) { seen[k] = true; option(list, c.commodity, c.commodity); }
    });
  }

  function fillConsignmentSelect() {
    var select = byId("s-consignment"), keep = select.value, open = 0;
    clear(select);
    option(select, "", "Choose a consignment");
    state.consignments.forEach(function (c) {
      var left = c.grams - c.soldGrams;
      if (left <= 0) return;
      open++;
      option(select, c.id, "#" + c.id + " · " + c.date + " · " + c.farmer + " · " + c.commodity + " · " + kg(left) + " kg left");
    });
    if (!open) select.options[0].textContent = "— no unsold produce —";
    select.value = keep;
  }

  function drawConsignments() {
    var table = byId("consignments");
    clear(table);
    var tbody = head(table, ["No.", "Date", "Farmer", "Commodity", "#Weight kg", "#Bags", "#Sold kg", "#Left kg", ""]);
    if (!state.consignments.length) return emptyRow(tbody, 9, "No arrivals yet.");
    state.consignments.slice().reverse().forEach(function (c) {
      var tr = el("tr");
      cell(tr, "#" + c.id, "mono");
      cell(tr, c.date, "mono");
      cell(tr, c.farmer);
      var td = cell(tr, c.commodity);
      if (c.vehicle || c.note) td.appendChild(el("span", "sub2", [c.vehicle, c.note].filter(Boolean).join(" · ")));
      cell(tr, kg(c.grams), "num");
      cell(tr, c.bags || "—", "num");
      cell(tr, kg(c.soldGrams), "num");
      cell(tr, kg(c.grams - c.soldGrams), "num");
      cell(tr, "", "acts").appendChild(deleteButton(c.id, "consignment #" + c.id));
      tbody.appendChild(tr);
    });
  }

  function drawSales() {
    var table = byId("sales");
    clear(table);
    var tbody = head(table, ["No.", "Date", "Lot", "Trader", "#Rate ₹/qtl", "#Gross ₹", "#To farmer ₹", "#Trader bill ₹", ""]);
    if (!state.sales.length) return emptyRow(tbody, 9, "No lots sold yet.");
    var consignments = {};
    state.consignments.forEach(function (c) { consignments[c.id] = c; });
    state.sales.slice().reverse().forEach(function (s) {
      var c = consignments[s.consignmentId] || {};
      var farmerSide = 0, traderSide = 0;
      s.charges.forEach(function (l) { if (l.payer === "farmer") farmerSide += l.amount; else traderSide += l.amount; });
      var tr = el("tr");
      cell(tr, "#" + s.id, "mono");
      cell(tr, s.date, "mono");
      var td = cell(tr, kg(s.grams) + " kg " + (c.commodity || ""));
      td.appendChild(el("span", "sub2", "from #" + s.consignmentId + " · " + (c.farmer || "")));
      cell(tr, names[s.traderId] || "#" + s.traderId);
      cell(tr, rupees(s.rate), "num");
      cell(tr, rupees(s.gross), "num");
      cell(tr, rupees(s.gross - farmerSide), "num");
      cell(tr, rupees(s.gross + traderSide), "num");
      cell(tr, "", "acts").appendChild(deleteButton(s.id, "sale #" + s.id));
      tbody.appendChild(tr);
    });
  }

  function saleInput() {
    return { date: val("s-date"), consignmentId: int("s-consignment"), traderId: int("s-trader"),
      bags: int("s-bags"), weight: val("s-weight"), rate: val("s-rate") };
  }

  function drawPatti(sale) {
    var box = byId("sale-preview");
    clear(box);
    if (!sale) return;
    var sheet = el("div", "sheet");
    sheet.appendChild(el("h3", null, "Patti for this lot"));
    sheet.appendChild(el("p", "meta", kg(sale.grams) + " kg at ₹" + rupees(sale.rate) + " a quintal · sale value ₹" + rupees(sale.gross)));
    var two = el("div", "two");
    [["farmer", "Farmer's side", "Net to farmer", -1], ["trader", "Trader's side", "Trader's bill", 1]].forEach(function (side) {
      var wrap = el("div"), table = el("table", "breakdown"), tbody = el("tbody"), total = sale.gross;
      wrap.appendChild(el("h4", null, side[1]));
      var tr = el("tr"); cell(tr, "Sale value"); cell(tr, rupees(sale.gross), "num"); tbody.appendChild(tr);
      sale.charges.forEach(function (l) {
        if (l.payer !== side[0]) return;
        total += side[3] * l.amount;
        var r = el("tr", "sub"); cell(r, (side[3] < 0 ? "less " : "add ") + l.name); cell(r, rupees(l.amount), "num"); tbody.appendChild(r);
      });
      var t = el("tr", "total"); cell(t, side[2]); cell(t, rupees(total), "num"); tbody.appendChild(t);
      table.appendChild(tbody);
      wrap.appendChild(table);
      two.appendChild(wrap);
    });
    sheet.appendChild(two);
    box.appendChild(sheet);
  }

  byId("s-preview").addEventListener("click", function () {
    flash("");
    api("POST", "/api/sale/price", saleInput()).then(drawPatti).catch(function (e) { drawPatti(null); fail(e); });
  });

  byId("form-sale").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("POST", "/api/sale", saleInput()).then(function (sale) {
      drawPatti(sale);
      flash("Sale #" + sale.id + " recorded: ₹" + rupees(sale.gross) + ".", "ok");
      byId("s-weight").value = ""; byId("s-bags").value = "0"; byId("s-rate").value = "";
      return load();
    }).catch(fail);
  });

  byId("form-arrival").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("POST", "/api/consignment", { date: val("a-date"), farmerId: int("a-farmer"), commodity: val("a-commodity"),
      bags: int("a-bags"), weight: val("a-weight"), vehicle: val("a-vehicle"), note: val("a-note") }).then(function (c) {
      flash("Arrival #" + c.id + " recorded: " + kg(c.grams) + " kg " + c.commodity + ".", "ok");
      ["a-weight", "a-vehicle", "a-note"].forEach(function (id) { byId(id).value = ""; });
      byId("a-bags").value = "0";
      return load().then(function () { byId("s-consignment").value = String(c.id); });
    }).catch(fail);
  });

  /* ---------- money ---------- */

  var farmerKinds = { advance: true, payment: true, deduction: true };

  function fillEntryParties() {
    var kind = byId("e-kind").value, select = byId("e-party"), keep = select.value;
    clear(select);
    option(select, "", "Choose a party");
    var groups = farmerKinds[kind] ? [["Farmers", state.farmers]] : kind === "receipt" ? [["Traders", state.traders]]
      : [["Farmers", state.farmers], ["Traders", state.traders]];
    groups.forEach(function (g) {
      var og = el("optgroup");
      og.label = g[0];
      g[1].forEach(function (p) { var o = el("option", null, p.name + (p.place ? " · " + p.place : "")); o.value = String(p.id); og.appendChild(o); });
      select.appendChild(og);
    });
    select.value = keep;
  }
  byId("e-kind").addEventListener("change", fillEntryParties);

  var kindLabels = { advance: "Advance", payment: "Payment to farmer", deduction: "Deduction", receipt: "Receipt from trader",
    "credit-note": "Credit note", "debit-note": "Debit note" };

  function drawEntries() {
    var table = byId("entries");
    clear(table);
    var tbody = head(table, ["No.", "Date", "Party", "Type", "#Amount ₹", "Details", ""]);
    if (!state.entries.length) return emptyRow(tbody, 7, "No entries yet.");
    state.entries.slice().reverse().forEach(function (e) {
      var tr = el("tr");
      cell(tr, "#" + e.id, "mono");
      cell(tr, e.date, "mono");
      cell(tr, names[e.partyId] || "#" + e.partyId);
      cell(tr, kindLabels[e.kind] || e.kind);
      cell(tr, rupees(e.amount), "num");
      cell(tr, [e.mode, e.ref ? "ref " + e.ref : "", e.note].filter(Boolean).join(" · "));
      cell(tr, "", "acts").appendChild(deleteButton(e.id, "entry #" + e.id));
      tbody.appendChild(tr);
    });
  }

  byId("form-entry").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("POST", "/api/entry", { date: val("e-date"), partyId: int("e-party"), kind: byId("e-kind").value,
      amount: val("e-amount"), mode: val("e-mode"), ref: val("e-ref"), note: val("e-note") }).then(function (e) {
      flash((kindLabels[e.kind] || e.kind) + " of ₹" + rupees(e.amount) + " recorded against " + names[e.partyId] + ".", "ok");
      ["e-amount", "e-ref", "e-note"].forEach(function (id) { byId(id).value = ""; });
      return load();
    }).catch(fail);
  });

  /* ---------- statement ---------- */

  function fillStatementParties() {
    var select = byId("st-party"), keep = select.value;
    clear(select);
    option(select, "", "Choose a party");
    [["Farmers", state.farmers], ["Traders", state.traders]].forEach(function (g) {
      var og = el("optgroup");
      og.label = g[0];
      g[1].forEach(function (p) { var o = el("option", null, p.name + (p.place ? " · " + p.place : "")); o.value = String(p.id); og.appendChild(o); });
      select.appendChild(og);
    });
    select.value = keep;
  }

  function statementParams() { return { party: val("st-party"), from: val("st-from"), to: val("st-to") }; }

  function money(row, v) { cell(row, v ? rupees(v) : "", "num"); }
  function balanceText(b) { return b > 0 ? rupees(b) + " Cr" : b < 0 ? rupees(-b) + " Dr" : "0.00"; }

  function drawStatement(st) {
    var box = byId("statement");
    clear(box);
    var sheet = el("div", "sheet");
    var a = st.agent;
    sheet.appendChild(el("h3", null, a.firm || a.agent || "Commission agent"));
    sheet.appendChild(el("p", "meta", [a.agent && a.firm ? a.agent : "", a.licence ? "Licence " + a.licence : "", a.market].filter(Boolean).join(" · ")));
    var who = st.party.kind === "farmer" ? "Farmer" : "Trader";
    sheet.appendChild(el("h3", null, "Account of " + st.party.name));
    sheet.appendChild(el("p", "meta", [who, st.party.place, st.party.phone, st.party.licence ? "Licence " + st.party.licence : "",
      "Period " + (st.from || "the beginning") + " to " + (st.to || "date")].filter(Boolean).join(" · ")));

    var table = el("table", "breakdown");
    var tbody = head(table, ["Date", "Particulars", "#Debit ₹", "#Credit ₹", "#Balance ₹"]);
    var open = el("tr", "sub");
    cell(open, ""); cell(open, "Opening balance"); cell(open, "", "num"); cell(open, "", "num"); cell(open, balanceText(st.opening), "num");
    tbody.appendChild(open);
    st.lines.forEach(function (l) {
      var tr = el("tr");
      cell(tr, l.date, "mono");
      cell(tr, l.narration);
      money(tr, l.debit); money(tr, l.credit);
      cell(tr, l.type === "arrival" ? "" : balanceText(l.balance), "num");
      tbody.appendChild(tr);
      if (l.sale && l.sale.charges.length) {
        var g = el("tr");
        cell(g, ""); cell(g, "Sale value ₹" + rupees(l.sale.gross), "item"); cell(g, ""); cell(g, ""); cell(g, "");
        tbody.appendChild(g);
        l.sale.charges.forEach(function (c) {
          var r = el("tr");
          cell(r, ""); cell(r, (st.party.kind === "farmer" ? "less " : "add ") + c.name + " ₹" + rupees(c.amount), "item");
          cell(r, ""); cell(r, ""); cell(r, "");
          tbody.appendChild(r);
        });
      }
    });
    var tot = el("tr", "total");
    cell(tot, ""); cell(tot, "Totals for the period"); money(tot, st.totalDebit); money(tot, st.totalCredit); cell(tot, balanceText(st.closing), "num");
    tbody.appendChild(tot);
    var wrap = el("div", "tablewrap");
    wrap.appendChild(table);
    sheet.appendChild(wrap);
    sheet.appendChild(el("p", "closing", "Closing: " + st.position));
    sheet.appendChild(el("p", "meta", "Cr = owed by the agent to the party · Dr = owed by the party to the agent."));
    box.appendChild(sheet);
  }

  byId("form-statement").addEventListener("submit", function (ev) {
    ev.preventDefault();
    flash("");
    api("GET", "/api/statement" + query(statementParams())).then(drawStatement).catch(fail);
  });
  byId("st-print").addEventListener("click", function () { window.print(); });
  byId("st-csv").addEventListener("click", function (ev) {
    var p = statementParams();
    if (!p.party) { ev.preventDefault(); flash("Choose a party first.", "bad"); return; }
    byId("st-csv").href = "/api/statement.csv" + query(p);
  });

  /* ---------- dues ---------- */

  function drawDues() {
    var asOf = val("d-asof");
    byId("credit-days-hint").textContent = "— bills fall due " + state.settings.traderCreditDays + " days after the sale";
    Promise.all([
      api("GET", "/api/balances" + query({ asOf: asOf })),
      api("GET", "/api/ageing" + query({ asOf: asOf })),
      api("GET", "/api/unsold" + query({ asOf: asOf }))
    ]).then(function (r) {
      var table = byId("balances");
      clear(table);
      var tbody = head(table, ["Party", "Kind", "#Balance ₹", "Position"]);
      if (!r[0].length) emptyRow(tbody, 4, "No parties yet.");
      r[0].forEach(function (b) {
        var tr = el("tr");
        cell(tr, b.party.name); cell(tr, b.party.kind);
        cell(tr, balanceText(b.balance), "num " + (b.balance < 0 ? "neg" : b.balance > 0 ? "pos" : ""));
        cell(tr, b.position);
        tbody.appendChild(tr);
      });

      var box = byId("ageing");
      clear(box);
      if (!r[1].length) box.appendChild(el("p", "empty", "No trader owes anything."));
      r[1].forEach(function (a) {
        var div = el("div", "trader");
        div.appendChild(el("h4", null, a.party.name + " — ₹" + rupees(a.outstanding) + " outstanding" +
          (a.overdue ? ", ₹" + rupees(a.overdue) + " overdue" : "") + (a.unapplied ? ", ₹" + rupees(a.unapplied) + " paid ahead" : "")));
        if (a.bills.length) {
          var t = el("table", "breakdown list"), tb = head(t, ["Bill", "Date", "Due", "#Bill ₹", "#Unpaid ₹", "#Days late"]);
          a.bills.forEach(function (b) {
            var tr = el("tr");
            cell(tr, b.narration); cell(tr, b.date, "mono"); cell(tr, b.due, "mono");
            cell(tr, rupees(b.amount), "num"); cell(tr, rupees(b.outstanding), "num");
            cell(tr, b.daysOverdue ? String(b.daysOverdue) : "—", "num" + (b.daysOverdue ? " neg" : ""));
            tb.appendChild(tr);
          });
          var w = el("div", "tablewrap"); w.appendChild(t); div.appendChild(w);
        }
        box.appendChild(div);
      });

      var ut = byId("unsold");
      clear(ut);
      var ub = head(ut, ["No.", "Arrived", "Farmer", "Commodity", "#Left kg", "#Bags left", "#Days waiting"]);
      if (!r[2].length) emptyRow(ub, 7, "Everything that arrived has been sold.");
      r[2].forEach(function (s) {
        var tr = el("tr");
        cell(tr, "#" + s.consignment.id, "mono"); cell(tr, s.consignment.date, "mono"); cell(tr, s.farmer);
        cell(tr, s.consignment.commodity); cell(tr, kg(s.leftGrams), "num"); cell(tr, s.leftBags || "—", "num"); cell(tr, s.daysWaiting, "num");
        ub.appendChild(tr);
      });
    }).catch(fail);
  }
  byId("d-asof").addEventListener("change", drawDues);

  /* ---------- summary ---------- */

  function stat(box, label, value, bad) {
    var c = el("div", "c" + (bad ? " bad" : ""));
    c.appendChild(el("div", "n", value));
    c.appendChild(el("div", "l", label));
    box.appendChild(c);
  }

  function drawSummary() {
    api("GET", "/api/summary" + query({ from: val("sm-from"), to: val("sm-to") })).then(function (s) {
      var box = byId("summary");
      clear(box);
      var a = el("div", "counts");
      stat(a, "arrivals", s.arrivals + " · " + kg(s.arrivedGrams) + " kg");
      stat(a, "lots sold", s.lots + " · " + kg(s.soldGrams) + " kg");
      stat(a, "sale value", "₹" + rupees(s.gross));
      stat(a, "commission earned", "₹" + rupees(s.commission));
      box.appendChild(a);
      var b = el("div", "counts");
      stat(b, "market fee to pass on", "₹" + rupees(s.marketFee));
      stat(b, "labour charges to pass on", "₹" + rupees(s.labour));
      stat(b, "payable to farmers", "₹" + rupees(s.payableFarmers));
      stat(b, "due from traders", "₹" + rupees(s.receivableTraders));
      stat(b, "of which overdue", "₹" + rupees(s.overdueTraders), s.overdueTraders > 0);
      if (s.recoverableFarmers) stat(b, "advances to recover", "₹" + rupees(s.recoverableFarmers));
      box.appendChild(b);

      box.appendChild(el("h3", "sub", "Charges collected"));
      var t = el("table", "breakdown"), tb = head(t, ["Charge", "Account", "Borne by", "#Amount ₹"]);
      if (!s.charges.length) emptyRow(tb, 4, "No lots sold in this period.");
      s.charges.forEach(function (c) {
        var tr = el("tr"); cell(tr, c.name); cell(tr, c.account); cell(tr, c.payer); cell(tr, rupees(c.amount), "num"); tb.appendChild(tr);
      });
      box.appendChild(t);

      box.appendChild(el("h3", "sub", "By commodity"));
      var t2 = el("table", "breakdown"), tb2 = head(t2, ["Commodity", "#Lots", "#Weight kg", "#Sale value ₹", "#Average ₹/qtl"]);
      if (!s.commodities.length) emptyRow(tb2, 5, "No lots sold in this period.");
      s.commodities.forEach(function (c) {
        var tr = el("tr"); cell(tr, c.commodity); cell(tr, c.lots, "num"); cell(tr, kg(c.grams), "num");
        cell(tr, rupees(c.gross), "num"); cell(tr, rupees(c.avgRate), "num"); tb2.appendChild(tr);
      });
      box.appendChild(t2);

      box.appendChild(el("h3", "sub", "Money moved"));
      var t3 = el("table", "breakdown"), tb3 = head(t3, ["", "#Amount ₹"]);
      [["Advanced to farmers", s.advanced], ["Paid to farmers", s.paidFarmers], ["Received from traders", s.received],
        ["Net credited to farmers from sales", s.farmerNet], ["Billed to traders", s.traderBilled]].forEach(function (r) {
        var tr = el("tr"); cell(tr, r[0]); cell(tr, rupees(r[1]), "num"); tb3.appendChild(tr);
      });
      box.appendChild(t3);
    }).catch(fail);
  }
  byId("form-summary").addEventListener("submit", function (ev) { ev.preventDefault(); flash(""); drawSummary(); });

  /* ---------- parties ---------- */

  function drawParties() {
    [["farmers", state.farmers], ["traders", state.traders]].forEach(function (g) {
      var table = byId(g[0]);
      clear(table);
      var tbody = head(table, ["No.", "Name", "Place", "Phone", "Licence", ""]);
      if (!g[1].length) emptyRow(tbody, 6, "None yet.");
      g[1].forEach(function (p) {
        var tr = el("tr");
        cell(tr, "#" + p.id, "mono"); cell(tr, p.name); cell(tr, p.place); cell(tr, p.phone); cell(tr, p.licence);
        cell(tr, "", "acts").appendChild(deleteButton(p.id, p.name));
        tbody.appendChild(tr);
      });
    });
  }

  byId("form-party").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("POST", "/api/party", { kind: byId("p-kind").value, name: val("p-name"), place: val("p-place"),
      phone: val("p-phone"), licence: val("p-licence") }).then(function (p) {
      flash(p.name + " added as a " + p.kind + ".", "ok");
      ["p-name", "p-place", "p-phone", "p-licence"].forEach(function (id) { byId(id).value = ""; });
      return load();
    }).catch(fail);
  });

  /* ---------- settings ---------- */

  var accounts = [["commission", "Commission (your income)"], ["market-fee", "Market fee (pass on)"], ["labour", "Labour (pass on)"], ["other", "Other"]];
  var bases = [["percent", "% of sale value"], ["per-quintal", "₹ per quintal"], ["per-bag", "₹ per bag"], ["per-lot", "₹ per lot"]];
  var payers = [["farmer", "Farmer (deducted)"], ["trader", "Trader (added to bill)"]];

  function selectOf(pairs, value, onChange, label) {
    var s = el("select");
    s.setAttribute("aria-label", label);
    pairs.forEach(function (p) { option(s, p[0], p[1]); });
    s.value = value;
    s.addEventListener("change", function () { onChange(s.value); });
    return s;
  }

  function drawTariff() {
    var table = byId("tariff");
    clear(table);
    var tbody = head(table, ["Charge", "Account", "Basis", "Rate", "Borne by", ""]);
    if (!tariff.length) emptyRow(tbody, 6, "No charges: lots will be sold with nothing added or deducted.");
    tariff.forEach(function (rule, i) {
      var tr = el("tr");
      var name = el("input"); name.type = "text"; name.value = rule.name; name.maxLength = 60; name.setAttribute("aria-label", "Charge name");
      name.addEventListener("input", function () { rule.name = name.value; });
      cell(tr, "").appendChild(name);
      cell(tr, "").appendChild(selectOf(accounts, rule.account, function (v) { rule.account = v; }, "Account"));
      cell(tr, "").appendChild(selectOf(bases, rule.basis, function (v) { rule.basis = v; }, "Basis"));
      var rate = el("input"); rate.type = "text"; rate.inputMode = "decimal"; rate.value = rule.rate; rate.setAttribute("aria-label", "Rate");
      rate.addEventListener("input", function () { rule.rate = rate.value; });
      cell(tr, "").appendChild(rate);
      cell(tr, "").appendChild(selectOf(payers, rule.payer, function (v) { rule.payer = v; }, "Borne by"));
      var rm = el("button", null, "Remove"); rm.type = "button";
      rm.addEventListener("click", function () { tariff.splice(i, 1); drawTariff(); });
      cell(tr, "", "acts").appendChild(rm);
      tbody.appendChild(tr);
    });
  }

  function toEditable(rules) {
    return rules.map(function (r) { return { name: r.name, account: r.account, basis: r.basis, rate: rateText(r), payer: r.payer }; });
  }

  function drawSettings() {
    var s = state.settings;
    byId("g-agent").value = s.agent; byId("g-firm").value = s.firm;
    byId("g-licence").value = s.licence; byId("g-market").value = s.market;
    byId("g-credit").value = String(s.traderCreditDays);
    tariff = toEditable(s.charges);
    drawTariff();
  }

  byId("t-add").addEventListener("click", function () {
    tariff.push({ name: "", account: "other", basis: "per-lot", rate: "0", payer: "farmer" });
    drawTariff();
  });
  byId("t-defaults").addEventListener("click", function () { tariff = toEditable(state.defaults); drawTariff(); });

  byId("form-settings").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("PUT", "/api/settings", { agent: val("g-agent"), firm: val("g-firm"), licence: val("g-licence"), market: val("g-market"),
      traderCreditDays: int("g-credit"), charges: tariff }).then(function () {
      flash("Settings saved. The tariff applies to sales recorded from now on.", "ok");
      return load();
    }).catch(fail);
  });

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
    if (name === "dues" && state) drawDues();
    if (name === "summary" && state) drawSummary();
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });

  /* ---------- start ---------- */

  load().then(function () {
    ["a-date", "s-date", "e-date", "d-asof"].forEach(function (id) { byId(id).value = state.today; });
    byId("sm-from").value = state.today.slice(0, 8) + "01";
    byId("sm-to").value = state.today;
  });
})();
