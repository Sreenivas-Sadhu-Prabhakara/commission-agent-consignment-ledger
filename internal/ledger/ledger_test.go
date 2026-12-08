package ledger

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// worked builds the worked example used in the README and the explainer page:
// one farmer, two traders, one wheat consignment sold in two lots under the
// example tariff (commission 2.5% and market fee 1% on the trader; hamali ₹10 a
// bag and weighing ₹5 a quintal on the farmer).
type worked struct {
	b                  *Book
	ram, gupta, bansal Party
	wheat              Consignment
	lot1, lot2         Sale
}

func mustBook(t *testing.T) worked {
	t.Helper()
	w := worked{b: New()}
	w.b.Settings.TraderCreditDays = 7
	var err error
	if w.ram, err = w.b.AddParty(PartyInput{Kind: Farmer, Name: "Ram Singh", Place: "Khanna"}); err != nil {
		t.Fatal(err)
	}
	if w.gupta, err = w.b.AddParty(PartyInput{Kind: Trader, Name: "Gupta Traders", Licence: "T-118"}); err != nil {
		t.Fatal(err)
	}
	if w.bansal, err = w.b.AddParty(PartyInput{Kind: Trader, Name: "Bansal & Sons"}); err != nil {
		t.Fatal(err)
	}
	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(w.b.AddEntry(EntryInput{Date: "2026-03-15", PartyID: w.ram.ID, Kind: Advance, Amount: "20,000", Mode: "cash"}))
	if w.wheat, err = w.b.AddConsignment(ConsignmentInput{Date: "2026-04-01", FarmerID: w.ram.ID, Commodity: "Wheat", Bags: 50, Weight: "2500"}); err != nil {
		t.Fatal(err)
	}
	if w.lot1, err = w.b.AddSale(SaleInput{Date: "2026-04-02", ConsignmentID: w.wheat.ID, TraderID: w.gupta.ID, Bags: 30, Weight: "1500", Rate: "2425"}); err != nil {
		t.Fatal(err)
	}
	if w.lot2, err = w.b.AddSale(SaleInput{Date: "2026-04-03", ConsignmentID: w.wheat.ID, TraderID: w.bansal.ID, Bags: 20, Weight: "1000", Rate: "2450"}); err != nil {
		t.Fatal(err)
	}
	must(w.b.AddEntry(EntryInput{Date: "2026-04-05", PartyID: w.ram.ID, Kind: Payment, Amount: "30000", Mode: "bank"}))
	must(w.b.AddEntry(EntryInput{Date: "2026-04-10", PartyID: w.gupta.ID, Kind: Receipt, Amount: "30000", Mode: "RTGS"}))
	return w
}

func TestWorkedExampleLots(t *testing.T) {
	w := mustBook(t)
	checks := []struct {
		name      string
		got, want int64
	}{
		{"lot 1 gross", w.lot1.Gross, 3637500},
		{"lot 1 farmer deductions", w.lot1.FarmerDeductions(), 37500},
		{"lot 1 net to farmer", w.lot1.Net(), 3600000},
		{"lot 1 trader charges", w.lot1.TraderCharges(), 90938 + 36375},
		{"lot 1 trader bill", w.lot1.Bill(), 3764813},
		{"lot 2 gross", w.lot2.Gross, 2450000},
		{"lot 2 net to farmer", w.lot2.Net(), 2425000},
		{"lot 2 trader bill", w.lot2.Bill(), 2535750},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %s, want %s", c.name, FormatRupees(c.got), FormatRupees(c.want))
		}
	}
	if len(w.lot1.Charges) != 4 {
		t.Fatalf("lot 1 carries %d charge lines, want 4: %+v", len(w.lot1.Charges), w.lot1.Charges)
	}
}

func TestFarmerStatement(t *testing.T) {
	w := mustBook(t)
	st, err := w.b.Statement(w.ram.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	// advance, arrival, two sales, payment
	if len(st.Lines) != 5 {
		t.Fatalf("got %d lines: %+v", len(st.Lines), st.Lines)
	}
	wantTypes := []string{"advance", "arrival", "sale", "sale", "payment"}
	wantBal := []int64{-2000000, -2000000, 1600000, 4025000, 1025000}
	for i, l := range st.Lines {
		if l.Type != wantTypes[i] || l.Balance != wantBal[i] {
			t.Errorf("line %d = %s balance %s, want %s balance %s", i, l.Type, FormatRupees(l.Balance), wantTypes[i], FormatRupees(wantBal[i]))
		}
	}
	if st.Closing != 1025000 || !strings.Contains(st.Position, "payable to Ram Singh") {
		t.Errorf("closing %s %q", FormatRupees(st.Closing), st.Position)
	}
	if st.TotalCredit != 6025000 || st.TotalDebit != 5000000 {
		t.Errorf("totals credit %d debit %d", st.TotalCredit, st.TotalDebit)
	}
	// The farmer's patti shows only the farmer's own deductions.
	sale := st.Lines[2].Sale
	if sale == nil || sale.Counterparty != "Gupta Traders" || len(sale.Charges) != 2 {
		t.Fatalf("sale detail %+v", sale)
	}
	for _, c := range sale.Charges {
		if c.Payer != PayerFarmer {
			t.Errorf("trader charge %q leaked onto the farmer's patti", c.Name)
		}
	}
}

func TestStatementPeriodCarriesOpeningBalance(t *testing.T) {
	w := mustBook(t)
	st, err := w.b.Statement(w.ram.ID, "2026-04-03", "2026-04-04")
	if err != nil {
		t.Fatal(err)
	}
	if st.Opening != 1600000 {
		t.Errorf("opening = %s, want 16,000.00", FormatRupees(st.Opening))
	}
	if len(st.Lines) != 1 || st.Closing != 4025000 {
		t.Errorf("lines %d closing %s", len(st.Lines), FormatRupees(st.Closing))
	}
	if _, err := w.b.Statement(w.ram.ID, "2026-04-05", "2026-04-01"); err == nil {
		t.Error("a backwards period was accepted")
	}
	if _, err := w.b.Statement(999, "", ""); err == nil {
		t.Error("an unknown party was accepted")
	}
}

func TestTraderStatementAndAgeing(t *testing.T) {
	w := mustBook(t)
	st, err := w.b.Statement(w.gupta.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if st.Closing != -764813 || !strings.Contains(st.Position, "due from Gupta Traders") {
		t.Errorf("closing %s %q", FormatRupees(st.Closing), st.Position)
	}
	if sale := st.Lines[0].Sale; sale == nil || sale.Counterparty != "Ram Singh" || len(sale.Charges) != 2 || sale.Charges[0].Payer != PayerTrader {
		t.Errorf("trader sale detail %+v", st.Lines[0].Sale)
	}

	a := w.b.Ageing(w.gupta, "2026-04-20", 7)
	if a.Outstanding != 764813 || a.Overdue != 764813 || len(a.Bills) != 1 {
		t.Fatalf("ageing %+v", a)
	}
	if bill := a.Bills[0]; bill.Due != "2026-04-09" || bill.DaysOverdue != 11 || bill.Amount != 3764813 {
		t.Errorf("bill %+v", bill)
	}
	// On the due date itself, the bill is open but not overdue.
	if a := w.b.Ageing(w.gupta, "2026-04-09", 7); a.Overdue != 0 || a.Outstanding != 3764813 {
		t.Errorf("on the due date: %+v", a)
	}
}

func TestAgeingSettlesOldestFirst(t *testing.T) {
	w := mustBook(t)
	c, err := w.b.AddConsignment(ConsignmentInput{Date: "2026-04-11", FarmerID: w.ram.ID, Commodity: "Wheat", Weight: "100"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.b.AddSale(SaleInput{Date: "2026-04-12", ConsignmentID: c.ID, TraderID: w.gupta.ID, Weight: "100", Rate: "2400"}); err != nil {
		t.Fatal(err)
	}
	// Second receipt clears the rest of the first bill and part of the second.
	if _, err := w.b.AddEntry(EntryInput{Date: "2026-04-15", PartyID: w.gupta.ID, Kind: Receipt, Amount: "8000"}); err != nil {
		t.Fatal(err)
	}
	a := w.b.Ageing(w.gupta, "2026-04-30", 7)
	if len(a.Bills) != 1 {
		t.Fatalf("open bills %+v", a.Bills)
	}
	// bill 2: ₹2,400 + 2.5% (60) + 1% (24) = ₹2,484; paid 8,000 − 7,648.13 = 351.87
	if a.Bills[0].Amount != 248400 || a.Bills[0].Outstanding != 248400-35187 {
		t.Errorf("second bill %+v", a.Bills[0])
	}
	// Overpay: the excess is reported as unapplied, not as a negative bill.
	if _, err := w.b.AddEntry(EntryInput{Date: "2026-04-16", PartyID: w.gupta.ID, Kind: Receipt, Amount: "3000"}); err != nil {
		t.Fatal(err)
	}
	a = w.b.Ageing(w.gupta, "2026-04-30", 7)
	if len(a.Bills) != 0 || a.Unapplied != 300000-(248400-35187) {
		t.Errorf("after overpayment %+v", a)
	}
	if all := w.b.AgeingAll("2026-04-30"); len(all) != 2 {
		t.Errorf("AgeingAll lists %d traders, want 2 (Bansal unpaid, Gupta in credit)", len(all))
	}
}

func TestSaleValidation(t *testing.T) {
	w := mustBook(t)
	c, _ := w.b.AddConsignment(ConsignmentInput{Date: "2026-05-01", FarmerID: w.ram.ID, Commodity: "Mustard", Bags: 10, Weight: "500"})
	base := SaleInput{Date: "2026-05-02", ConsignmentID: c.ID, TraderID: w.gupta.ID, Bags: 4, Weight: "200", Rate: "5650"}
	bad := map[string]func(s *SaleInput){
		"oversold weight":        func(s *SaleInput) { s.Weight = "500.001" },
		"oversold bags":          func(s *SaleInput) { s.Bags = 11 },
		"sold before arrival":    func(s *SaleInput) { s.Date = "2026-04-30" },
		"sold to a farmer":       func(s *SaleInput) { s.TraderID = w.ram.ID },
		"unknown consignment":    func(s *SaleInput) { s.ConsignmentID = 999 },
		"zero rate":              func(s *SaleInput) { s.Rate = "0" },
		"zero weight":            func(s *SaleInput) { s.Weight = "0" },
		"bad date":               func(s *SaleInput) { s.Date = "2026-05-32" },
		"negative bags":          func(s *SaleInput) { s.Bags = -1 },
		"too many rate decimals": func(s *SaleInput) { s.Rate = "5650.001" },
	}
	for name, mutate := range bad {
		in := base
		mutate(&in)
		if _, err := w.b.AddSale(in); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := w.b.AddSale(base); err != nil {
		t.Fatal(err)
	}
	// What is left can still be sold, to the gram, and no more.
	if _, err := w.b.AddSale(SaleInput{Date: "2026-05-02", ConsignmentID: c.ID, TraderID: w.bansal.ID, Bags: 6, Weight: "300", Rate: "5600"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.b.AddSale(SaleInput{Date: "2026-05-03", ConsignmentID: c.ID, TraderID: w.bansal.ID, Weight: "0.001", Rate: "5600"}); err == nil {
		t.Error("sold more than the consignment held")
	}
}

func TestPriceSaleRecordsNothing(t *testing.T) {
	w := mustBook(t)
	before := len(w.b.Sales)
	nextID := w.b.NextID
	c, _ := w.b.AddConsignment(ConsignmentInput{Date: "2026-05-01", FarmerID: w.ram.ID, Commodity: "Gram", Weight: "100"})
	s, err := w.b.PriceSale(SaleInput{Date: "2026-05-01", ConsignmentID: c.ID, TraderID: w.gupta.ID, Weight: "100", Rate: "5000"})
	if err != nil || s.Gross != 500000 || s.ID != 0 {
		t.Fatalf("PriceSale = %+v, %v", s, err)
	}
	if len(w.b.Sales) != before || w.b.NextID != nextID+1 {
		t.Error("pricing a sale changed the ledger")
	}
}

func TestEntryValidation(t *testing.T) {
	w := mustBook(t)
	bad := []EntryInput{
		{Date: "2026-04-01", PartyID: w.gupta.ID, Kind: Advance, Amount: "100"},
		{Date: "2026-04-01", PartyID: w.gupta.ID, Kind: Payment, Amount: "100"},
		{Date: "2026-04-01", PartyID: w.ram.ID, Kind: Receipt, Amount: "100"},
		{Date: "2026-04-01", PartyID: w.ram.ID, Kind: "loan", Amount: "100"},
		{Date: "2026-04-01", PartyID: w.ram.ID, Kind: Advance, Amount: "0"},
		{Date: "2026-04-01", PartyID: w.ram.ID, Kind: Advance, Amount: "-5"},
		{Date: "", PartyID: w.ram.ID, Kind: Advance, Amount: "5"},
		{Date: "2026-04-01", PartyID: 999, Kind: Advance, Amount: "5"},
	}
	for _, in := range bad {
		if _, err := w.b.AddEntry(in); err == nil {
			t.Errorf("accepted %+v", in)
		}
	}
	// Notes work for both sides, in both directions.
	for _, in := range []EntryInput{
		{Date: "2026-04-20", PartyID: w.gupta.ID, Kind: CreditNote, Amount: "48.13", Note: "moisture claim"},
		{Date: "2026-04-20", PartyID: w.ram.ID, Kind: DebitNote, Amount: "25", Note: "gunny bags"},
		{Date: "2026-04-20", PartyID: w.ram.ID, Kind: Deduction, Amount: "1200", Note: "seed on credit"},
	} {
		if _, err := w.b.AddEntry(in); err != nil {
			t.Errorf("%+v: %v", in, err)
		}
	}
	if got := w.b.Balance(w.gupta, ""); got != -764813+4813 {
		t.Errorf("Gupta balance %s", FormatRupees(got))
	}
	if got := w.b.Balance(w.ram, ""); got != 1025000-2500-120000 {
		t.Errorf("Ram balance %s", FormatRupees(got))
	}
}

func TestPartyAndConsignmentValidation(t *testing.T) {
	w := mustBook(t)
	if _, err := w.b.AddParty(PartyInput{Kind: Farmer, Name: " ram singh ", Place: "KHANNA"}); err == nil {
		t.Error("a duplicate farmer was accepted")
	}
	if _, err := w.b.AddParty(PartyInput{Kind: Trader, Name: "Ram Singh", Place: "Khanna"}); err != nil {
		t.Errorf("a trader may share a farmer's name: %v", err)
	}
	if _, err := w.b.AddParty(PartyInput{Kind: "buyer", Name: "X"}); err == nil {
		t.Error("an unknown party kind was accepted")
	}
	if _, err := w.b.AddParty(PartyInput{Kind: Farmer, Name: "  "}); err == nil {
		t.Error("a blank name was accepted")
	}
	p, _ := w.b.AddParty(PartyInput{Kind: Farmer, Name: "A\x00B\nC"})
	if p.Name != "A B C" {
		t.Errorf("control characters not cleaned: %q", p.Name)
	}
	for _, in := range []ConsignmentInput{
		{Date: "2026-04-01", FarmerID: w.gupta.ID, Commodity: "Wheat", Weight: "10"},
		{Date: "2026-04-01", FarmerID: w.ram.ID, Commodity: "", Weight: "10"},
		{Date: "2026-04-01", FarmerID: w.ram.ID, Commodity: "Wheat", Weight: "0"},
		{Date: "2026-04-01", FarmerID: w.ram.ID, Commodity: "Wheat", Weight: "10", Bags: -2},
		{Date: "1/4/2026", FarmerID: w.ram.ID, Commodity: "Wheat", Weight: "10"},
	} {
		if _, err := w.b.AddConsignment(in); err == nil {
			t.Errorf("accepted %+v", in)
		}
	}
}

func TestDeleteGuardsHistory(t *testing.T) {
	w := mustBook(t)
	if err := w.b.Delete(w.ram.ID); err == nil {
		t.Error("deleted a farmer with history")
	}
	if err := w.b.Delete(w.wheat.ID); err == nil {
		t.Error("deleted a consignment with lots sold from it")
	}
	if err := w.b.Delete(w.lot2.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.b.Delete(w.lot1.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.b.Delete(w.wheat.ID); err != nil {
		t.Errorf("consignment with no lots left: %v", err)
	}
	if err := w.b.Delete(w.bansal.ID); err != nil {
		t.Errorf("trader with no records left: %v", err)
	}
	if err := w.b.Delete(12345); err == nil {
		t.Error("deleted a record that does not exist")
	}
}

func TestTariffChangeDoesNotRewriteIssuedBills(t *testing.T) {
	w := mustBook(t)
	err := w.b.SetSettings(Settings{TraderCreditDays: 3, Charges: []ChargeRule{
		{Name: "Commission", Account: AccountCommission, Basis: BasisPercent, Rate: 200, Payer: PayerFarmer},
	}})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := w.b.Statement(w.ram.ID, "", "")
	if st.Closing != 1025000 {
		t.Errorf("an earlier patti changed after the tariff did: closing %s", FormatRupees(st.Closing))
	}
	c, _ := w.b.AddConsignment(ConsignmentInput{Date: "2026-05-01", FarmerID: w.ram.ID, Commodity: "Wheat", Weight: "100"})
	s, err := w.b.AddSale(SaleInput{Date: "2026-05-01", ConsignmentID: c.ID, TraderID: w.gupta.ID, Weight: "100", Rate: "2400"})
	if err != nil {
		t.Fatal(err)
	}
	if s.Net() != 240000-4800 || s.Bill() != 240000 {
		t.Errorf("new tariff: net %d bill %d", s.Net(), s.Bill())
	}
}

func TestSettingsValidation(t *testing.T) {
	b := New()
	bad := []Settings{
		{TraderCreditDays: -1},
		{TraderCreditDays: 366},
		{Charges: []ChargeRule{{Name: "", Account: AccountOther, Basis: BasisPerLot, Payer: PayerFarmer}}},
		{Charges: []ChargeRule{{Name: "Fee", Account: "tax", Basis: BasisPerLot, Payer: PayerFarmer}}},
		{Charges: []ChargeRule{{Name: "Fee", Account: AccountOther, Basis: "per-kg", Payer: PayerFarmer}}},
		{Charges: []ChargeRule{{Name: "Fee", Account: AccountOther, Basis: BasisPerLot, Payer: "agent"}}},
		{Charges: []ChargeRule{{Name: "Fee", Account: AccountOther, Basis: BasisPercent, Rate: 10001, Payer: PayerFarmer}}},
		{Charges: []ChargeRule{{Name: "Fee", Account: AccountOther, Basis: BasisPerLot, Rate: -1, Payer: PayerFarmer}}},
		{Charges: []ChargeRule{
			{Name: "Fee", Account: AccountOther, Basis: BasisPerLot, Rate: 1, Payer: PayerFarmer},
			{Name: " fee", Account: AccountOther, Basis: BasisPerLot, Rate: 1, Payer: PayerTrader},
		}},
	}
	for i, s := range bad {
		if err := b.SetSettings(s); err == nil {
			t.Errorf("case %d accepted: %+v", i, s)
		}
	}
	if len(b.Settings.Charges) != len(DefaultCharges()) {
		t.Error("a rejected settings change altered the tariff")
	}
}

func TestChargeBases(t *testing.T) {
	gross, grams, bags := int64(3637500), int64(1_500_000), 30
	cases := []struct {
		rule ChargeRule
		want int64
	}{
		{ChargeRule{Basis: BasisPercent, Rate: 250}, 90938},
		{ChargeRule{Basis: BasisPerQuintal, Rate: 500}, 7500},
		{ChargeRule{Basis: BasisPerBag, Rate: 1000}, 30000},
		{ChargeRule{Basis: BasisPerLot, Rate: 5000}, 5000},
	}
	for _, c := range cases {
		if got := c.rule.Amount(gross, grams, bags); got != c.want {
			t.Errorf("%s: %d, want %d", c.rule.Basis, got, c.want)
		}
	}
	// A loose lot (no bags) gets no per-bag line at all.
	lines := ComputeCharges(DefaultCharges(), gross, grams, 0)
	for _, l := range lines {
		if strings.HasPrefix(l.Name, "Hamali") {
			t.Error("a per-bag charge appeared on a loose lot")
		}
	}
	if len(lines) != 3 {
		t.Errorf("got %d lines", len(lines))
	}
}

func TestUnsold(t *testing.T) {
	w := mustBook(t)
	if rows := w.b.Unsold("2026-04-02"); len(rows) != 1 || rows[0].LeftGrams != 1_000_000 || rows[0].LeftBags != 20 || rows[0].DaysWaiting != 1 {
		t.Errorf("on 2 April: %+v", rows)
	}
	if rows := w.b.Unsold("2026-04-30"); len(rows) != 0 {
		t.Errorf("fully sold consignment still listed: %+v", rows)
	}
	if rows := w.b.Unsold("2026-03-31"); len(rows) != 0 {
		t.Errorf("a consignment listed before it arrived: %+v", rows)
	}
}

func TestSummary(t *testing.T) {
	w := mustBook(t)
	s, err := w.b.Summarise("2026-04-01", "2026-04-30")
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name      string
		got, want int64
	}{
		{"arrivals", int64(s.Arrivals), 1},
		{"lots", int64(s.Lots), 2},
		{"sold grams", s.SoldGrams, 2_500_000},
		{"gross", s.Gross, 6087500},
		{"commission", s.Commission, 90938 + 61250},
		{"market fee", s.MarketFee, 36375 + 24500},
		{"labour", s.Labour, 37500 + 25000},
		{"farmer net", s.FarmerNet, 6025000},
		{"trader billed", s.TraderBilled, 3764813 + 2535750},
		{"advanced (before the period)", s.Advanced, 0},
		{"paid farmers", s.PaidFarmers, 3000000},
		{"received", s.Received, 3000000},
		{"payable to farmers", s.PayableFarmers, 1025000},
		{"receivable from traders", s.ReceivableTraders, 764813 + 2535750},
		{"overdue at 30 April", s.OverdueTraders, 764813 + 2535750},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}
	if len(s.Commodities) != 1 || s.Commodities[0].AvgRate != 243500 {
		t.Errorf("commodities %+v", s.Commodities)
	}
	// Every paisa of the sale is accounted for: what the traders were billed
	// equals what the farmers were credited plus every charge collected.
	if s.TraderBilled != s.FarmerNet+s.Commission+s.MarketFee+s.Labour+s.OtherCharges {
		t.Error("the sale does not balance")
	}
	if _, err := w.b.Summarise("2026-05-01", "2026-04-01"); err == nil {
		t.Error("a backwards period was accepted")
	}
}

func TestNormaliseRepairsLoadedFile(t *testing.T) {
	raw := `{"parties":[{"id":7,"kind":"farmer","name":"A"}],"sales":[{"id":9}],"nextId":2}`
	b := &Book{}
	if err := json.Unmarshal([]byte(raw), b); err != nil {
		t.Fatal(err)
	}
	b.Normalise()
	if b.NextID != 10 || b.Entries == nil || b.Consignments == nil || b.Sales[0].Charges == nil {
		t.Errorf("normalise: %+v", b)
	}
	p, _ := b.AddParty(PartyInput{Kind: Trader, Name: "B"})
	if p.ID != 10 {
		t.Errorf("new ID %d collides", p.ID)
	}
}

func TestStatementCSV(t *testing.T) {
	w := mustBook(t)
	if _, err := w.b.AddEntry(EntryInput{Date: "2026-04-20", PartyID: w.ram.ID, Kind: Deduction, Amount: "10", Note: "=HYPERLINK(\"x\")"}); err != nil {
		t.Fatal(err)
	}
	st, _ := w.b.Statement(w.ram.ID, "", "")
	var buf bytes.Buffer
	if err := WriteStatementCSV(&buf, st); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"Opening balance", "Hamali (unloading) 300.00", "36,000.00", "10,240.00", "payable to Ram Singh"} {
		if !strings.Contains(out, want) {
			t.Errorf("CSV lacks %q:\n%s", want, out)
		}
	}
	if csvSafe("=1+1") != "'=1+1" || csvSafe("-5") != "'-5" || csvSafe("Wheat") != "Wheat" {
		t.Error("csvSafe")
	}
}
