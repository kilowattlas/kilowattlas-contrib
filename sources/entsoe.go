package sources

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ENTSO-E API base URL
const EntsoeAPIBase = "https://web-api.tp.entsoe.eu/api"

// Swedish bidding zones (EIC codes)
const (
	SwedenSE1     = "10Y1001A1001A44P" // SE1 - Luleå
	SwedenSE2     = "10Y1001A1001A45N" // SE2 - Sundsvall
	SwedenSE3     = "10Y1001A1001A46L" // SE3 - Stockholm
	SwedenSE4     = "10Y1001A1001A47J" // SE4 - Malmö
	SwedenControl = "10YSE-1--------K" // Sweden control area
)

// EntsoeService handles ENTSO-E API interactions
type EntsoeService struct {
	apiToken string
	client   *http.Client
}

// NewEntsoeService creates a new ENTSO-E service
func NewEntsoeService(token string) *EntsoeService {
	// Custom transport with increased timeouts for slow ENTSO-E API
	// ENTSO-E API can be slow (20-30+ seconds) and variable in response time
	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   45 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   45 * time.Second, // ENTSO-E can be slow to establish TLS
		ResponseHeaderTimeout: 45 * time.Second, // ENTSO-E can take 30+ seconds to respond
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}

	return &EntsoeService{
		apiToken: token,
		client: &http.Client{
			Timeout:   90 * time.Second, // Overall request timeout - ENTSO-E needs time
			Transport: transport,
		},
	}
}

var entsoeTokenRe = regexp.MustCompile(`securityToken=[^&\s"]*`)

// redactEntsoeToken hides the API token in a request URL or an error text.
func redactEntsoeToken(s string) string {
	return entsoeTokenRe.ReplaceAllString(s, "securityToken=REDACTED")
}

// Token is the security token the service asks with, for a request built
// outside this package (EntsoeAPIBase + "?securityToken=" + Token() + ...).
func (s *EntsoeService) Token() string {
	return s.apiToken
}

// get is client.Get for an ENTSO-E URL. A transport failure is a *url.Error
// whose text is the full request URL, token included; that error ends up in
// logs and, before, in API responses, so its URL is redacted here.
func (s *EntsoeService) Get(u string) (*http.Response, error) {
	resp, err := s.client.Get(u)
	if err != nil {
		var ue *neturl.Error
		if errors.As(err, &ue) {
			ue.URL = redactEntsoeToken(ue.URL)
			return nil, ue
		}
		return nil, errors.New(redactEntsoeToken(err.Error()))
	}
	return resp, nil
}

// TimeSeries represents ENTSO-E time series data
type TimeSeries struct {
	MktPSRType MktPSRType `xml:"MktPSRType"`
	Period     Period     `xml:"Period"`
}

// PowerSystemResource represents a generation unit
type PowerSystemResource struct {
	MRID string `xml:"mRID"`
	Name string `xml:"name"`
}

// MktPSRType represents production source type
type MktPSRType struct {
	PsrType              string              `xml:"psrType"`
	PowerSystemResources PowerSystemResource `xml:"PowerSystemResources"`
}

// Period represents a time period in ENTSO-E data
type Period struct {
	TimeInterval TimeInterval `xml:"timeInterval"`
	Resolution   string       `xml:"resolution"`
	Points       []Point      `xml:"Point"`
}

// parsePT parses an ENTSO-E ISO-8601 duration like "PT60M", "PT15M", "PT30M", "PT1H".
// Returns the spacing between consecutive Points in the period. Defaults to 1h on parse failure.
func ParsePT(s string) time.Duration {
	if len(s) < 3 || s[:2] != "PT" {
		return time.Hour
	}
	body := s[2:]
	unit := body[len(body)-1]
	numStr := body[:len(body)-1]
	n, err := strconv.Atoi(numStr)
	if err != nil || n <= 0 {
		return time.Hour
	}
	switch unit {
	case 'M':
		return time.Duration(n) * time.Minute
	case 'H':
		return time.Duration(n) * time.Hour
	case 'S':
		return time.Duration(n) * time.Second
	default:
		return time.Hour
	}
}

// TimeInterval represents start and end time
type TimeInterval struct {
	Start string `xml:"start"`
	End   string `xml:"end"`
}

// Point represents a data point
type Point struct {
	Position int     `xml:"position"`
	Price    float64 `xml:"price.amount"`
	Quantity float64 `xml:"quantity"`
}

// PublicationMarketDocument is the root XML structure from ENTSO-E
type PublicationMarketDocument struct {
	XMLName    xml.Name     `xml:"Publication_MarketDocument"`
	TimeSeries []TimeSeries `xml:"TimeSeries"`
}

// GLMarketDocument is the root XML structure for generation load data
type GLMarketDocument struct {
	XMLName    xml.Name     `xml:"GL_MarketDocument"`
	TimeSeries []TimeSeries `xml:"TimeSeries"`
}

// ElectricityPrice represents a single price point
type ElectricityPrice struct {
	Timestamp time.Time `json:"timestamp"`
	Price     float64   `json:"price"`
	Zone      string    `json:"zone"`
}

// GetDayAheadPrices fetches day-ahead electricity prices for a bidding zone
// (EIC code). Each series carries its own resolution (PT60M, PT15M, …); since
// SDAC's October 2025 move to 15-minute MTUs a response can mix them, and
// parseSeriesDocument keeps the finest one per period.
func (s *EntsoeService) GetDayAheadPrices(zone string, start, end time.Time) ([]ElectricityPrice, error) {
	points, err := s.fetchSeries(fmt.Sprintf("documentType=A44&in_Domain=%s&out_Domain=%s", zone, zone), start, end, true)
	if err != nil {
		return nil, err
	}
	prices := make([]ElectricityPrice, 0, len(points))
	for _, p := range points {
		prices = append(prices, ElectricityPrice{Timestamp: p.Timestamp, Price: p.Value, Zone: zone})
	}
	return prices, nil
}

// GetAllSwedishPrices fetches prices for all Swedish bidding zones
func (s *EntsoeService) GetAllSwedishPrices(start, end time.Time) (map[string][]ElectricityPrice, error) {
	zones := []string{SwedenSE1, SwedenSE2, SwedenSE3, SwedenSE4}
	result := make(map[string][]ElectricityPrice)

	for _, zone := range zones {
		prices, err := s.GetDayAheadPrices(zone, start, end)
		if err != nil {
			return nil, fmt.Errorf("failed to fetch prices for zone %s: %w", zone, err)
		}
		result[zone] = prices
	}

	return result, nil
}

// GetCurrentPrices fetches current hour prices for all Swedish zones
func (s *EntsoeService) GetCurrentPrices() (map[string]float64, error) {
	now := time.Now().UTC()
	start := now.Truncate(time.Hour)
	end := start.Add(2 * time.Hour)

	zones := []string{SwedenSE1, SwedenSE2, SwedenSE3, SwedenSE4}
	result := make(map[string]float64)

	for _, zone := range zones {
		prices, err := s.GetDayAheadPrices(zone, start, end)
		if err != nil {
			continue
		}
		if len(prices) > 0 {
			result[zone] = prices[0].Price
		}
	}

	return result, nil
}

// ProductionByType represents electricity generation by production type
type ProductionByType struct {
	Timestamp   time.Time          `json:"timestamp"`
	Productions map[string]float64 `json:"productions"` // MW by production type
	TotalMW     float64            `json:"total_mw"`
	IsForecast  bool               `json:"is_forecast"` // True if this is forecast data, false if actual
}

// GetActualGenerationPerType fetches real-time electricity generation by production type for Sweden
func (s *EntsoeService) GetActualGenerationPerType() (*ProductionByType, error) {
	return s.GetActualGenerationPerTypeAt(time.Time{})
}

// GetActualGenerationPerZone fetches real-time electricity generation for a specific bidding zone
func (s *EntsoeService) GetActualGenerationPerZone(zoneEIC string) ([]ProductionByType, error) {
	// Fetch 48 hours to ensure we get at least 24 hours of actual data (ENTSO-E has delays)
	end := time.Now().UTC()
	start := end.Add(-48 * time.Hour)

	startStr := start.Format("200601021504")
	endStr := end.Format("200601021504")

	fmt.Printf("[ENTSO-E] Fetching 48h production data for zone %s from %s to %s (UTC)\n", zoneEIC, start.Format("2006-01-02 15:04"), end.Format("2006-01-02 15:04"))

	// Document type A75 = Actual generation per type, A16 = Realised
	url := fmt.Sprintf("%s?securityToken=%s&documentType=A75&processType=A16&in_Domain=%s&periodStart=%s&periodEnd=%s",
		EntsoeAPIBase,
		s.apiToken,
		zoneEIC, // Use the specific bidding zone instead of SwedenControl
		startStr,
		endStr,
	)

	resp, err := s.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch generation data for zone %s: %w", zoneEIC, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ENTSO-E API error for zone %s (status %d): %s", zoneEIC, resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var doc GLMarketDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("failed to parse XML: %w", err)
	}

	// Keep 15-minute intervals (don't aggregate to hourly)
	quarterHourData := make(map[time.Time]map[string]float64)

	for _, ts := range doc.TimeSeries {
		psrType := PSRTypeName(ts.MktPSRType.PsrType)

		if len(ts.Period.Points) == 0 {
			continue
		}

		periodStart, err := time.Parse("2006-01-02T15:04Z", ts.Period.TimeInterval.Start)
		if err != nil {
			continue
		}

		for _, point := range ts.Period.Points {
			// ENTSO-E returns data in 15-minute intervals - keep them as is
			timestamp := periodStart.Add(time.Duration(point.Position-1) * 15 * time.Minute)

			if quarterHourData[timestamp] == nil {
				quarterHourData[timestamp] = make(map[string]float64)
			}

			quarterHourData[timestamp][psrType] = point.Quantity
		}
	}

	// Convert map to sorted slice (newest first)
	var result []ProductionByType
	for timestamp, productions := range quarterHourData {
		var total float64
		for _, value := range productions {
			total += value
		}

		result = append(result, ProductionByType{
			Timestamp:   timestamp,
			Productions: productions,
			TotalMW:     total,
			IsForecast:  false, // This is actual data
		})
	}

	// Sort by timestamp descending (newest first)
	for i := 0; i < len(result); i++ {
		for j := i + 1; j < len(result); j++ {
			if result[i].Timestamp.Before(result[j].Timestamp) {
				result[i], result[j] = result[j], result[i]
			}
		}
	}

	// Limit to 96 entries (24 hours × 4 fifteen-minute intervals)
	if len(result) > 96 {
		result = result[:96]
	}

	if len(result) > 0 {
		hoursOfData := float64(len(result)) / 4.0
		fmt.Printf("[ENTSO-E] Received %d data points (%.1f hours) for zone %s. Newest: %s, Oldest: %s (UTC)\n",
			len(result),
			hoursOfData,
			zoneEIC,
			result[0].Timestamp.Format("2006-01-02 15:04"),
			result[len(result)-1].Timestamp.Format("2006-01-02 15:04"))
	} else {
		fmt.Printf("[ENTSO-E] Warning: No production data received for zone %s\n", zoneEIC)
	}

	return result, nil
}

// GetGenerationForecastPerZone fetches day-ahead generation forecast for a specific bidding zone
func (s *EntsoeService) GetGenerationForecastPerZone(zoneEIC string) ([]ProductionByType, error) {
	// Fetch forecast data from 24h ago to 48h ahead to cover gaps where actuals haven't arrived yet
	start := time.Now().UTC().Add(-24 * time.Hour)
	end := start.Add(72 * time.Hour)

	startStr := start.Format("200601021504")
	endStr := end.Format("200601021504")

	fmt.Printf("[ENTSO-E] Fetching forecast data for zone %s from %s to %s (UTC)\n", zoneEIC, start.Format("2006-01-02 15:04"), end.Format("2006-01-02 15:04"))

	// Document type A69 = Day-ahead generation forecast, A01 = Day ahead
	url := fmt.Sprintf("%s?securityToken=%s&documentType=A69&processType=A01&in_Domain=%s&periodStart=%s&periodEnd=%s",
		EntsoeAPIBase,
		s.apiToken,
		zoneEIC, // Use the specific bidding zone
		startStr,
		endStr,
	)

	resp, err := s.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch forecast data for zone %s: %w", zoneEIC, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ENTSO-E forecast API error for zone %s (status %d): %s", zoneEIC, resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read forecast response: %w", err)
	}

	var doc GLMarketDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("failed to parse forecast XML: %w", err)
	}

	// Keep 15-minute intervals (don't aggregate to hourly)
	quarterHourData := make(map[time.Time]map[string]float64)

	for _, ts := range doc.TimeSeries {
		psrType := PSRTypeName(ts.MktPSRType.PsrType)

		if len(ts.Period.Points) == 0 {
			continue
		}

		periodStart, err := time.Parse("2006-01-02T15:04Z", ts.Period.TimeInterval.Start)
		if err != nil {
			continue
		}

		for _, point := range ts.Period.Points {
			// ENTSO-E returns forecast data in 15-minute intervals
			timestamp := periodStart.Add(time.Duration(point.Position-1) * 15 * time.Minute)

			if quarterHourData[timestamp] == nil {
				quarterHourData[timestamp] = make(map[string]float64)
			}

			quarterHourData[timestamp][psrType] = point.Quantity
		}
	}

	// Also fetch intraday forecast (A18) to fill gaps between actuals and day-ahead forecast
	intradayURL := fmt.Sprintf("%s?securityToken=%s&documentType=A69&processType=A18&in_Domain=%s&periodStart=%s&periodEnd=%s",
		EntsoeAPIBase,
		s.apiToken,
		zoneEIC,
		startStr,
		endStr,
	)

	intradayResp, err := s.Get(intradayURL)
	if err != nil {
		fmt.Printf("[ENTSO-E] Warning: failed to fetch intraday forecast for zone %s: %v\n", zoneEIC, err)
	} else {
		defer intradayResp.Body.Close()
		if intradayResp.StatusCode == http.StatusOK {
			intradayBody, err := io.ReadAll(intradayResp.Body)
			if err == nil {
				var intradayDoc GLMarketDocument
				if err := xml.Unmarshal(intradayBody, &intradayDoc); err == nil {
					intradayCount := 0
					for _, ts := range intradayDoc.TimeSeries {
						psrType := PSRTypeName(ts.MktPSRType.PsrType)
						if len(ts.Period.Points) == 0 {
							continue
						}
						periodStart, err := time.Parse("2006-01-02T15:04Z", ts.Period.TimeInterval.Start)
						if err != nil {
							continue
						}
						for _, point := range ts.Period.Points {
							timestamp := periodStart.Add(time.Duration(point.Position-1) * 15 * time.Minute)
							// Only fill gaps — don't overwrite day-ahead data
							if quarterHourData[timestamp] == nil {
								quarterHourData[timestamp] = make(map[string]float64)
							}
							if _, exists := quarterHourData[timestamp][psrType]; !exists {
								quarterHourData[timestamp][psrType] = point.Quantity
								intradayCount++
							}
						}
					}
					if intradayCount > 0 {
						fmt.Printf("[ENTSO-E] Filled %d gaps with intraday forecast for zone %s\n", intradayCount, zoneEIC)
					}
				}
			}
		}
	}

	// Convert map to sorted slice (newest first)
	var result []ProductionByType
	for timestamp, productions := range quarterHourData {
		var total float64
		for _, value := range productions {
			total += value
		}

		result = append(result, ProductionByType{
			Timestamp:   timestamp,
			Productions: productions,
			TotalMW:     total,
			IsForecast:  true, // This is forecast data
		})
	}

	// Sort by timestamp descending (newest first)
	for i := 0; i < len(result); i++ {
		for j := i + 1; j < len(result); j++ {
			if result[i].Timestamp.Before(result[j].Timestamp) {
				result[i], result[j] = result[j], result[i]
			}
		}
	}

	if len(result) > 0 {
		fmt.Printf("[ENTSO-E] Received %d total forecast data points for zone %s. Newest: %s, Oldest: %s (UTC)\n",
			len(result),
			zoneEIC,
			result[0].Timestamp.Format("2006-01-02 15:04"),
			result[len(result)-1].Timestamp.Format("2006-01-02 15:04"))
	} else {
		fmt.Printf("[ENTSO-E] Warning: No forecast data received for zone %s\n", zoneEIC)
	}

	return result, nil
}

// GetActualGenerationPerTypeAt fetches electricity generation at a specific time
func (s *EntsoeService) GetActualGenerationPerTypeAt(targetTime time.Time) (*ProductionByType, error) {
	var start, end time.Time

	if targetTime.IsZero() {
		// Use yesterday's date to get most recent available data
		yesterday := time.Now().UTC().AddDate(0, 0, -1)
		start = time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 12, 0, 0, 0, time.UTC)
	} else {
		// Use the specified time
		start = targetTime.UTC()
	}

	end = start.Add(1 * time.Hour)

	startStr := start.Format("200601021504")
	endStr := end.Format("200601021504")

	// Document type A75 = Actual generation per type, A16 = Realised
	url := fmt.Sprintf("%s?securityToken=%s&documentType=A75&processType=A16&in_Domain=%s&periodStart=%s&periodEnd=%s",
		EntsoeAPIBase,
		s.apiToken,
		SwedenControl,
		startStr,
		endStr,
	)

	resp, err := s.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch generation data: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ENTSO-E API error (status %d): %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var doc GLMarketDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("failed to parse XML: %w", err)
	}

	// Extract production data by type
	productions := make(map[string]float64)
	var latestTimestamp time.Time

	for _, ts := range doc.TimeSeries {
		psrType := PSRTypeName(ts.MktPSRType.PsrType)

		if len(ts.Period.Points) == 0 {
			continue
		}

		periodStart, err := time.Parse("2006-01-02T15:04Z", ts.Period.TimeInterval.Start)
		if err != nil {
			continue
		}

		// Get the most recent point
		lastPoint := ts.Period.Points[len(ts.Period.Points)-1]
		timestamp := periodStart.Add(time.Duration(lastPoint.Position-1) * 15 * time.Minute)

		if timestamp.After(latestTimestamp) {
			latestTimestamp = timestamp
		}

		productions[psrType] = lastPoint.Quantity
	}

	// Calculate total
	var total float64
	for _, value := range productions {
		total += value
	}

	return &ProductionByType{
		Timestamp:   latestTimestamp,
		Productions: productions,
		TotalMW:     total,
	}, nil
}

// GetActualGenerationLast24Hours fetches production data for the last 24 hours
func (s *EntsoeService) GetActualGenerationLast24Hours() ([]ProductionByType, error) {
	// Fetch 48 hours to ensure we get at least 24 hours of actual data (ENTSO-E has delays)
	end := time.Now().UTC()
	start := end.Add(-48 * time.Hour)

	startStr := start.Format("200601021504")
	endStr := end.Format("200601021504")

	fmt.Printf("[ENTSO-E] Fetching 48h production data from %s to %s (UTC)\n", start.Format("2006-01-02 15:04"), end.Format("2006-01-02 15:04"))

	// Document type A75 = Actual generation per type, A16 = Realised
	url := fmt.Sprintf("%s?securityToken=%s&documentType=A75&processType=A16&in_Domain=%s&periodStart=%s&periodEnd=%s",
		EntsoeAPIBase,
		s.apiToken,
		SwedenControl,
		startStr,
		endStr,
	)

	resp, err := s.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch generation data: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ENTSO-E API error (status %d): %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var doc GLMarketDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("failed to parse XML: %w", err)
	}

	// Keep 15-minute intervals (don't aggregate to hourly)
	quarterHourData := make(map[time.Time]map[string]float64)

	for _, ts := range doc.TimeSeries {
		psrType := PSRTypeName(ts.MktPSRType.PsrType)

		if len(ts.Period.Points) == 0 {
			continue
		}

		periodStart, err := time.Parse("2006-01-02T15:04Z", ts.Period.TimeInterval.Start)
		if err != nil {
			continue
		}

		for _, point := range ts.Period.Points {
			// ENTSO-E returns data in 15-minute intervals - keep them as is
			timestamp := periodStart.Add(time.Duration(point.Position-1) * 15 * time.Minute)

			if quarterHourData[timestamp] == nil {
				quarterHourData[timestamp] = make(map[string]float64)
			}

			quarterHourData[timestamp][psrType] = point.Quantity
		}
	}

	// Convert map to sorted slice (newest first)
	var result []ProductionByType
	for timestamp, productions := range quarterHourData {
		var total float64
		for _, value := range productions {
			total += value
		}

		result = append(result, ProductionByType{
			Timestamp:   timestamp,
			Productions: productions,
			TotalMW:     total,
			IsForecast:  false, // This is actual data
		})
	}

	// Sort by timestamp descending (newest first)
	for i := 0; i < len(result); i++ {
		for j := i + 1; j < len(result); j++ {
			if result[i].Timestamp.Before(result[j].Timestamp) {
				result[i], result[j] = result[j], result[i]
			}
		}
	}

	// Limit to 96 entries (24 hours × 4 fifteen-minute intervals)
	if len(result) > 96 {
		result = result[:96]
	}

	if len(result) > 0 {
		hoursOfData := float64(len(result)) / 4.0
		fmt.Printf("[ENTSO-E] Received %d data points (%.1f hours). Newest: %s, Oldest: %s (UTC)\n",
			len(result),
			hoursOfData,
			result[0].Timestamp.Format("2006-01-02 15:04"),
			result[len(result)-1].Timestamp.Format("2006-01-02 15:04"))
	} else {
		fmt.Printf("[ENTSO-E] Warning: No production data received\n")
	}

	return result, nil
}

// GetGenerationForecast fetches day-ahead generation forecast for the next 24-48 hours
func (s *EntsoeService) GetGenerationForecast() ([]ProductionByType, error) {
	// Fetch forecast data from now to 48 hours ahead
	start := time.Now().UTC()
	end := start.Add(48 * time.Hour)

	startStr := start.Format("200601021504")
	endStr := end.Format("200601021504")

	fmt.Printf("[ENTSO-E] Fetching forecast data from %s to %s (UTC)\n", start.Format("2006-01-02 15:04"), end.Format("2006-01-02 15:04"))

	// Document type A69 = Day-ahead generation forecast, A01 = Day ahead
	url := fmt.Sprintf("%s?securityToken=%s&documentType=A69&processType=A01&in_Domain=%s&periodStart=%s&periodEnd=%s",
		EntsoeAPIBase,
		s.apiToken,
		SwedenControl,
		startStr,
		endStr,
	)

	resp, err := s.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch forecast data: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ENTSO-E forecast API error (status %d): %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read forecast response: %w", err)
	}

	// Check if response is an Acknowledgement (error/no data)
	if strings.Contains(string(body), "<Acknowledgement_MarketDocument") {
		fmt.Printf("[ENTSO-E] WARNING: Forecast API returned Acknowledgement instead of data\n")
		fmt.Printf("[ENTSO-E] Full Acknowledgement response:\n%s\n", string(body))
		return []ProductionByType{}, nil // Return empty array, not error
	}

	var doc GLMarketDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("failed to parse forecast XML: %w", err)
	}

	fmt.Printf("[ENTSO-E] DEBUG: Parsed forecast XML - Found %d TimeSeries\n", len(doc.TimeSeries))

	// Keep 15-minute intervals (don't aggregate to hourly)
	quarterHourData := make(map[time.Time]map[string]float64)

	for _, ts := range doc.TimeSeries {
		psrType := PSRTypeName(ts.MktPSRType.PsrType)

		if len(ts.Period.Points) == 0 {
			continue
		}

		periodStart, err := time.Parse("2006-01-02T15:04Z", ts.Period.TimeInterval.Start)
		if err != nil {
			continue
		}

		for _, point := range ts.Period.Points {
			// ENTSO-E returns forecast data in 15-minute intervals
			timestamp := periodStart.Add(time.Duration(point.Position-1) * 15 * time.Minute)

			if quarterHourData[timestamp] == nil {
				quarterHourData[timestamp] = make(map[string]float64)
			}

			quarterHourData[timestamp][psrType] = point.Quantity
		}
	}

	// Convert map to sorted slice (newest first)
	var result []ProductionByType
	for timestamp, productions := range quarterHourData {
		var total float64
		for _, value := range productions {
			total += value
		}

		result = append(result, ProductionByType{
			Timestamp:   timestamp,
			Productions: productions,
			TotalMW:     total,
			IsForecast:  true, // This is forecast data
		})
	}

	// Sort by timestamp descending (newest first)
	for i := 0; i < len(result); i++ {
		for j := i + 1; j < len(result); j++ {
			if result[i].Timestamp.Before(result[j].Timestamp) {
				result[i], result[j] = result[j], result[i]
			}
		}
	}

	// Limit to 96 entries (24 hours × 4 fifteen-minute intervals, or 24 hours if hourly)
	if len(result) > 96 {
		result = result[:96]
	}

	if len(result) > 0 {
		fmt.Printf("[ENTSO-E] Received %d forecast data points. Newest: %s, Oldest: %s (UTC)\n",
			len(result),
			result[0].Timestamp.Format("2006-01-02 15:04"),
			result[len(result)-1].Timestamp.Format("2006-01-02 15:04"))
	} else {
		fmt.Printf("[ENTSO-E] Warning: No forecast data received\n")
	}

	return result, nil
}

// GetHistoricalForecast fetches day-ahead forecast for a specific historical time period to fill gaps
func (s *EntsoeService) GetHistoricalForecast(start, end time.Time) ([]ProductionByType, error) {
	// Expand the time range slightly to ensure we get all data points
	startExpanded := start.Add(-1 * time.Hour)
	endExpanded := end.Add(1 * time.Hour)

	startStr := startExpanded.Format("200601021504")
	endStr := endExpanded.Format("200601021504")

	fmt.Printf("[ENTSO-E] Fetching historical forecast to fill gap from %s to %s (UTC)\n",
		startExpanded.Format("2006-01-02 15:04"), endExpanded.Format("2006-01-02 15:04"))

	// Document type A69 = Day-ahead generation forecast, A01 = Day ahead
	url := fmt.Sprintf("%s?securityToken=%s&documentType=A69&processType=A01&in_Domain=%s&periodStart=%s&periodEnd=%s",
		EntsoeAPIBase,
		s.apiToken,
		SwedenControl,
		startStr,
		endStr,
	)

	resp, err := s.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch historical forecast: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ENTSO-E historical forecast API error (status %d): %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read historical forecast response: %w", err)
	}

	var doc GLMarketDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("failed to parse historical forecast XML: %w", err)
	}

	// Keep 15-minute intervals
	quarterHourData := make(map[time.Time]map[string]float64)

	for _, ts := range doc.TimeSeries {
		psrType := PSRTypeName(ts.MktPSRType.PsrType)

		if len(ts.Period.Points) == 0 {
			continue
		}

		periodStart, err := time.Parse("2006-01-02T15:04Z", ts.Period.TimeInterval.Start)
		if err != nil {
			continue
		}

		for _, point := range ts.Period.Points {
			timestamp := periodStart.Add(time.Duration(point.Position-1) * 15 * time.Minute)

			if quarterHourData[timestamp] == nil {
				quarterHourData[timestamp] = make(map[string]float64)
			}

			quarterHourData[timestamp][psrType] = point.Quantity
		}
	}

	// Convert to sorted array
	timestamps := make([]time.Time, 0, len(quarterHourData))
	for ts := range quarterHourData {
		timestamps = append(timestamps, ts)
	}

	sort.Slice(timestamps, func(i, j int) bool {
		return timestamps[i].After(timestamps[j]) // Newest first
	})

	result := make([]ProductionByType, 0, len(timestamps))
	for _, ts := range timestamps {
		productions := quarterHourData[ts]
		total := 0.0
		for _, mw := range productions {
			total += mw
		}

		result = append(result, ProductionByType{
			Timestamp:   ts,
			Productions: productions,
			TotalMW:     total,
			IsForecast:  true, // This is forecast data
		})
	}

	if len(result) > 0 {
		fmt.Printf("[ENTSO-E] Received %d historical forecast data points. Newest: %s, Oldest: %s (UTC)\n",
			len(result),
			result[0].Timestamp.Format("2006-01-02 15:04"),
			result[len(result)-1].Timestamp.Format("2006-01-02 15:04"))
	} else {
		fmt.Printf("[ENTSO-E] Warning: No historical forecast data received for gap\n")
	}

	return result, nil
}

// InstalledCapacity represents installed generation capacity by type
type InstalledCapacity struct {
	Timestamp  time.Time          `json:"timestamp"`
	Capacities map[string]float64 `json:"capacities"` // MW by production type
}

// GetInstalledCapacity fetches installed generation capacity per type for Sweden
func (s *EntsoeService) GetInstalledCapacity() (*InstalledCapacity, error) {
	// Use a recent date for installed capacity (last year)
	end := time.Now().UTC()
	start := end.AddDate(-1, 0, 0) // 1 year ago

	startStr := start.Format("200601021504")
	endStr := end.Format("200601021504")

	// Document type A68 = Installed Generation Capacity per Type
	url := fmt.Sprintf("%s?securityToken=%s&documentType=A68&processType=A33&in_Domain=%s&periodStart=%s&periodEnd=%s",
		EntsoeAPIBase,
		s.apiToken,
		SwedenControl,
		startStr,
		endStr,
	)

	resp, err := s.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch capacity data: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ENTSO-E API error (status %d): %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var doc GLMarketDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("failed to parse XML: %w", err)
	}

	// Extract capacity data by type
	capacities := make(map[string]float64)
	var latestTimestamp time.Time

	for _, ts := range doc.TimeSeries {
		psrType := PSRTypeName(ts.MktPSRType.PsrType)

		if len(ts.Period.Points) == 0 {
			continue
		}

		periodStart, err := time.Parse("2006-01-02T15:04Z", ts.Period.TimeInterval.Start)
		if err != nil {
			continue
		}

		// Get the most recent point
		lastPoint := ts.Period.Points[len(ts.Period.Points)-1]
		timestamp := periodStart.Add(time.Duration(lastPoint.Position-1) * time.Hour)

		if timestamp.After(latestTimestamp) {
			latestTimestamp = timestamp
		}

		capacities[psrType] = lastPoint.Quantity
	}

	return &InstalledCapacity{
		Timestamp:  latestTimestamp,
		Capacities: capacities,
	}, nil
}

// PlantProduction represents production data for a single power plant
type PlantProduction struct {
	PlantCode    string             `json:"plant_code"`    // ENTSO-E plant EIC code
	PlantName    string             `json:"plant_name"`    // Plant name if available
	ProductionMW map[string]float64 `json:"production_mw"` // Production by type
	TotalMW      float64            `json:"total_mw"`
	Timestamp    time.Time          `json:"timestamp"`
}

// PerPlantProductionResponse represents all plant productions
type PerPlantProductionResponse struct {
	Timestamp time.Time                  `json:"timestamp"`
	Plants    map[string]PlantProduction `json:"plants"` // Keyed by plant code
}

// GetActualGenerationPerPlant fetches actual generation per individual generating unit
// Note: This data has approximately 5 days delay compared to aggregated data
func (s *EntsoeService) GetActualGenerationPerPlant() (*PerPlantProductionResponse, error) {
	// Per-plant data has ~5 day delay, fetch from 5 days ago for recent data
	targetDate := time.Now().UTC().AddDate(0, 0, -5)
	start := time.Date(targetDate.Year(), targetDate.Month(), targetDate.Day(), 12, 0, 0, 0, time.UTC)
	end := start.Add(1 * time.Hour)

	startStr := start.Format("200601021504")
	endStr := end.Format("200601021504")

	// Document type A73 = Actual generation per generation unit
	url := fmt.Sprintf("%s?securityToken=%s&documentType=A73&processType=A16&in_Domain=%s&periodStart=%s&periodEnd=%s",
		EntsoeAPIBase,
		s.apiToken,
		SwedenControl,
		startStr,
		endStr,
	)

	fmt.Printf("Fetching per-plant data from: %s (date: %s)\n", redactEntsoeToken(url), startStr)

	resp, err := s.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch per-plant data: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ENTSO-E API error (status %d): %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	// Debug: Log raw response snippet
	fmt.Printf("ENTSO-E A73 Response (first 1000 chars): %s\n", string(body[:min(1000, len(body))]))

	var doc GLMarketDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("failed to parse XML: %w", err)
	}

	// Debug: Log parsed data
	fmt.Printf("Parsed %d TimeSeries from A73 response\n", len(doc.TimeSeries))

	// Process per-plant data
	plants := make(map[string]PlantProduction)
	var latestTimestamp time.Time

	for _, ts := range doc.TimeSeries {
		psrType := PSRTypeName(ts.MktPSRType.PsrType)
		plantName := ts.MktPSRType.PowerSystemResources.Name
		plantMRID := ts.MktPSRType.PowerSystemResources.MRID

		if len(ts.Period.Points) == 0 {
			continue
		}

		periodStart, err := time.Parse("2006-01-02T15:04Z", ts.Period.TimeInterval.Start)
		if err != nil {
			continue
		}

		// Get the most recent point
		lastPoint := ts.Period.Points[len(ts.Period.Points)-1]
		timestamp := periodStart.Add(time.Duration(lastPoint.Position-1) * time.Hour)

		if timestamp.After(latestTimestamp) {
			latestTimestamp = timestamp
		}

		// Use plant MRID as the unique code
		plantCode := plantMRID
		if plantCode == "" {
			// Fallback to name if MRID not available
			plantCode = plantName
		}

		// Group production by plant (some plants have multiple units with same parent)
		// Extract base plant name (remove unit suffix like "G1", "G11", etc.)
		basePlantName := plantName
		if len(plantName) > 0 {
			// Try to extract base name (e.g., "Forsmark block 1" from "Forsmark block 1 G11")
			// This is a simple heuristic
			parts := []rune(plantName)
			for i := len(parts) - 1; i >= 0; i-- {
				if parts[i] == 'G' || parts[i] == 'g' {
					basePlantName = string(parts[:i])
					basePlantName = strings.TrimSpace(basePlantName)
					break
				}
			}
		}

		if plant, exists := plants[plantCode]; exists {
			// Add to existing plant
			if existing, ok := plant.ProductionMW[psrType]; ok {
				plant.ProductionMW[psrType] = existing + lastPoint.Quantity
			} else {
				plant.ProductionMW[psrType] = lastPoint.Quantity
			}
			plant.TotalMW += lastPoint.Quantity
			plants[plantCode] = plant
		} else {
			// Create new plant entry
			plants[plantCode] = PlantProduction{
				PlantCode:    plantCode,
				PlantName:    plantName,
				ProductionMW: map[string]float64{psrType: lastPoint.Quantity},
				TotalMW:      lastPoint.Quantity,
				Timestamp:    timestamp,
			}
		}

		fmt.Printf("Plant: %s (code: %s), Type: %s, Production: %.1f MW\n", plantName, plantCode, psrType, lastPoint.Quantity)
	}

	return &PerPlantProductionResponse{
		Timestamp: latestTimestamp,
		Plants:    plants,
	}, nil
}

// getPSRTypeName converts ENTSO-E PSR type codes to readable names
func PSRTypeName(code string) string {
	types := map[string]string{
		"B01": "Biomass",
		"B02": "Fossil Brown coal/Lignite",
		"B03": "Fossil Coal-derived gas",
		"B04": "Fossil Gas",
		"B05": "Fossil Hard coal",
		"B06": "Fossil Oil",
		"B07": "Fossil Oil shale",
		"B08": "Fossil Peat",
		"B09": "Geothermal",
		"B10": "Hydro Pumped Storage",
		"B11": "Hydro Run-of-river and poundage",
		"B12": "Hydro Water Reservoir",
		"B13": "Marine",
		"B14": "Nuclear",
		"B15": "Other renewable",
		"B16": "Solar",
		"B17": "Waste",
		"B18": "Wind Offshore",
		"B19": "Wind Onshore",
		"B20": "Other",
	}

	if name, ok := types[code]; ok {
		return name
	}
	return code
}
