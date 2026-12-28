package sources

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"time"
)

// eSett Open Data API — fallback source for Swedish production when ENTSO-E gaps.
// EXP16/Aggregate returns aggregated production per MBA (bidding zone) and unit type.
// Free, no API key. Accepts the same EIC codes as ENTSO-E (SwedenSE1..SE4).
const esettAPIBase = "https://api.opendata.esett.com/EXP16/Aggregate"

// eSett requires this exact datetime layout (yyyy-MM-dd'T'HH:mm:ss.SSSX);
// plain dates are rejected with HTTP 400. The response, however, carries no
// milliseconds, so it is parsed with a separate layout.
const esettReqTimeLayout = "2006-01-02T15:04:05.000Z07:00"
const esettRespTimeLayout = "2006-01-02T15:04:05Z"

// EsettService handles eSett Open Data API interactions
type EsettService struct {
	client *http.Client
}

// NewEsettService creates a new eSett service. eSett is fast and needs no token.
func NewEsettService() *EsettService {
	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   30 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}

	return &EsettService{
		client: &http.Client{
			Timeout:   60 * time.Second,
			Transport: transport,
		},
	}
}

// esettAggregateRecord is one hourly record from EXP16/Aggregate.
// Missing fields decode to 0, which is fine (we skip zero values).
type esettAggregateRecord struct {
	TimestampUTC  string  `json:"timestampUTC"` // e.g. "2026-05-31T21:00:00Z"
	MBA           string  `json:"mba"`          // e.g. "SE3"
	Hydro         float64 `json:"hydro"`
	Nuclear       float64 `json:"nuclear"`
	Solar         float64 `json:"solar"`
	Thermal       float64 `json:"thermal"`
	Wind          float64 `json:"wind"`
	WindOffshore  float64 `json:"windOffshore"`
	EnergyStorage float64 `json:"energyStorage"`
	Other         float64 `json:"other"`
	Total         float64 `json:"total"`
}

// esettProductions maps an eSett record to the production_type names the
// allocators expect. Names are chosen to satisfy the allocator's substring
// buckets ('Wind'/'Hydro'/'Nuclear'/'Solar' else other) AND the carry-forward
// queries that key on the exact strings "Nuclear" and "Other". Zero values are
// skipped so we don't insert spurious 0-MW rows.
func esettProductions(r esettAggregateRecord) map[string]float64 {
	raw := map[string]float64{
		"Wind Onshore":          r.Wind,
		"Wind Offshore":         r.WindOffshore,
		"Hydro Water Reservoir": r.Hydro,
		"Nuclear":               r.Nuclear,
		"Solar":                 r.Solar,
		"Thermal Other":         r.Thermal,
		"Energy Storage Other":  r.EnergyStorage,
		"Other":                 r.Other,
	}
	out := make(map[string]float64, len(raw))
	for k, v := range raw {
		if v != 0 {
			out[k] = v
		}
	}
	return out
}

// GetActualGenerationPerZone fetches recent actual production for a zone from
// eSett and expands each hourly record into four 15-min points (:00/:15/:30/:45)
// carrying the same MW, since the allocators query exact 15-min timestamps.
// Signature mirrors EntsoeService.GetActualGenerationPerZone so call sites are
// interchangeable. Returns points newest-first.
func (s *EsettService) GetActualGenerationPerZone(zoneEIC string) ([]ProductionByType, error) {
	end := time.Now().UTC()
	start := end.Add(-48 * time.Hour)

	q := url.Values{}
	q.Set("start", start.Format(esettReqTimeLayout))
	q.Set("end", end.Format(esettReqTimeLayout))
	q.Set("mba", zoneEIC)
	q.Set("resolution", "hour")
	reqURL := esettAPIBase + "?" + q.Encode()

	resp, err := s.client.Get(reqURL)
	if err != nil {
		return nil, fmt.Errorf("eSett request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read eSett response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		snippet := string(body)
		if len(snippet) > 400 {
			snippet = snippet[:400]
		}
		return nil, fmt.Errorf("eSett HTTP %d: %s", resp.StatusCode, snippet)
	}

	var records []esettAggregateRecord
	if err := json.Unmarshal(body, &records); err != nil {
		return nil, fmt.Errorf("failed to parse eSett JSON: %w", err)
	}

	var result []ProductionByType
	for _, r := range records {
		hourTS, err := time.Parse(esettRespTimeLayout, r.TimestampUTC)
		if err != nil {
			continue
		}
		prods := esettProductions(r)
		if len(prods) == 0 {
			continue
		}
		total := 0.0
		for _, v := range prods {
			total += v
		}
		// Expand the hourly value into four 15-min slots.
		for slot := 0; slot < 4; slot++ {
			ts := hourTS.Add(time.Duration(slot) * 15 * time.Minute)
			// Copy the map so downstream mutation can't alias across slots.
			pcopy := make(map[string]float64, len(prods))
			for k, v := range prods {
				pcopy[k] = v
			}
			result = append(result, ProductionByType{
				Timestamp:   ts,
				Productions: pcopy,
				TotalMW:     total,
				IsForecast:  false,
			})
		}
	}

	// Newest-first, matching the ENTSO-E method's contract.
	sort.Slice(result, func(i, j int) bool {
		return result[i].Timestamp.After(result[j].Timestamp)
	})
	return result, nil
}
