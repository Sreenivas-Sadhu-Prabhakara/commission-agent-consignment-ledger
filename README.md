# Commission-Agent Consignment Ledger

A free, single-binary ledger for mandi commission agents (arhtiyas): farmer consignments, lots sold to traders, commission, market fee and labour charges, advances, payments and receipts — with clean account statements for **both** sides of the counter.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)** — free, open-source tools for micro and small businesses in India and the Philippines. Explainer page: <https://sreenivas-sadhu-prabhakara.github.io/commission-agent-consignment-ledger/>

## What it does

A commission agent runs a running account with every farmer who consigns produce and every trader who buys it. One consignment is sold in several lots to several traders; each lot carries commission, market fee and labour charges, some borne by the farmer and some by the buyer; the farmer's advance is set off against the proceeds; each trader pays on their own schedule. Generic accounting software cannot model that. This tool does:

- **Arrivals** — farmer, commodity, weight, bags, vehicle.
- **Lots sold** — any number per consignment, each to a trader at a rate per quintal. It refuses to sell more than arrived (by weight or bags) or before the arrival date.
- **A tariff** of charges — each a percentage of sale value, per quintal, per bag or per lot; each borne by the farmer (deducted) or the trader (added to the bill); each tagged as commission (your income), market fee or labour (collected to pass on) or other. Charges are **frozen on each sale**, so a tariff change never rewrites an issued bill. A sale can be priced (the patti shown) before it is recorded.
- **Advances, payments, deductions, receipts, credit and debit notes.**
- **Statements** for any party and period: opening balance, every line with a running balance, each lot's sale value and that party's charges itemised, totals and closing position. Printable, and downloadable as CSV (formula-injection safe).
- **Trader dues, aged** — receipts set against the oldest bills first; each open bill with its due date and days late against a payment period you set.
- **Unsold produce** by consignment, and a **period summary** — arrivals, lots, sale value by commodity with weighted average rate, commission earned, market fee and labour collected, money moved, and what is payable to farmers / due from traders.

### Worked example (asserted in `internal/ledger/ledger_test.go`)

Example tariff: commission 2.5% and market fee 1% on the trader; hamali ₹10/bag and weighing ₹5/quintal on the farmer.

| | Lot 1 — 1,500 kg to Gupta Traders @ ₹2,425/qtl | Lot 2 — 1,000 kg to Bansal & Sons @ ₹2,450/qtl |
|---|---:|---:|
| Sale value | 36,375.00 | 24,500.00 |
| Farmer's deductions | 375.00 | 250.00 |
| **Net to farmer** | **36,000.00** | **24,250.00** |
| Trader's charges (909.38 + 363.75 / 612.50 + 245.00) | 1,273.13 | 857.50 |
| **Trader's bill** | **37,648.13** | **25,357.50** |

Ram Singh: −20,000 (advance) + 36,000 + 24,250 − 30,000 (payment) = **₹10,250.00 payable to him**. Gupta Traders paid ₹30,000; with a 7-day period, on 20 April ₹7,648.13 is 11 days overdue.

## Who it's for

Commission agents (arhtiyas / adatiyas) licensed in a regulated agricultural market in India who sell farmers' produce on consignment to licensed traders.

## The named rules it implements

Agricultural marketing is a State subject; each state regulates its markets under its own Act (e.g. the **Punjab Agricultural Produce Markets Act, 1961**; the **Maharashtra Agricultural Produce Marketing (Development and Regulation) Act, 1963**), its rules and each market committee's bye-laws. The Government of India's model **State/UT Agricultural Produce and Livestock Marketing (Promotion & Facilitation) Act, 2017** is adopted by states to differing degrees. Rates and payers differ by state and change, so **every figure is a user-editable parameter — check current rules**.

| Norm | How the tool handles it |
|---|---|
| Licensing of commission agents and traders by the market committee | Agent's and traders' licence numbers recorded and printed on statements (not verified) |
| Commission rate and who bears it | Tariff line: rate + payer you set — check current rules |
| Market fee on notified produce | Tariff line: rate + payer you set; totals reported as owed onward to the market committee — check current rules |
| Hamali, weighing and other bye-law charges | Tariff lines per bag / per quintal / per lot / percentage — check current rules |
| Period within which the buyer must pay | Trader payment period (days) you set; bills aged against it — check current rules |
| Itemised account to the farmer of sale value and deductions | Farmer statement and per-lot patti |

The example tariff a new ledger starts with (2.5%, 1%, ₹10/bag, ₹5/qtl) is illustrative only and labelled so in the interface.

## Install and run

Go 1.25+, standard library only.

```sh
go build -o commission-agent-consignment-ledger .
./commission-agent-consignment-ledger                      # http://127.0.0.1:8080/
./commission-agent-consignment-ledger -addr 127.0.0.1:8146 -data ~/mandi-ledger.json
go test ./...
```

Data lives in one JSON file (`-data`, default `./commission-agent-consignment-ledger-data.json`), written owner-only and atomically. Money is integer paise, weight integer grams, percentages integer basis points; each charge line is rounded half-up to the paisa. No outbound network calls of any kind.

Layout: `main.go` (flags, server), `server.go` (JSON API + embedded `web/`), `store.go` (atomic JSON file), `internal/ledger/` (pure domain logic + tests), `docs/` (GitHub Pages explainer).

## Scope and accuracy

- **Not** a full accounting package: no GST, TDS, income tax, cash book or bank reconciliation.
- **No interest** is charged on advances to farmers (a judgement call: interest on such advances is governed by state money-lending laws and practice varies; record it as a deduction if you charge it).
- Records cannot be edited — delete and re-enter. A party with history, or a consignment with lots sold, cannot be deleted.
- Receipts are applied to trader bills **oldest first**; a receipt cannot be pinned to a particular bill.
- Weights are as entered; no moisture or quality cut is computed (record a cut by entering the net weight sold, or a credit/debit note).
- One agent, one market, one ledger file; no multi-user access.
- Files nothing and connects to no market-committee, e-NAM or government system.
- It knows only what you enter. Not legal or tax advice — confirm every rate, payer and payment period with your market committee.

## Licence

MIT — see [LICENSE](LICENSE).
