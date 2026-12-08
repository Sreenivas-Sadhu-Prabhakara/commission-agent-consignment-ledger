package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/commission-agent-consignment-ledger/internal/ledger"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ledger.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	return NewServer(store, ui), path
}

func do(t *testing.T, srv http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(method, target, reader))
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

func mustOK(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
}

// seed runs the worked example through the API.
func seed(t *testing.T, srv http.Handler) (farmer, trader, consignment int) {
	t.Helper()
	rec := do(t, srv, "POST", "/api/party", map[string]string{"kind": "farmer", "name": "Ram Singh", "place": "Khanna"})
	mustOK(t, rec)
	farmer = decode[ledger.Party](t, rec).ID
	rec = do(t, srv, "POST", "/api/party", map[string]string{"kind": "trader", "name": "Gupta Traders"})
	mustOK(t, rec)
	trader = decode[ledger.Party](t, rec).ID
	rec = do(t, srv, "POST", "/api/consignment", map[string]any{"date": "2026-04-01", "farmerId": farmer, "commodity": "Wheat", "bags": 50, "weight": "2500"})
	mustOK(t, rec)
	consignment = decode[ledger.Consignment](t, rec).ID
	mustOK(t, do(t, srv, "POST", "/api/sale", map[string]any{"date": "2026-04-02", "consignmentId": consignment, "traderId": trader, "bags": 30, "weight": "1500", "rate": "2425"}))
	mustOK(t, do(t, srv, "POST", "/api/entry", map[string]any{"date": "2026-03-15", "partyId": farmer, "kind": "advance", "amount": "20000"}))
	return farmer, trader, consignment
}

func TestServesInterfaceWithHeaders(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := do(t, srv, "GET", "/", nil)
	mustOK(t, rec)
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers %v", rec.Header())
	}
}

func TestEndToEndAndPersistence(t *testing.T) {
	srv, path := newTestServer(t)
	farmer, trader, consignment := seed(t, srv)

	st := decode[statementResponse](t, do(t, srv, "GET", "/api/statement?party="+strconv.Itoa(farmer), nil))
	// ₹36,375 − hamali ₹300 − weighing ₹75 − advance ₹20,000
	if st.Closing != 1600000 || len(st.Lines) != 3 {
		t.Errorf("farmer statement closing %d, %d lines", st.Closing, len(st.Lines))
	}

	state := decode[stateResponse](t, do(t, srv, "GET", "/api/state", nil))
	if len(state.Consignments) != 1 || state.Consignments[0].SoldGrams != 1_500_000 || state.Consignments[0].Farmer != "Ram Singh" {
		t.Errorf("state consignments %+v", state.Consignments)
	}

	// The file on disk is owner-only and reloads to the same ledger.
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v", info.Mode().Perm())
	}
	store2, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	srv2 := NewServer(store2, fstest.MapFS{})
	st2 := decode[statementResponse](t, do(t, srv2, "GET", "/api/statement?party="+strconv.Itoa(farmer), nil))
	if st2.Closing != st.Closing {
		t.Errorf("reloaded closing %d", st2.Closing)
	}

	ageing := decode[[]ledger.TraderAgeing](t, do(t, srv, "GET", "/api/ageing?asOf=2026-04-30", nil))
	if len(ageing) != 1 || ageing[0].Party.ID != trader || ageing[0].Outstanding != 3764813 {
		t.Errorf("ageing %+v", ageing)
	}
	unsold := decode[[]ledger.StockRow](t, do(t, srv, "GET", "/api/unsold?asOf=2026-04-30", nil))
	if len(unsold) != 1 || unsold[0].Consignment.ID != consignment || unsold[0].LeftGrams != 1_000_000 {
		t.Errorf("unsold %+v", unsold)
	}
	sum := decode[ledger.Summary](t, do(t, srv, "GET", "/api/summary?from=2026-04-01&to=2026-04-30", nil))
	if sum.Commission != 90938 || sum.MarketFee != 36375 {
		t.Errorf("summary %+v", sum)
	}
	bal := decode[[]ledger.PartyBalance](t, do(t, srv, "GET", "/api/balances", nil))
	if len(bal) != 2 || bal[0].Party.Kind != ledger.Farmer {
		t.Errorf("balances %+v", bal)
	}
}

func TestPriceDoesNotSave(t *testing.T) {
	srv, _ := newTestServer(t)
	_, trader, consignment := seed(t, srv)
	rec := do(t, srv, "POST", "/api/sale/price", map[string]any{"date": "2026-04-03", "consignmentId": consignment, "traderId": trader, "bags": 20, "weight": "1000", "rate": "2450"})
	mustOK(t, rec)
	if s := decode[ledger.Sale](t, rec); s.Gross != 2450000 || s.ID != 0 {
		t.Errorf("priced %+v", s)
	}
	if state := decode[stateResponse](t, do(t, srv, "GET", "/api/state", nil)); len(state.Sales) != 1 {
		t.Errorf("pricing saved a sale: %d sales", len(state.Sales))
	}
}

func TestRejections(t *testing.T) {
	srv, _ := newTestServer(t)
	farmer, trader, consignment := seed(t, srv)
	cases := []struct {
		method, target string
		body           any
		want           int
	}{
		{"POST", "/api/sale", map[string]any{"date": "2026-04-03", "consignmentId": consignment, "traderId": trader, "weight": "1000.001", "rate": "2450"}, 400},
		{"POST", "/api/entry", map[string]any{"date": "2026-04-03", "partyId": trader, "kind": "advance", "amount": "5"}, 400},
		{"POST", "/api/party", map[string]any{"kind": "farmer", "name": "X", "extra": 1}, 400},
		{"POST", "/api/party", "not json", 400},
		{"DELETE", "/api/record?id=" + strconv.Itoa(farmer), nil, 409},
		{"DELETE", "/api/record?id=abc", nil, 400},
		{"GET", "/api/statement?party=x", nil, 400},
		{"GET", "/api/statement?party=" + strconv.Itoa(farmer) + "&from=2026-05-01&to=2026-04-01", nil, 400},
		{"GET", "/api/ageing?asOf=yesterday", nil, 400},
		{"PUT", "/api/settings", map[string]any{"traderCreditDays": 7, "charges": []map[string]string{{"name": "Fee", "account": "other", "basis": "percent", "rate": "101", "payer": "farmer"}}}, 400},
		{"PUT", "/api/settings", map[string]any{"traderCreditDays": 7, "charges": []map[string]string{{"name": "Fee", "account": "other", "basis": "per-bag", "rate": "1.234", "payer": "farmer"}}}, 400},
	}
	for _, c := range cases {
		rec := do(t, srv, c.method, c.target, c.body)
		if rec.Code != c.want {
			t.Errorf("%s %s = %d, want %d: %s", c.method, c.target, rec.Code, c.want, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s %s: no error message", c.method, c.target)
		}
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := do(t, srv, "PUT", "/api/settings", map[string]any{
		"agent": "S. Kumar", "firm": "Kumar & Co", "licence": "CA/123", "market": "Khanna", "traderCreditDays": 3,
		"charges": []map[string]string{
			{"name": "Commission", "account": "commission", "basis": "percent", "rate": "2.25", "payer": "farmer"},
			{"name": "Hamali", "account": "labour", "basis": "per-bag", "rate": "12.50", "payer": "farmer"},
		}})
	mustOK(t, rec)
	state := decode[stateResponse](t, rec)
	if state.Settings.Firm != "Kumar & Co" || len(state.Settings.Charges) != 2 || state.Settings.Charges[0].Rate != 225 || state.Settings.Charges[1].Rate != 1250 {
		t.Errorf("settings %+v", state.Settings)
	}
}

func TestStatementCSVDownload(t *testing.T) {
	srv, _ := newTestServer(t)
	farmer, _, _ := seed(t, srv)
	rec := do(t, srv, "GET", "/api/statement.csv?party="+strconv.Itoa(farmer), nil)
	mustOK(t, rec)
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") || !strings.Contains(rec.Header().Get("Content-Disposition"), "statement-") {
		t.Errorf("headers %v", rec.Header())
	}
	if !strings.Contains(rec.Body.String(), "16,000.00") {
		t.Errorf("csv %s", rec.Body.String())
	}
}

func TestDeleteSale(t *testing.T) {
	srv, _ := newTestServer(t)
	_, _, _ = seed(t, srv)
	state := decode[stateResponse](t, do(t, srv, "GET", "/api/state", nil))
	mustOK(t, do(t, srv, "DELETE", "/api/record?id="+strconv.Itoa(state.Sales[0].ID), nil))
	if rec := do(t, srv, "DELETE", "/api/record?id="+strconv.Itoa(state.Sales[0].ID), nil); rec.Code != http.StatusConflict {
		t.Errorf("second delete = %d", rec.Code)
	}
}

func TestOpenStoreRejectsCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Error("a corrupt file was loaded")
	}
	empty := filepath.Join(t.TempDir(), "empty.json")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(empty); err != nil {
		t.Errorf("an empty file: %v", err)
	}
}
