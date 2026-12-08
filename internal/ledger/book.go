package ledger

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// PartyKind separates the two sides an agent deals with.
type PartyKind string

const (
	Farmer PartyKind = "farmer"
	Trader PartyKind = "trader"
)

// Party is a farmer who consigns produce to the agent, or a trader (buyer) who
// buys it at the agent's shop.
type Party struct {
	ID      int       `json:"id"`
	Kind    PartyKind `json:"kind"`
	Name    string    `json:"name"`
	Place   string    `json:"place"`
	Phone   string    `json:"phone"`
	Licence string    `json:"licence"` // a trader's market licence number, or a farmer's ID if wanted
}

// Consignment is one arrival of a farmer's produce at the agent's shop, held
// for sale on the farmer's behalf. It is sold in one or more lots.
type Consignment struct {
	ID        int    `json:"id"`
	Date      string `json:"date"`
	FarmerID  int    `json:"farmerId"`
	Commodity string `json:"commodity"`
	Bags      int    `json:"bags"`
	Grams     int64  `json:"grams"`
	Vehicle   string `json:"vehicle"`
	Note      string `json:"note"`
}

// Sale is one lot of a consignment sold to a trader. Its charges are frozen at
// the moment of sale.
type Sale struct {
	ID            int          `json:"id"`
	Date          string       `json:"date"`
	ConsignmentID int          `json:"consignmentId"`
	TraderID      int          `json:"traderId"`
	Bags          int          `json:"bags"`
	Grams         int64        `json:"grams"`
	Rate          int64        `json:"rate"` // paise per quintal
	Gross         int64        `json:"gross"`
	Charges       []ChargeLine `json:"charges"`
}

// FarmerDeductions is what comes off the farmer's proceeds for this lot.
func (s Sale) FarmerDeductions() int64 { return SumCharges(s.Charges, PayerFarmer) }

// TraderCharges is what is added to the trader's bill on top of the price.
func (s Sale) TraderCharges() int64 { return SumCharges(s.Charges, PayerTrader) }

// Net is what the lot credits to the farmer's account.
func (s Sale) Net() int64 { return s.Gross - s.FarmerDeductions() }

// Bill is what the lot debits to the trader's account.
func (s Sale) Bill() int64 { return s.Gross + s.TraderCharges() }

// EntryKind is a money movement that is not a sale.
type EntryKind string

const (
	// Advance: money lent to a farmer ahead of the crop, recovered from sales.
	Advance EntryKind = "advance"
	// Payment: money paid out to a farmer against the proceeds.
	Payment EntryKind = "payment"
	// Deduction: anything else recovered from a farmer — inputs supplied on
	// credit, transport arranged by the agent.
	Deduction EntryKind = "deduction"
	// Receipt: money received from a trader against bills.
	Receipt EntryKind = "receipt"
	// CreditNote: an allowance in the party's favour (a quality claim
	// settled, an overcharge refunded).
	CreditNote EntryKind = "credit-note"
	// DebitNote: a charge against the party not covered above.
	DebitNote EntryKind = "debit-note"
)

// Sign is the effect of an entry on the party's balance, read from the
// agent's side: positive means the agent owes the party more.
func (k EntryKind) Sign() int64 {
	switch k {
	case Receipt, CreditNote:
		return 1
	}
	return -1
}

// Label is a plain-English name for the entry kind.
func (k EntryKind) Label() string {
	switch k {
	case Advance:
		return "Advance"
	case Payment:
		return "Payment to farmer"
	case Deduction:
		return "Deduction"
	case Receipt:
		return "Receipt from trader"
	case CreditNote:
		return "Credit note"
	case DebitNote:
		return "Debit note"
	}
	return string(k)
}

func (k EntryKind) allowedFor(p PartyKind) bool {
	switch k {
	case Advance, Payment, Deduction:
		return p == Farmer
	case Receipt:
		return p == Trader
	case CreditNote, DebitNote:
		return true
	}
	return false
}

// Entry is an advance, payment, receipt, deduction or note against one party.
type Entry struct {
	ID      int       `json:"id"`
	Date    string    `json:"date"`
	PartyID int       `json:"partyId"`
	Kind    EntryKind `json:"kind"`
	Amount  int64     `json:"amount"` // paise, always positive; Kind gives the direction
	Mode    string    `json:"mode"`   // cash, bank, UPI, cheque — as the owner writes it
	Ref     string    `json:"ref"`
	Note    string    `json:"note"`
}

// Settings are the agent's own details and tariff.
type Settings struct {
	Agent            string       `json:"agent"`
	Firm             string       `json:"firm"`
	Licence          string       `json:"licence"`
	Market           string       `json:"market"`
	TraderCreditDays int          `json:"traderCreditDays"`
	Charges          []ChargeRule `json:"charges"`
}

// Book is the whole ledger, saved as one JSON document.
type Book struct {
	Settings     Settings      `json:"settings"`
	Parties      []Party       `json:"parties"`
	Consignments []Consignment `json:"consignments"`
	Sales        []Sale        `json:"sales"`
	Entries      []Entry       `json:"entries"`
	NextID       int           `json:"nextId"`
}

// New starts an empty ledger with the example tariff.
func New() *Book {
	b := &Book{Settings: Settings{Charges: DefaultCharges()}}
	b.Normalise()
	return b
}

// Normalise repairs a ledger read from disk: nil lists become empty, and the
// ID counter is moved past every ID in use so a hand-edited file cannot cause
// two records to share one.
func (b *Book) Normalise() {
	if b.Parties == nil {
		b.Parties = []Party{}
	}
	if b.Consignments == nil {
		b.Consignments = []Consignment{}
	}
	if b.Sales == nil {
		b.Sales = []Sale{}
	}
	if b.Entries == nil {
		b.Entries = []Entry{}
	}
	if b.Settings.Charges == nil {
		b.Settings.Charges = []ChargeRule{}
	}
	if b.Settings.TraderCreditDays < 0 {
		b.Settings.TraderCreditDays = 0
	}
	max := 0
	for _, p := range b.Parties {
		max = maxInt(max, p.ID)
	}
	for _, c := range b.Consignments {
		max = maxInt(max, c.ID)
	}
	for i, s := range b.Sales {
		max = maxInt(max, s.ID)
		if b.Sales[i].Charges == nil {
			b.Sales[i].Charges = []ChargeLine{}
		}
	}
	for _, e := range b.Entries {
		max = maxInt(max, e.ID)
	}
	if b.NextID <= max {
		b.NextID = max + 1
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (b *Book) nextID() int {
	if b.NextID < 1 {
		b.NextID = 1
	}
	id := b.NextID
	b.NextID++
	return id
}

// Party finds a party by ID.
func (b *Book) Party(id int) (Party, bool) {
	for _, p := range b.Parties {
		if p.ID == id {
			return p, true
		}
	}
	return Party{}, false
}

// Consignment finds a consignment by ID.
func (b *Book) Consignment(id int) (Consignment, bool) {
	for _, c := range b.Consignments {
		if c.ID == id {
			return c, true
		}
	}
	return Consignment{}, false
}

// Sold totals the weight and bags already sold out of a consignment.
func (b *Book) Sold(consignmentID int) (grams int64, bags int) {
	for _, s := range b.Sales {
		if s.ConsignmentID == consignmentID {
			grams += s.Grams
			bags += s.Bags
		}
	}
	return grams, bags
}

// ---------- inputs ----------

// PartyInput is a new farmer or trader as typed into the form.
type PartyInput struct {
	Kind    PartyKind `json:"kind"`
	Name    string    `json:"name"`
	Place   string    `json:"place"`
	Phone   string    `json:"phone"`
	Licence string    `json:"licence"`
}

// AddParty validates and records a party. Two parties of the same kind may not
// share a name and place, because a statement has to say whose it is.
func (b *Book) AddParty(in PartyInput) (Party, error) {
	if in.Kind != Farmer && in.Kind != Trader {
		return Party{}, errors.New("a party is either a farmer or a trader")
	}
	p := Party{Kind: in.Kind, Name: clean(in.Name, 80), Place: clean(in.Place, 80),
		Phone: clean(in.Phone, 30), Licence: clean(in.Licence, 60)}
	if p.Name == "" {
		return Party{}, errors.New("a party needs a name")
	}
	for _, other := range b.Parties {
		if other.Kind == p.Kind && strings.EqualFold(other.Name, p.Name) && strings.EqualFold(other.Place, p.Place) {
			return Party{}, fmt.Errorf("%s of %s is already in the ledger as #%d", p.Name, orDash(p.Place), other.ID)
		}
	}
	p.ID = b.nextID()
	b.Parties = append(b.Parties, p)
	return p, nil
}

// ConsignmentInput is an arrival as typed into the form.
type ConsignmentInput struct {
	Date      string `json:"date"`
	FarmerID  int    `json:"farmerId"`
	Commodity string `json:"commodity"`
	Bags      int    `json:"bags"`
	Weight    string `json:"weight"` // kg
	Vehicle   string `json:"vehicle"`
	Note      string `json:"note"`
}

// AddConsignment records an arrival from a farmer.
func (b *Book) AddConsignment(in ConsignmentInput) (Consignment, error) {
	date, err := ParseDate(in.Date)
	if err != nil {
		return Consignment{}, err
	}
	farmer, ok := b.Party(in.FarmerID)
	if !ok || farmer.Kind != Farmer {
		return Consignment{}, errors.New("choose the farmer who brought this consignment")
	}
	c := Consignment{Date: date, FarmerID: farmer.ID, Commodity: clean(in.Commodity, 60),
		Bags: in.Bags, Vehicle: clean(in.Vehicle, 30), Note: clean(in.Note, 200)}
	if c.Commodity == "" {
		return Consignment{}, errors.New("name the commodity")
	}
	if c.Bags < 0 || c.Bags > MaxBags {
		return Consignment{}, errors.New("the bag count is not a sensible number")
	}
	c.Grams, err = ParseKg(in.Weight)
	if err != nil {
		return Consignment{}, fmt.Errorf("weight: %w", err)
	}
	if c.Grams == 0 {
		return Consignment{}, errors.New("a consignment needs a weight")
	}
	c.ID = b.nextID()
	b.Consignments = append(b.Consignments, c)
	return c, nil
}

// SaleInput is a lot sold, as typed into the form.
type SaleInput struct {
	Date          string `json:"date"`
	ConsignmentID int    `json:"consignmentId"`
	TraderID      int    `json:"traderId"`
	Bags          int    `json:"bags"`
	Weight        string `json:"weight"` // kg
	Rate          string `json:"rate"`   // ₹ per quintal
}

// PriceSale works out a lot — value and every charge at the current tariff —
// and checks it against the consignment, without recording anything. The
// interface uses it to show the patti before the owner commits.
func (b *Book) PriceSale(in SaleInput) (Sale, error) {
	date, err := ParseDate(in.Date)
	if err != nil {
		return Sale{}, err
	}
	c, ok := b.Consignment(in.ConsignmentID)
	if !ok {
		return Sale{}, errors.New("choose the consignment this lot comes from")
	}
	trader, ok := b.Party(in.TraderID)
	if !ok || trader.Kind != Trader {
		return Sale{}, errors.New("choose the trader who bought this lot")
	}
	if date < c.Date {
		return Sale{}, fmt.Errorf("the lot cannot be sold on %s, before the consignment arrived on %s", date, c.Date)
	}
	grams, err := ParseKg(in.Weight)
	if err != nil {
		return Sale{}, fmt.Errorf("weight: %w", err)
	}
	if grams == 0 {
		return Sale{}, errors.New("a lot needs a weight")
	}
	rate, err := ParseRupees(in.Rate)
	if err != nil {
		return Sale{}, fmt.Errorf("rate: %w", err)
	}
	if rate == 0 || rate > MaxRate {
		return Sale{}, errors.New("the rate per quintal is not a sensible figure")
	}
	soldGrams, soldBags := b.Sold(c.ID)
	if left := c.Grams - soldGrams; grams > left {
		return Sale{}, fmt.Errorf("only %s kg of consignment #%d is left unsold", FormatKg(left), c.ID)
	}
	if in.Bags < 0 {
		return Sale{}, errors.New("the bag count cannot be negative")
	}
	if left := c.Bags - soldBags; in.Bags > left {
		return Sale{}, fmt.Errorf("only %d bags of consignment #%d are left unsold", left, c.ID)
	}
	gross := SaleValue(grams, rate)
	return Sale{Date: date, ConsignmentID: c.ID, TraderID: trader.ID, Bags: in.Bags, Grams: grams,
		Rate: rate, Gross: gross, Charges: ComputeCharges(b.Settings.Charges, gross, grams, in.Bags)}, nil
}

// AddSale prices a lot and records it.
func (b *Book) AddSale(in SaleInput) (Sale, error) {
	s, err := b.PriceSale(in)
	if err != nil {
		return Sale{}, err
	}
	s.ID = b.nextID()
	b.Sales = append(b.Sales, s)
	return s, nil
}

// EntryInput is a money movement as typed into the form.
type EntryInput struct {
	Date    string    `json:"date"`
	PartyID int       `json:"partyId"`
	Kind    EntryKind `json:"kind"`
	Amount  string    `json:"amount"` // ₹
	Mode    string    `json:"mode"`
	Ref     string    `json:"ref"`
	Note    string    `json:"note"`
}

// AddEntry records an advance, payment, receipt, deduction or note.
func (b *Book) AddEntry(in EntryInput) (Entry, error) {
	date, err := ParseDate(in.Date)
	if err != nil {
		return Entry{}, err
	}
	party, ok := b.Party(in.PartyID)
	if !ok {
		return Entry{}, errors.New("choose the party")
	}
	switch in.Kind {
	case Advance, Payment, Deduction, Receipt, CreditNote, DebitNote:
	default:
		return Entry{}, fmt.Errorf("%q is not an entry type", in.Kind)
	}
	if !in.Kind.allowedFor(party.Kind) {
		return Entry{}, fmt.Errorf("a %s cannot be recorded against a %s", strings.ToLower(in.Kind.Label()), party.Kind)
	}
	amount, err := ParseRupees(in.Amount)
	if err != nil {
		return Entry{}, fmt.Errorf("amount: %w", err)
	}
	if amount == 0 {
		return Entry{}, errors.New("an entry needs an amount")
	}
	e := Entry{ID: b.nextID(), Date: date, PartyID: party.ID, Kind: in.Kind, Amount: amount,
		Mode: clean(in.Mode, 30), Ref: clean(in.Ref, 60), Note: clean(in.Note, 200)}
	b.Entries = append(b.Entries, e)
	return e, nil
}

// Delete removes one record by ID. A party or consignment that other records
// point at cannot go — remove those first — so the ledger never holds a sale
// for a consignment that is not there.
func (b *Book) Delete(id int) error {
	for i, s := range b.Sales {
		if s.ID == id {
			b.Sales = append(b.Sales[:i], b.Sales[i+1:]...)
			return nil
		}
	}
	for i, e := range b.Entries {
		if e.ID == id {
			b.Entries = append(b.Entries[:i], b.Entries[i+1:]...)
			return nil
		}
	}
	for i, c := range b.Consignments {
		if c.ID == id {
			for _, s := range b.Sales {
				if s.ConsignmentID == id {
					return fmt.Errorf("consignment #%d has lots sold from it; delete sale #%d first", id, s.ID)
				}
			}
			b.Consignments = append(b.Consignments[:i], b.Consignments[i+1:]...)
			return nil
		}
	}
	for i, p := range b.Parties {
		if p.ID == id {
			if n := b.references(id); n > 0 {
				return fmt.Errorf("%s has %d records in the ledger; a party with history cannot be deleted", p.Name, n)
			}
			b.Parties = append(b.Parties[:i], b.Parties[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("there is no record #%d", id)
}

func (b *Book) references(partyID int) int {
	n := 0
	for _, c := range b.Consignments {
		if c.FarmerID == partyID {
			n++
		}
	}
	for _, s := range b.Sales {
		if s.TraderID == partyID {
			n++
		}
	}
	for _, e := range b.Entries {
		if e.PartyID == partyID {
			n++
		}
	}
	return n
}

// SetSettings replaces the agent's details and tariff after checking them.
// Sales already recorded keep the charges they were made with.
func (b *Book) SetSettings(s Settings) error {
	if s.TraderCreditDays < 0 || s.TraderCreditDays > 365 {
		return errors.New("the trader credit period must be between 0 and 365 days")
	}
	if s.Charges == nil {
		s.Charges = []ChargeRule{}
	}
	for i := range s.Charges {
		s.Charges[i].Name = clean(s.Charges[i].Name, 60)
	}
	if err := ValidateCharges(s.Charges); err != nil {
		return err
	}
	s.Agent, s.Firm = clean(s.Agent, 80), clean(s.Firm, 80)
	s.Licence, s.Market = clean(s.Licence, 60), clean(s.Market, 80)
	b.Settings = s
	return nil
}

// PartiesOf lists parties of one kind, by name.
func (b *Book) PartiesOf(kind PartyKind) []Party {
	out := []Party{}
	for _, p := range b.Parties {
		if p.Kind == kind {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// clean trims a typed string, collapses control characters to spaces and caps
// its length, so one stray paste cannot bloat the data file.
func clean(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return strings.TrimSpace(s)
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
