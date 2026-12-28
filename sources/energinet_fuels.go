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

// Denmark's thermal generation per fuel, from Energinet's Energi Data Service
// (api.energidataservice.dk, dataset GenerationProdTypeExchange, licence
// CC BY 4.0, credit "Source: Energinet (www.energidataservice.dk)"): one
// value an hour per price area, published one to two hours after the hour.
// An hour comes first as "Initial" and is replaced by "Preliminary" about
// three weeks later and by a final version after that, so the last weeks are
// worth reading again now and then.
//
// The real-time dataset (energinet.go) only tells thermal units of 100 MW
// and more from the smaller ones; this one names the fuel.
//
// The API needs no key. Its limits are per dataset and tight (429 after a few
// quick requests): ask once an hour at most.

// energinetFuels maps the dataset's columns to the fuels stored. Biogas is
// counted as biomass.
var energinetFuels = map[string]string{
	"Biomass":        "biomass",
	"Biogas":         "biomass",
	"Waste":          "waste",
	"FossilGas":      "gas",
	"FossilOil":      "oil",
	"FossilHardCoal": "coal",
}

const (
	energinetFuelsURL = "https://api.energidataservice.dk/dataset/GenerationProdTypeExchange"
	// Forty days of one price area are 960 rows.
	energinetFuelsLimit = 3000
)

// EnerginetFuelPoint is one price area's generation from one fuel in the hour
// that starts at Start.
type EnerginetFuelPoint struct {
	Zone  string
	Fuel  string
	Start time.Time
	MW    float64
}

// EnerginetFuelsClient asks the dataset.
type EnerginetFuelsClient struct {
	baseURL string
	client  *http.Client
}

// NewEnerginetFuelsClient creates the client.
func NewEnerginetFuelsClient() *EnerginetFuelsClient {
	return &EnerginetFuelsClient{baseURL: energinetFuelsURL, client: &http.Client{Timeout: 30 * time.Second}}
}

// Fetch asks for the price areas' hours from start on.
func (s *EnerginetFuelsClient) Fetch(zones []string, start time.Time) ([]EnerginetFuelPoint, error) {
	filter, err := json.Marshal(map[string][]string{"PriceArea": zones})
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("start", start.UTC().Format("2006-01-02T15:04"))
	q.Set("timezone", "UTC")
	q.Set("filter", string(filter))
	q.Set("columns", "TimeUTC,PriceArea,Biomass,Biogas,Waste,FossilGas,FossilOil,FossilHardCoal")
	q.Set("sort", "TimeUTC ASC")
	q.Set("limit", fmt.Sprint(energinetFuelsLimit))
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
	return ParseEnerginetFuels(body)
}

// ParseEnerginetFuels reads an answer of the dataset into one point per price
// area, fuel and hour. Columns of the same fuel are added up; a fuel all of
// whose columns are missing (null) in an hour is left out, not stored as 0.
func ParseEnerginetFuels(body []byte) ([]EnerginetFuelPoint, error) {
	var page struct {
		Records []map[string]any `json:"records"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, err
	}
	var points []EnerginetFuelPoint
	for _, r := range page.Records {
		zone, _ := r["PriceArea"].(string)
		if zone != "DK1" && zone != "DK2" {
			continue
		}
		raw, _ := r["TimeUTC"].(string)
		at, err := time.Parse("2006-01-02T15:04:05", raw)
		if err != nil {
			continue
		}
		byFuel := make(map[string]float64)
		for column, fuel := range energinetFuels {
			if v, ok := r[column].(float64); ok {
				byFuel[fuel] += v
			}
		}
		for fuel, mw := range byFuel {
			points = append(points, EnerginetFuelPoint{Zone: zone, Fuel: fuel, Start: at.UTC(), MW: mw})
		}
	}
	return points, nil
}
