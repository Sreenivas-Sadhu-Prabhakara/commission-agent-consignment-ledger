package ledger

import (
	"encoding/csv"
	"io"
	"strconv"
	"strings"
)

// WriteStatementCSV writes a statement as a spreadsheet: one row per line,
// with the charges that fell on this party's side of each lot spelled out, and
// opening and closing rows so the file reconciles on its own.
func WriteStatementCSV(w io.Writer, st Statement) error {
	out := csv.NewWriter(w)
	rows := [][]string{
		{"Account of", st.Party.Name, string(st.Party.Kind), st.Party.Place},
		{"Period", orDash(st.From), orDash(st.To)},
		{},
		{"Date", "Ref", "Type", "Particulars", "Weight kg", "Rate per qtl", "Gross", "Charges", "Debit", "Credit", "Balance"},
		{"", "", "opening", "Opening balance", "", "", "", "", "", "", FormatRupees(st.Opening)},
	}
	for _, l := range st.Lines {
		row := []string{l.Date, strconv.Itoa(l.ID), l.Type, csvSafe(l.Narration), "", "", "", "",
			amountCell(l.Debit), amountCell(l.Credit), FormatRupees(l.Balance)}
		if l.Sale != nil {
			row[4] = FormatKg(l.Sale.Grams)
			row[5] = FormatRupees(l.Sale.Rate)
			row[6] = FormatRupees(l.Sale.Gross)
			var parts []string
			for _, c := range l.Sale.Charges {
				parts = append(parts, c.Name+" "+FormatRupees(c.Amount))
			}
			row[7] = csvSafe(strings.Join(parts, "; "))
		}
		rows = append(rows, row)
	}
	rows = append(rows,
		[]string{"", "", "total", "Totals for the period", "", "", "", "", FormatRupees(st.TotalDebit), FormatRupees(st.TotalCredit), ""},
		[]string{"", "", "closing", csvSafe(st.Position), "", "", "", "", "", "", FormatRupees(st.Closing)},
	)
	if err := out.WriteAll(rows); err != nil {
		return err
	}
	out.Flush()
	return out.Error()
}

func amountCell(v int64) string {
	if v == 0 {
		return ""
	}
	return FormatRupees(v)
}

// csvSafe stops a typed name or note being read as a formula when the file is
// opened in a spreadsheet.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
