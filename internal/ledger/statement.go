package ledger

import (
	"fmt"
	"sort"
	"strings"
)

// Every balance here is read from the agent's side of the counter: a positive
// balance is money the agent owes the party (sale proceeds not yet paid out to
// a farmer, an overpayment by a trader); a negative one is money the party
// owes the agent (an advance not yet recovered, a trader's unpaid bills).

// SaleDetail is the patti part of a statement line: the lot, and the charges
// that fall on this party's side of it.
type SaleDetail struct {
	ConsignmentID int          `json:"consignmentId"`
	Commodity     string       `json:"commodity"`
	Counterparty  string       `json:"counterparty"`
	Bags          int          `json:"bags"`
	Grams         int64        `json:"grams"`
	Rate          int64        `json:"rate"`
	Gross         int64        `json:"gross"`
	Charges       []ChargeLine `json:"charges"`
}

// Line is one row of a party's account.
type Line struct {
	Date      string      `json:"date"`
	ID        int         `json:"id"`
	Type      string      `json:"type"`
	Narration string      `json:"narration"`
	Debit     int64       `json:"debit"`  // reduces what the agent owes the party
	Credit    int64       `json:"credit"` // increases what the agent owes the party
	Balance   int64       `json:"balance"`
	Sale      *SaleDetail `json:"sale,omitempty"`
}

// Statement is a party's account over a period.
type Statement struct {
	Party       Party  `json:"party"`
	From        string `json:"from"`
	To          string `json:"to"`
	Opening     int64  `json:"opening"`
	Lines       []Line `json:"lines"`
	TotalDebit  int64  `json:"totalDebit"`
	TotalCredit int64  `json:"totalCredit"`
	Closing     int64  `json:"closing"`
	Position    string `json:"position"`
}

// postings lists every line that touches a party, in date order, with no
// running balance yet. Arrivals appear on a farmer's account as memo lines
// with no amount, so the statement shows the produce as well as the money.
func (b *Book) postings(p Party) []Line {
	names := map[int]string{}
	for _, q := range b.Parties {
		names[q.ID] = q.Name
	}
	consignments := map[int]Consignment{}
	for _, c := range b.Consignments {
		consignments[c.ID] = c
	}

	var out []Line
	if p.Kind == Farmer {
		for _, c := range b.Consignments {
			if c.FarmerID != p.ID {
				continue
			}
			narr := fmt.Sprintf("Arrival #%d: %s, %s kg", c.ID, c.Commodity, FormatKg(c.Grams))
			if c.Bags > 0 {
				narr += fmt.Sprintf(", %d bags", c.Bags)
			}
			if c.Vehicle != "" {
				narr += ", vehicle " + c.Vehicle
			}
			out = append(out, Line{Date: c.Date, ID: c.ID, Type: "arrival", Narration: narr})
		}
	}
	for _, s := range b.Sales {
		c := consignments[s.ConsignmentID]
		detail := &SaleDetail{ConsignmentID: c.ID, Commodity: c.Commodity, Bags: s.Bags,
			Grams: s.Grams, Rate: s.Rate, Gross: s.Gross, Charges: []ChargeLine{}}
		switch {
		case p.Kind == Farmer && c.FarmerID == p.ID:
			detail.Counterparty = names[s.TraderID]
			for _, l := range s.Charges {
				if l.Payer == PayerFarmer {
					detail.Charges = append(detail.Charges, l)
				}
			}
			out = append(out, Line{Date: s.Date, ID: s.ID, Type: "sale", Credit: s.Net(), Sale: detail,
				Narration: fmt.Sprintf("Sale #%d: %s kg %s to %s @ ₹%s/qtl", s.ID, FormatKg(s.Grams), c.Commodity, names[s.TraderID], FormatRupees(s.Rate))})
		case p.Kind == Trader && s.TraderID == p.ID:
			detail.Counterparty = names[c.FarmerID]
			for _, l := range s.Charges {
				if l.Payer == PayerTrader {
					detail.Charges = append(detail.Charges, l)
				}
			}
			out = append(out, Line{Date: s.Date, ID: s.ID, Type: "sale", Debit: s.Bill(), Sale: detail,
				Narration: fmt.Sprintf("Purchase #%d: %s kg %s of %s @ ₹%s/qtl", s.ID, FormatKg(s.Grams), c.Commodity, names[c.FarmerID], FormatRupees(s.Rate))})
		}
	}
	for _, e := range b.Entries {
		if e.PartyID != p.ID {
			continue
		}
		line := Line{Date: e.Date, ID: e.ID, Type: string(e.Kind), Narration: entryNarration(e)}
		if e.Kind.Sign() > 0 {
			line.Credit = e.Amount
		} else {
			line.Debit = e.Amount
		}
		out = append(out, line)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func entryNarration(e Entry) string {
	parts := []string{e.Kind.Label()}
	if e.Mode != "" {
		parts = append(parts, e.Mode)
	}
	if e.Ref != "" {
		parts = append(parts, "ref "+e.Ref)
	}
	out := strings.Join(parts, ", ")
	if e.Note != "" {
		out += " — " + e.Note
	}
	return out
}

// Statement builds a party's account from one date to another, inclusive.
// Either end may be empty: no from means from the beginning, no to means up to
// the latest record.
func (b *Book) Statement(partyID int, from, to string) (Statement, error) {
	p, ok := b.Party(partyID)
	if !ok {
		return Statement{}, fmt.Errorf("there is no party #%d", partyID)
	}
	if err := checkRange(&from, &to); err != nil {
		return Statement{}, err
	}
	st := Statement{Party: p, From: from, To: to, Lines: []Line{}}
	for _, l := range b.postings(p) {
		if from != "" && l.Date < from {
			st.Opening += l.Credit - l.Debit
			continue
		}
		if to != "" && l.Date > to {
			break
		}
		st.Lines = append(st.Lines, l)
	}
	balance := st.Opening
	for i := range st.Lines {
		balance += st.Lines[i].Credit - st.Lines[i].Debit
		st.Lines[i].Balance = balance
		st.TotalCredit += st.Lines[i].Credit
		st.TotalDebit += st.Lines[i].Debit
	}
	st.Closing = balance
	st.Position = Position(p, balance)
	return st, nil
}

// Position puts a balance into words for the party it belongs to.
func Position(p Party, balance int64) string {
	switch {
	case balance > 0:
		return fmt.Sprintf("₹%s payable to %s", FormatRupees(balance), p.Name)
	case balance < 0:
		return fmt.Sprintf("₹%s due from %s", FormatRupees(-balance), p.Name)
	}
	return "settled — nothing due either way"
}

func checkRange(from, to *string) error {
	var err error
	if strings.TrimSpace(*from) != "" {
		if *from, err = ParseDate(*from); err != nil {
			return err
		}
	} else {
		*from = ""
	}
	if strings.TrimSpace(*to) != "" {
		if *to, err = ParseDate(*to); err != nil {
			return err
		}
	} else {
		*to = ""
	}
	if *from != "" && *to != "" && *to < *from {
		return fmt.Errorf("the period ends on %s, before it starts on %s", *to, *from)
	}
	return nil
}

// Balance is a party's balance at the end of a day (empty asOf: everything).
func (b *Book) Balance(p Party, asOf string) int64 {
	var total int64
	for _, l := range b.postings(p) {
		if asOf != "" && l.Date > asOf {
			break
		}
		total += l.Credit - l.Debit
	}
	return total
}

// PartyBalance is one row of the balances list.
type PartyBalance struct {
	Party    Party  `json:"party"`
	Balance  int64  `json:"balance"`
	Position string `json:"position"`
}

// Balances lists every party's balance at the end of asOf, farmers first, each
// side by name.
func (b *Book) Balances(asOf string) []PartyBalance {
	out := []PartyBalance{}
	for _, kind := range []PartyKind{Farmer, Trader} {
		for _, p := range b.PartiesOf(kind) {
			bal := b.Balance(p, asOf)
			out = append(out, PartyBalance{Party: p, Balance: bal, Position: Position(p, bal)})
		}
	}
	return out
}

// ---------- trader bills and ageing ----------

// OpenBill is a trader's bill (a lot bought, or a debit note) with what is
// still unpaid on it.
type OpenBill struct {
	ID          int    `json:"id"`
	Date        string `json:"date"`
	Due         string `json:"due"`
	Narration   string `json:"narration"`
	Amount      int64  `json:"amount"`
	Outstanding int64  `json:"outstanding"`
	DaysOverdue int    `json:"daysOverdue"`
}

// TraderAgeing is what one trader still owes, bill by bill.
type TraderAgeing struct {
	Party       Party      `json:"party"`
	Outstanding int64      `json:"outstanding"`
	Overdue     int64      `json:"overdue"`
	Unapplied   int64      `json:"unapplied"` // paid ahead of any bill
	Bills       []OpenBill `json:"bills"`
}

// Ageing settles a trader's receipts and credit notes against their bills
// oldest first — the usual mandi practice when a payment does not name the
// bill — and reports what is left open on each, and how late, at the end of
// asOf. A bill falls due creditDays after the day of sale.
func (b *Book) Ageing(p Party, asOf string, creditDays int) TraderAgeing {
	out := TraderAgeing{Party: p, Bills: []OpenBill{}}
	var bills []OpenBill
	var credits int64
	for _, l := range b.postings(p) {
		if asOf != "" && l.Date > asOf {
			break
		}
		if l.Debit > 0 {
			bills = append(bills, OpenBill{ID: l.ID, Date: l.Date, Due: AddDays(l.Date, creditDays),
				Narration: l.Narration, Amount: l.Debit, Outstanding: l.Debit})
		}
		credits += l.Credit
	}
	for i := range bills {
		applied := min(credits, bills[i].Outstanding)
		bills[i].Outstanding -= applied
		credits -= applied
	}
	out.Unapplied = credits
	for _, bill := range bills {
		if bill.Outstanding == 0 {
			continue
		}
		if asOf != "" && asOf > bill.Due {
			bill.DaysOverdue = DaysBetween(bill.Due, asOf)
			out.Overdue += bill.Outstanding
		}
		out.Outstanding += bill.Outstanding
		out.Bills = append(out.Bills, bill)
	}
	return out
}

// AgeingAll reports every trader with an open bill or unapplied money, most
// overdue first.
func (b *Book) AgeingAll(asOf string) []TraderAgeing {
	out := []TraderAgeing{}
	for _, p := range b.PartiesOf(Trader) {
		a := b.Ageing(p, asOf, b.Settings.TraderCreditDays)
		if a.Outstanding > 0 || a.Unapplied > 0 {
			out = append(out, a)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Overdue > out[j].Overdue })
	return out
}

// ---------- unsold stock ----------

// StockRow is a consignment with produce still unsold.
type StockRow struct {
	Consignment Consignment `json:"consignment"`
	Farmer      string      `json:"farmer"`
	SoldGrams   int64       `json:"soldGrams"`
	LeftGrams   int64       `json:"leftGrams"`
	LeftBags    int         `json:"leftBags"`
	DaysWaiting int         `json:"daysWaiting"`
}

// Unsold lists consignments not yet fully sold, oldest arrival first. Produce
// that sits unsold is the farmer's, and the farmer will ask about it.
func (b *Book) Unsold(asOf string) []StockRow {
	out := []StockRow{}
	for _, c := range b.Consignments {
		if asOf != "" && c.Date > asOf {
			continue
		}
		var soldG int64
		soldB := 0
		for _, s := range b.Sales {
			if s.ConsignmentID == c.ID && (asOf == "" || s.Date <= asOf) {
				soldG += s.Grams
				soldB += s.Bags
			}
		}
		if soldG >= c.Grams {
			continue
		}
		farmer, _ := b.Party(c.FarmerID)
		row := StockRow{Consignment: c, Farmer: farmer.Name, SoldGrams: soldG,
			LeftGrams: c.Grams - soldG, LeftBags: max(c.Bags-soldB, 0)}
		if asOf != "" {
			row.DaysWaiting = DaysBetween(c.Date, asOf)
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Consignment.Date != out[j].Consignment.Date {
			return out[i].Consignment.Date < out[j].Consignment.Date
		}
		return out[i].Consignment.ID < out[j].Consignment.ID
	})
	return out
}

// ---------- the agent's own summary ----------

// ChargeTotal is one tariff line summed over a period.
type ChargeTotal struct {
	Name    string  `json:"name"`
	Account Account `json:"account"`
	Payer   Payer   `json:"payer"`
	Amount  int64   `json:"amount"`
}

// CommodityTotal is one commodity's trade over a period.
type CommodityTotal struct {
	Commodity string `json:"commodity"`
	Lots      int    `json:"lots"`
	Grams     int64  `json:"grams"`
	Gross     int64  `json:"gross"`
	AvgRate   int64  `json:"avgRate"` // paise per quintal, weighted by weight
}

// Summary is the agent's view of a period: what came in, what was sold, what
// was earned, and what is held for others.
type Summary struct {
	From         string           `json:"from"`
	To           string           `json:"to"`
	Arrivals     int              `json:"arrivals"`
	ArrivedGrams int64            `json:"arrivedGrams"`
	Lots         int              `json:"lots"`
	SoldGrams    int64            `json:"soldGrams"`
	Gross        int64            `json:"gross"`
	FarmerNet    int64            `json:"farmerNet"`
	TraderBilled int64            `json:"traderBilled"`
	Commodities  []CommodityTotal `json:"commodities"`
	Charges      []ChargeTotal    `json:"charges"`
	Commission   int64            `json:"commission"` // the agent's own income
	MarketFee    int64            `json:"marketFee"`  // owed onward to the market committee
	Labour       int64            `json:"labour"`     // owed onward to hamals and weighmen
	OtherCharges int64            `json:"otherCharges"`
	Advanced     int64            `json:"advanced"`
	PaidFarmers  int64            `json:"paidFarmers"`
	Received     int64            `json:"received"`

	// Positions at the end of the period (or of everything recorded).
	PayableFarmers     int64 `json:"payableFarmers"`
	RecoverableFarmers int64 `json:"recoverableFarmers"`
	ReceivableTraders  int64 `json:"receivableTraders"`
	OverdueTraders     int64 `json:"overdueTraders"`
}

// Summarise totals a period, inclusive at both ends.
func (b *Book) Summarise(from, to string) (Summary, error) {
	if err := checkRange(&from, &to); err != nil {
		return Summary{}, err
	}
	in := func(date string) bool { return (from == "" || date >= from) && (to == "" || date <= to) }
	sum := Summary{From: from, To: to, Commodities: []CommodityTotal{}, Charges: []ChargeTotal{}}

	for _, c := range b.Consignments {
		if in(c.Date) {
			sum.Arrivals++
			sum.ArrivedGrams += c.Grams
		}
	}
	byCommodity := map[string]*CommodityTotal{}
	var commodityOrder []string
	byCharge := map[string]*ChargeTotal{}
	var chargeOrder []string
	for _, s := range b.Sales {
		if !in(s.Date) {
			continue
		}
		c, _ := b.Consignment(s.ConsignmentID)
		sum.Lots++
		sum.SoldGrams += s.Grams
		sum.Gross += s.Gross
		sum.FarmerNet += s.Net()
		sum.TraderBilled += s.Bill()

		key := strings.ToLower(c.Commodity)
		ct, ok := byCommodity[key]
		if !ok {
			ct = &CommodityTotal{Commodity: c.Commodity}
			byCommodity[key] = ct
			commodityOrder = append(commodityOrder, key)
		}
		ct.Lots++
		ct.Grams += s.Grams
		ct.Gross += s.Gross

		for _, l := range s.Charges {
			k := strings.ToLower(l.Name) + "\x00" + string(l.Payer)
			t, ok := byCharge[k]
			if !ok {
				t = &ChargeTotal{Name: l.Name, Account: l.Account, Payer: l.Payer}
				byCharge[k] = t
				chargeOrder = append(chargeOrder, k)
			}
			t.Amount += l.Amount
			switch l.Account {
			case AccountCommission:
				sum.Commission += l.Amount
			case AccountMarketFee:
				sum.MarketFee += l.Amount
			case AccountLabour:
				sum.Labour += l.Amount
			default:
				sum.OtherCharges += l.Amount
			}
		}
	}
	for _, k := range commodityOrder {
		ct := byCommodity[k]
		if ct.Grams > 0 {
			ct.AvgRate = mulDiv(ct.Gross, GramsPerQuintal, ct.Grams)
		}
		sum.Commodities = append(sum.Commodities, *ct)
	}
	for _, k := range chargeOrder {
		sum.Charges = append(sum.Charges, *byCharge[k])
	}
	for _, e := range b.Entries {
		if !in(e.Date) {
			continue
		}
		switch e.Kind {
		case Advance:
			sum.Advanced += e.Amount
		case Payment:
			sum.PaidFarmers += e.Amount
		case Receipt:
			sum.Received += e.Amount
		}
	}
	for _, pb := range b.Balances(to) {
		switch {
		case pb.Party.Kind == Farmer && pb.Balance > 0:
			sum.PayableFarmers += pb.Balance
		case pb.Party.Kind == Farmer && pb.Balance < 0:
			sum.RecoverableFarmers -= pb.Balance
		case pb.Party.Kind == Trader && pb.Balance < 0:
			sum.ReceivableTraders -= pb.Balance
		}
	}
	asOf := to
	if asOf == "" {
		asOf = Today()
	}
	for _, a := range b.AgeingAll(asOf) {
		sum.OverdueTraders += a.Overdue
	}
	return sum, nil
}
