package sources

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Denmark's installed solar capacity per municipality, from Energinet's
// Energi Data Service (api.energidataservice.dk, dataset
// CapacityPerMunicipality, licence CC BY 4.0, credit "Source: Energinet
// (www.energidataservice.dk)"): MW and number of installations in each of the
// 98 municipalities, counted at midnight on the first day of each month and
// published within the two weeks after.
//
// The API needs no key. Its limits are per dataset and tight (429 after a few
// quick requests): Energinet asks for one request per update, so ask once a
// day at most.

const energinetCapacityURL = "https://api.energidataservice.dk/dataset/CapacityPerMunicipality"

// EnerginetCapacityClient asks the dataset.
type EnerginetCapacityClient struct {
	baseURL string
	client  *http.Client
}

// NewEnerginetCapacityClient creates the client.
func NewEnerginetCapacityClient() *EnerginetCapacityClient {
	return &EnerginetCapacityClient{baseURL: energinetCapacityURL, client: &http.Client{Timeout: 30 * time.Second}}
}

// Fetch asks for the last three months and gives the newest one.
func (s *EnerginetCapacityClient) Fetch() ([]MunicipalCapacity, error) {
	q := url.Values{}
	q.Set("start", "now")
	q.Set("startOffset", "-P3M")
	q.Set("columns", "Month,MunicipalityNo,SolarPowerCapacity,NumberSolarPanels")
	q.Set("sort", "Month DESC")
	// Three months of 98 municipalities are under 300 rows.
	q.Set("limit", "1000")
	req, err := http.NewRequest(http.MethodGet, s.baseURL+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body[:min(len(body), 200)])))
	}
	return ParseEnerginetCapacity(body)
}

// ParseEnerginetCapacity reads an answer of the dataset into the figures of
// its newest month. A municipality without a solar figure (null) is left out,
// not stored as 0, and so is a row whose number is not a municipality's
// (three digits, 101 to 860).
func ParseEnerginetCapacity(body []byte) ([]MunicipalCapacity, error) {
	var page struct {
		Records []struct {
			Month          string   `json:"Month"`
			MunicipalityNo string   `json:"MunicipalityNo"`
			Solar          *float64 `json:"SolarPowerCapacity"`
			Units          *float64 `json:"NumberSolarPanels"`
		} `json:"records"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, err
	}
	var newest time.Time
	var out []MunicipalCapacity
	for _, r := range page.Records {
		// The month is Danish local time without a zone; only its date is used.
		at, err := time.Parse("2006-01-02T15:04:05", r.Month)
		if err != nil || r.Solar == nil || !danishMunicipality(r.MunicipalityNo) {
			continue
		}
		if at.After(newest) {
			newest, out = at, out[:0]
		}
		if !at.Equal(newest) {
			continue
		}
		c := MunicipalCapacity{Country: "DK", Municipality: r.MunicipalityNo, Kind: "solar", MW: *r.Solar, AsOf: at}
		if r.Units != nil {
			c.Units = int(*r.Units)
		}
		out = append(out, c)
	}
	return out, nil
}

func danishMunicipality(no string) bool {
	if len(no) != 3 {
		return false
	}
	for _, d := range no {
		if d < '0' || d > '9' {
			return false
		}
	}
	return no >= "101"
}
