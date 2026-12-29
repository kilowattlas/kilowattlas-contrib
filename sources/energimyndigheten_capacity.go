package sources

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Sweden's installed solar capacity per municipality, from the Swedish Energy
// Agency's statistics database (pxexternal.energimyndigheten.se, table
// EN0123 "Nätanslutna solcellsanläggningar, antal och installerad effekt"):
// MW and number of grid-connected installations in each municipality at the
// end of each year, published in the spring after.
//
// Terms (energimyndigheten.se/statistik/statistik/anvandarvillkor): free to
// copy and pass on with the credit "Källa: Energimyndigheten"; the API needs
// no key and no permission. Figures worked on are to be called processed
// statistics from Energimyndigheten, not credited as the agency's own.
//
// The agency withholds a municipality's figure when too few installations
// stand behind it ("..", ten of 290 municipalities for 2025). Those are left
// out here, never stored as 0.
//
// The database is a PxWeb one: a GET gives the table's variables, a POST
// with a selection gives the cells. Keys in the answer are positions in the
// variables' lists, so the variables are asked for first.

const energimyndighetenCapacityURL = "https://pxexternal.energimyndigheten.se/api/v1/sv/Energimyndighetens_statistikdatabas/Officiell_energistatistik/Natanslutna_solcellsanlaggningar/EN0123_1.px"

// EnergimyndighetenCapacityClient asks the table.
type EnergimyndighetenCapacityClient struct {
	baseURL string
	client  *http.Client
}

// NewEnergimyndighetenCapacityClient creates the client. The server sends its
// certificate without the issuer's (2026-12), so the chain is completed from
// the address the certificate itself names (see tls_chain.go).
func NewEnergimyndighetenCapacityClient() *EnergimyndighetenCapacityClient {
	return &EnergimyndighetenCapacityClient{
		baseURL: energimyndighetenCapacityURL,
		client:  &http.Client{Timeout: 60 * time.Second, Transport: chainCompletingTransport(nil, nil)},
	}
}

// Fetch asks for the newest year, every region, all sizes together.
func (s *EnergimyndighetenCapacityClient) Fetch() ([]MunicipalCapacity, error) {
	meta, err := s.do(http.MethodGet, nil)
	if err != nil {
		return nil, fmt.Errorf("variables: %w", err)
	}
	total, err := pxValueOf(meta, "Effektklass", func(text string) bool { return strings.EqualFold(text, "Totalt") })
	if err != nil {
		return nil, err
	}
	query, err := json.Marshal(map[string]any{
		"query": []map[string]any{
			{"code": "År", "selection": map[string]any{"filter": "top", "values": []string{"1"}}},
			{"code": "Effektklass", "selection": map[string]any{"filter": "item", "values": []string{total}}},
		},
		"response": map[string]string{"format": "json"},
	})
	if err != nil {
		return nil, err
	}
	cells, err := s.do(http.MethodPost, query)
	if err != nil {
		return nil, fmt.Errorf("cells: %w", err)
	}
	return ParseEnergimyndighetenCapacity(meta, cells)
}

func (s *EnergimyndighetenCapacityClient) do(method string, body []byte) ([]byte, error) {
	req, err := http.NewRequest(method, s.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(answer[:min(len(answer), 200)])))
	}
	return answer, nil
}

// pxTable is what a PxWeb table says of itself: each variable's values (the
// keys cells are given by) and their texts.
type pxTable struct {
	Variables []struct {
		Code       string   `json:"code"`
		Values     []string `json:"values"`
		ValueTexts []string `json:"valueTexts"`
	} `json:"variables"`
}

// texts gives a variable's texts by value.
func (t pxTable) texts(code string) (map[string]string, error) {
	for _, v := range t.Variables {
		if v.Code != code {
			continue
		}
		if len(v.Values) != len(v.ValueTexts) {
			return nil, fmt.Errorf("variable %s: %d values, %d texts", code, len(v.Values), len(v.ValueTexts))
		}
		out := make(map[string]string, len(v.Values))
		for i, value := range v.Values {
			out[value] = v.ValueTexts[i]
		}
		return out, nil
	}
	return nil, fmt.Errorf("the table has no variable %s", code)
}

// pxValueOf finds the value of a variable whose text is the one wanted.
func pxValueOf(meta []byte, code string, wanted func(text string) bool) (string, error) {
	var table pxTable
	if err := json.Unmarshal(trimBOM(meta), &table); err != nil {
		return "", err
	}
	texts, err := table.texts(code)
	if err != nil {
		return "", err
	}
	for value, text := range texts {
		if wanted(text) {
			return value, nil
		}
	}
	return "", fmt.Errorf("variable %s has no value with the text wanted", code)
}

// ParseEnergimyndighetenCapacity reads the table's variables and an answer of
// cells into the figures of the newest year in the answer, for all sizes of
// installation together. Counties and the country ("05 Östergötlands län",
// "00 Riket") are left out: a municipality's code has four digits ("0580
// Linköping"). So is a municipality whose capacity is withheld ("..").
func ParseEnergimyndighetenCapacity(meta, cells []byte) ([]MunicipalCapacity, error) {
	var table pxTable
	if err := json.Unmarshal(trimBOM(meta), &table); err != nil {
		return nil, fmt.Errorf("variables: %w", err)
	}
	texts := map[string]map[string]string{}
	for _, code := range []string{"År", "Region", "Effektklass", "Kategori"} {
		t, err := table.texts(code)
		if err != nil {
			return nil, err
		}
		texts[code] = t
	}
	var answer struct {
		Columns []struct {
			Code string `json:"code"`
			Type string `json:"type"`
		} `json:"columns"`
		Data []struct {
			Key    []string `json:"key"`
			Values []string `json:"values"`
		} `json:"data"`
	}
	if err := json.Unmarshal(trimBOM(cells), &answer); err != nil {
		return nil, fmt.Errorf("cells: %w", err)
	}
	// Where each variable stands in a cell's key: the columns that are not
	// the figure itself (type "c"), in order.
	at := map[string]int{}
	for _, c := range answer.Columns {
		if c.Type != "c" {
			at[c.Code] = len(at)
		}
	}
	for code := range texts {
		if _, ok := at[code]; !ok {
			return nil, fmt.Errorf("the answer has no column %s", code)
		}
	}

	type figure struct {
		mw    *float64
		units int
	}
	byYear := map[int]map[string]*figure{}
	for _, row := range answer.Data {
		if len(row.Key) != len(at) || len(row.Values) != 1 {
			continue
		}
		year, err := strconv.Atoi(texts["År"][row.Key[at["År"]]])
		if err != nil || !strings.EqualFold(texts["Effektklass"][row.Key[at["Effektklass"]]], "Totalt") {
			continue
		}
		code := swedishMunicipality(texts["Region"][row.Key[at["Region"]]])
		if code == "" {
			continue
		}
		value, err := strconv.ParseFloat(row.Values[0], 64)
		if err != nil { // ".." is a figure withheld
			continue
		}
		if byYear[year] == nil {
			byYear[year] = map[string]*figure{}
		}
		f := byYear[year][code]
		if f == nil {
			f = &figure{}
			byYear[year][code] = f
		}
		// "Solcellsanläggningar, antal" and "Installerad effekt (MW)".
		category := strings.ToLower(texts["Kategori"][row.Key[at["Kategori"]]])
		switch {
		case strings.Contains(category, "(mw)"):
			f.mw = &value
		case strings.Contains(category, "antal"):
			f.units = int(value)
		}
	}
	newest := 0
	for year := range byYear {
		newest = max(newest, year)
	}
	var out []MunicipalCapacity
	for code, f := range byYear[newest] {
		if f.mw == nil {
			continue
		}
		out = append(out, MunicipalCapacity{Country: "SE", Municipality: code, Kind: "solar", MW: *f.mw, Units: f.units,
			AsOf: time.Date(newest, 12, 31, 0, 0, 0, 0, time.UTC)})
	}
	return out, nil
}

// swedishMunicipality gives the code of a region's text when the region is a
// municipality ("0580 Linköping" gives "0580"), else "".
func swedishMunicipality(text string) string {
	code, _, _ := strings.Cut(text, " ")
	if len(code) != 4 {
		return ""
	}
	for _, d := range code {
		if d < '0' || d > '9' {
			return ""
		}
	}
	return code
}

// trimBOM drops the byte order mark PxWeb puts before its JSON.
func trimBOM(b []byte) []byte {
	return bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
}
