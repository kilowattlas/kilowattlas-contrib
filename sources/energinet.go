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

// Denmark in real time, from Energinet's Energi Data Service
// (api.energidataservice.dk, licence CC BY 4.0, credit "Source: Energinet
// (www.energidataservice.dk)"): generation per kind of source in DK1 and DK2,
// one value every five minutes (dataset ElectricityProdex5MinRealtime).
//
// The API needs no key. Its limits are per dataset and tight (it answers 429
// after a few quick requests), and Energinet asks that the platform is not
// used as a live backend: ask no more often than every five minutes, for the
// values since the newest already held (a value can be revised for a while),
// and serve readers from a copy of your own.

// energinetKinds maps the dataset's columns to the kinds stored.
var energinetKinds = map[string]string{
	"OffshoreWindPower": "wind_offshore",
	"OnshoreWindPower":  "wind_onshore",
	"SolarPower":        "solar",
	"ProductionGe100MW": "thermal_large",
	"ProductionLt100MW": "thermal_small",
}

const (
	energinetBaseURL = "https://api.energidataservice.dk/dataset/ElectricityProdex5MinRealtime"
	// A day of both zones is 576 rows.
	energinetLimit = 2000
)

// EnerginetPoint is one value.
type EnerginetPoint struct {
	Zone  string
	Kind  string
	Start time.Time
	MW    float64
}

// EnerginetClient asks the dataset.
type EnerginetClient struct {
	baseURL string
	client  *http.Client
}

// NewEnerginetClient creates the client.
func NewEnerginetClient() *EnerginetClient {
	return &EnerginetClient{baseURL: energinetBaseURL, client: &http.Client{Timeout: 30 * time.Second}}
}

// Fetch asks for every value from start on.
func (s *EnerginetClient) Fetch(start time.Time) ([]EnerginetPoint, error) {
	q := url.Values{}
	// The API takes local-free minutes ("2026-12-21T18:00") in UTC with the UTC column.
	q.Set("start", start.UTC().Format("2006-01-02T15:04"))
	q.Set("timezone", "UTC")
	q.Set("columns", "Minutes5UTC,PriceArea,OffshoreWindPower,OnshoreWindPower,SolarPower,ProductionGe100MW,ProductionLt100MW")
	q.Set("sort", "Minutes5UTC ASC")
	q.Set("limit", fmt.Sprint(energinetLimit))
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
	return ParseEnerginet(body)
}

// ParseEnerginet reads an answer of the dataset into points. A missing value
// (null) is left out, not stored as 0.
func ParseEnerginet(body []byte) ([]EnerginetPoint, error) {
	var page struct {
		Records []map[string]any `json:"records"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, err
	}
	var points []EnerginetPoint
	for _, r := range page.Records {
		zone, _ := r["PriceArea"].(string)
		if zone != "DK1" && zone != "DK2" {
			continue
		}
		raw, _ := r["Minutes5UTC"].(string)
		at, err := time.Parse("2006-01-02T15:04:05", raw)
		if err != nil {
			continue
		}
		for column, kind := range energinetKinds {
			v, ok := r[column].(float64)
			if !ok {
				continue
			}
			points = append(points, EnerginetPoint{Zone: zone, Kind: kind, Start: at.UTC(), MW: v})
		}
	}
	return points, nil
}
