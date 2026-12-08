package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/commission-agent-consignment-ledger/internal/ledger"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address, and nothing is fetched from anywhere
// else.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading somebody's accounts.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/statement", s.handleStatement)
	s.mux.HandleFunc("GET /api/statement.csv", s.handleStatementCSV)
	s.mux.HandleFunc("GET /api/balances", s.handleBalances)
	s.mux.HandleFunc("GET /api/ageing", s.handleAgeing)
	s.mux.HandleFunc("GET /api/unsold", s.handleUnsold)
	s.mux.HandleFunc("GET /api/summary", s.handleSummary)

	s.mux.HandleFunc("POST /api/party", s.handleAddParty)
	s.mux.HandleFunc("POST /api/consignment", s.handleAddConsignment)
	s.mux.HandleFunc("POST /api/sale/price", s.handlePriceSale)
	s.mux.HandleFunc("POST /api/sale", s.handleAddSale)
	s.mux.HandleFunc("POST /api/entry", s.handleAddEntry)
	s.mux.HandleFunc("DELETE /api/record", s.handleDelete)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
}

// ---------- reads ----------

type consignmentView struct {
	ledger.Consignment
	Farmer    string `json:"farmer"`
	SoldGrams int64  `json:"soldGrams"`
	SoldBags  int    `json:"soldBags"`
}

type stateResponse struct {
	Today        string              `json:"today"`
	DataFile     string              `json:"dataFile"`
	Settings     ledger.Settings     `json:"settings"`
	Farmers      []ledger.Party      `json:"farmers"`
	Traders      []ledger.Party      `json:"traders"`
	Consignments []consignmentView   `json:"consignments"`
	Sales        []ledger.Sale       `json:"sales"`
	Entries      []ledger.Entry      `json:"entries"`
	Defaults     []ledger.ChargeRule `json:"defaults"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{Today: ledger.Today(), DataFile: s.store.Path(), Defaults: ledger.DefaultCharges(),
		Consignments: []consignmentView{}, Sales: []ledger.Sale{}, Entries: []ledger.Entry{}}
	s.store.Read(func(b *ledger.Book) {
		out.Settings = b.Settings
		out.Farmers = b.PartiesOf(ledger.Farmer)
		out.Traders = b.PartiesOf(ledger.Trader)
		for _, c := range b.Consignments {
			farmer, _ := b.Party(c.FarmerID)
			grams, bags := b.Sold(c.ID)
			out.Consignments = append(out.Consignments, consignmentView{Consignment: c, Farmer: farmer.Name, SoldGrams: grams, SoldBags: bags})
		}
		out.Sales = append(out.Sales, b.Sales...)
		out.Entries = append(out.Entries, b.Entries...)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) statement(r *http.Request) (ledger.Statement, error) {
	q := r.URL.Query()
	id, err := strconv.Atoi(strings.TrimSpace(q.Get("party")))
	if err != nil {
		return ledger.Statement{}, errors.New("choose a party")
	}
	var st ledger.Statement
	var stErr error
	s.store.Read(func(b *ledger.Book) { st, stErr = b.Statement(id, q.Get("from"), q.Get("to")) })
	return st, stErr
}

type statementResponse struct {
	ledger.Statement
	Agent ledger.Settings `json:"agent"`
}

func (s *Server) handleStatement(w http.ResponseWriter, r *http.Request) {
	st, err := s.statement(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := statementResponse{Statement: st}
	s.store.Read(func(b *ledger.Book) { out.Agent = b.Settings })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleStatementCSV(w http.ResponseWriter, r *http.Request) {
	st, err := s.statement(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="statement-%d.csv"`, st.Party.ID))
	// The status line has gone out by the first byte, so a failed write can
	// only stop; the owner downloads it again and nothing is lost.
	_ = ledger.WriteStatementCSV(w, st)
}

func (s *Server) handleBalances(w http.ResponseWriter, r *http.Request) {
	asOf, err := dateParam(r, "asOf")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out []ledger.PartyBalance
	s.store.Read(func(b *ledger.Book) { out = b.Balances(asOf) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAgeing(w http.ResponseWriter, r *http.Request) {
	asOf, err := dateParam(r, "asOf")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if asOf == "" {
		asOf = ledger.Today()
	}
	var out []ledger.TraderAgeing
	s.store.Read(func(b *ledger.Book) { out = b.AgeingAll(asOf) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUnsold(w http.ResponseWriter, r *http.Request) {
	asOf, err := dateParam(r, "asOf")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if asOf == "" {
		asOf = ledger.Today()
	}
	var out []ledger.StockRow
	s.store.Read(func(b *ledger.Book) { out = b.Unsold(asOf) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSummary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var out ledger.Summary
	var err error
	s.store.Read(func(b *ledger.Book) { out, err = b.Summarise(q.Get("from"), q.Get("to")) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- writes ----------

// add decodes one input, applies it under the write lock and answers with the
// saved record. Every add in the domain validates before it changes anything.
func add[In any, Out any](s *Server, w http.ResponseWriter, r *http.Request, apply func(*ledger.Book, In) (Out, error)) {
	var in In
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved Out
	if err := s.store.Write(func(b *ledger.Book) error {
		var err error
		saved, err = apply(b, in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleAddParty(w http.ResponseWriter, r *http.Request) {
	add(s, w, r, (*ledger.Book).AddParty)
}

func (s *Server) handleAddConsignment(w http.ResponseWriter, r *http.Request) {
	add(s, w, r, (*ledger.Book).AddConsignment)
}

func (s *Server) handleAddSale(w http.ResponseWriter, r *http.Request) {
	add(s, w, r, (*ledger.Book).AddSale)
}

func (s *Server) handleAddEntry(w http.ResponseWriter, r *http.Request) {
	add(s, w, r, (*ledger.Book).AddEntry)
}

// handlePriceSale works a lot out without recording it, under a read lock, so
// the form can show the patti before the owner commits.
func (s *Server) handlePriceSale(w http.ResponseWriter, r *http.Request) {
	var in ledger.SaleInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out ledger.Sale
	var err error
	s.store.Read(func(b *ledger.Book) { out, err = b.PriceSale(in) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("id")))
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, errors.New("which record?"))
		return
	}
	if err := s.store.Write(func(b *ledger.Book) error { return b.Delete(id) }); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": id})
}

// settingsRequest carries the tariff with rates as typed — a percentage for a
// percent charge, rupees for the rest — so the browser never does arithmetic
// on money.
type settingsRequest struct {
	Agent            string          `json:"agent"`
	Firm             string          `json:"firm"`
	Licence          string          `json:"licence"`
	Market           string          `json:"market"`
	TraderCreditDays int             `json:"traderCreditDays"`
	Charges          []chargeRequest `json:"charges"`
}

type chargeRequest struct {
	Name    string         `json:"name"`
	Account ledger.Account `json:"account"`
	Basis   ledger.Basis   `json:"basis"`
	Rate    string         `json:"rate"`
	Payer   ledger.Payer   `json:"payer"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	settings := ledger.Settings{Agent: in.Agent, Firm: in.Firm, Licence: in.Licence, Market: in.Market,
		TraderCreditDays: in.TraderCreditDays, Charges: []ledger.ChargeRule{}}
	for _, c := range in.Charges {
		var rate int64
		var err error
		if c.Basis == ledger.BasisPercent {
			rate, err = ledger.ParsePercent(c.Rate)
		} else {
			rate, err = ledger.ParseRupees(c.Rate)
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("charge %q: %w", c.Name, err))
			return
		}
		settings.Charges = append(settings.Charges, ledger.ChargeRule{Name: c.Name, Account: c.Account, Basis: c.Basis, Rate: rate, Payer: c.Payer})
	}
	if err := s.store.Write(func(b *ledger.Book) error { return b.SetSettings(settings) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

func dateParam(r *http.Request, name string) (string, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return "", nil
	}
	return ledger.ParseDate(raw)
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
