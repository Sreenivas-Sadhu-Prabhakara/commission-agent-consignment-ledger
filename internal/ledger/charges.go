package ledger

import (
	"errors"
	"fmt"
	"strings"
)

// Payer is the side of the sale that bears a charge. A charge borne by the
// farmer is deducted from the sale proceeds; one borne by the trader is added
// to the trader's bill.
type Payer string

const (
	PayerFarmer Payer = "farmer"
	PayerTrader Payer = "trader"
)

// Basis is how a charge is worked out from a lot.
type Basis string

const (
	// BasisPercent: a percentage of the sale value; Rate is in basis points.
	BasisPercent Basis = "percent"
	// BasisPerQuintal: a sum per quintal sold; Rate is in paise.
	BasisPerQuintal Basis = "per-quintal"
	// BasisPerBag: a sum per bag sold; Rate is in paise.
	BasisPerBag Basis = "per-bag"
	// BasisPerLot: a flat sum on each lot sold; Rate is in paise.
	BasisPerLot Basis = "per-lot"
)

// Account says whose money a charge is. Commission is the agent's own income.
// A market fee is collected on behalf of the market committee and owed onward
// to it. Labour charges (hamali, weighing) are collected for the workers.
type Account string

const (
	AccountCommission Account = "commission"
	AccountMarketFee  Account = "market-fee"
	AccountLabour     Account = "labour"
	AccountOther      Account = "other"
)

// ChargeRule is one line of the agent's tariff. The rate is whatever the
// owner sets: commission rates, market-fee rates and who bears them are fixed
// by each state's APMC Act, rules and the market committee's bye-laws, and
// they change, so none is hard-wired here.
type ChargeRule struct {
	Name    string  `json:"name"`
	Account Account `json:"account"`
	Basis   Basis   `json:"basis"`
	Rate    int64   `json:"rate"`
	Payer   Payer   `json:"payer"`
}

// ChargeLine is a charge as it was actually levied on one lot. Sales keep their
// own copy, so changing the tariff later never rewrites a bill already issued.
type ChargeLine struct {
	Name    string  `json:"name"`
	Account Account `json:"account"`
	Payer   Payer   `json:"payer"`
	Amount  int64   `json:"amount"`
}

// DefaultCharges is the starting tariff for a new ledger. The rates are
// examples only, so that a first sale shows a full patti; the interface labels
// them "example — check current rules" and the owner sets their own market's
// notified rates and payers.
func DefaultCharges() []ChargeRule {
	return []ChargeRule{
		{Name: "Commission (aadhat)", Account: AccountCommission, Basis: BasisPercent, Rate: 250, Payer: PayerTrader},
		{Name: "Market fee", Account: AccountMarketFee, Basis: BasisPercent, Rate: 100, Payer: PayerTrader},
		{Name: "Hamali (unloading)", Account: AccountLabour, Basis: BasisPerBag, Rate: 1000, Payer: PayerFarmer},
		{Name: "Weighing (tulai)", Account: AccountLabour, Basis: BasisPerQuintal, Rate: 500, Payer: PayerFarmer},
	}
}

// Validate checks one rule.
func (r ChargeRule) Validate() error {
	if strings.TrimSpace(r.Name) == "" {
		return errors.New("every charge needs a name")
	}
	switch r.Account {
	case AccountCommission, AccountMarketFee, AccountLabour, AccountOther:
	default:
		return fmt.Errorf("charge %q: account %q is not commission, market-fee, labour or other", r.Name, r.Account)
	}
	switch r.Payer {
	case PayerFarmer, PayerTrader:
	default:
		return fmt.Errorf("charge %q: payer must be farmer or trader", r.Name)
	}
	if r.Rate < 0 {
		return fmt.Errorf("charge %q: the rate cannot be negative", r.Name)
	}
	switch r.Basis {
	case BasisPercent:
		if r.Rate > MaxBps {
			return fmt.Errorf("charge %q: %s%% is more than 100 per cent", r.Name, FormatPercent(r.Rate))
		}
	case BasisPerQuintal, BasisPerBag, BasisPerLot:
		if r.Rate > MaxRate {
			return fmt.Errorf("charge %q: the rate is larger than this ledger accepts", r.Name)
		}
	default:
		return fmt.Errorf("charge %q: basis %q is not percent, per-quintal, per-bag or per-lot", r.Name, r.Basis)
	}
	return nil
}

// ValidateCharges checks a whole tariff, including that no two rules share a
// name — the statements group by name, and two lines both called "Market fee"
// would be added together.
func ValidateCharges(rules []ChargeRule) error {
	seen := map[string]bool{}
	for _, r := range rules {
		if err := r.Validate(); err != nil {
			return err
		}
		key := strings.ToLower(strings.TrimSpace(r.Name))
		if seen[key] {
			return fmt.Errorf("two charges are both called %q", r.Name)
		}
		seen[key] = true
	}
	return nil
}

// Amount works out what one rule levies on a lot. Each line is rounded to the
// paisa on its own, as it is printed on the patti.
func (r ChargeRule) Amount(gross, grams int64, bags int) int64 {
	switch r.Basis {
	case BasisPercent:
		return mulDiv(gross, r.Rate, 10_000)
	case BasisPerQuintal:
		return mulDiv(grams, r.Rate, GramsPerQuintal)
	case BasisPerBag:
		return r.Rate * int64(bags)
	case BasisPerLot:
		return r.Rate
	}
	return 0
}

// ComputeCharges levies a tariff on one lot. Rules that come to nothing (a
// per-bag charge on a lot sold loose, a rate set to zero) are left off, so the
// patti lists only what was actually charged.
func ComputeCharges(rules []ChargeRule, gross, grams int64, bags int) []ChargeLine {
	out := []ChargeLine{}
	for _, r := range rules {
		amount := r.Amount(gross, grams, bags)
		if amount == 0 {
			continue
		}
		out = append(out, ChargeLine{Name: r.Name, Account: r.Account, Payer: r.Payer, Amount: amount})
	}
	return out
}

// SumCharges totals the lines borne by one payer.
func SumCharges(lines []ChargeLine, payer Payer) int64 {
	var total int64
	for _, l := range lines {
		if l.Payer == payer {
			total += l.Amount
		}
	}
	return total
}
