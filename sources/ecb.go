package sources

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"time"
)

// The European Central Bank's euro reference rates, published around 16:00
// CET on TARGET business days. Small XML files, no key.

// ECBDailyRatesURL is the newest publication day.
const ECBDailyRatesURL = "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-daily.xml"

// ECBHistoryURL is every reference rate since 1999 in the daily file's format,
// one block per publication day.
const ECBHistoryURL = "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-hist.xml"

// FXRates is one day's euro reference rates for every currency the ECB
// publishes.
type FXRates struct {
	Date string `json:"date"` // YYYY-MM-DD, the ECB publication day; empty for the fallback
	// Source is "ecb", or "fallback" when no rate has been stored yet.
	Source string `json:"source"`
	Base   string `json:"base"`
	// Rates is units of each currency per euro.
	Rates map[string]float64 `json:"rates"`
}

// ecbEnvelope is the part of eurofxref-daily.xml we read:
// <Cube><Cube time="2026-10-05"><Cube currency="SEK" rate="10.9865"/>…</Cube></Cube>
type ecbEnvelope struct {
	Days []struct {
		Time  string `xml:"time,attr"`
		Rates []struct {
			Currency string `xml:"currency,attr"`
			Rate     string `xml:"rate,attr"`
		} `xml:"Cube"`
	} `xml:"Cube>Cube"`
}

// ParseECBRate extracts the SEK rate and its date from the ECB daily file.
func ParseECBRate(body []byte) (date string, rate float64, err error) {
	var env ecbEnvelope
	if err := xml.Unmarshal(body, &env); err != nil {
		return "", 0, fmt.Errorf("parse ECB rates: %w", err)
	}
	for _, day := range env.Days {
		if _, err := time.Parse("2006-01-02", day.Time); err != nil {
			continue
		}
		for _, r := range day.Rates {
			if r.Currency != "SEK" {
				continue
			}
			v, err := strconv.ParseFloat(r.Rate, 64)
			// A sanity band, not a forecast: outside it the file is not what we think it is.
			if err != nil || v < 5 || v > 25 {
				return "", 0, fmt.Errorf("implausible SEK rate %q", r.Rate)
			}
			return day.Time, v, nil
		}
	}
	return "", 0, fmt.Errorf("no SEK rate in ECB file")
}

// ParseECBRates extracts every currency's rate (units per euro) and the date
// from the ECB daily file.
func ParseECBRates(body []byte) (date string, rates map[string]float64, err error) {
	var env ecbEnvelope
	if err := xml.Unmarshal(body, &env); err != nil {
		return "", nil, fmt.Errorf("parse ECB rates: %w", err)
	}
	for _, day := range env.Days {
		if _, err := time.Parse("2006-01-02", day.Time); err != nil {
			continue
		}
		rates = make(map[string]float64, len(day.Rates))
		for _, r := range day.Rates {
			v, err := strconv.ParseFloat(r.Rate, 64)
			if err != nil || v <= 0 || len(r.Currency) != 3 {
				continue
			}
			rates[r.Currency] = v
		}
		if len(rates) > 0 {
			return day.Time, rates, nil
		}
	}
	return "", nil, fmt.Errorf("no rates in ECB file")
}

// ParseECBHistory extracts every publication day of an ECB rates file.
func ParseECBHistory(body []byte) ([]FXRates, error) {
	var env ecbEnvelope
	if err := xml.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("parse ECB rates: %w", err)
	}
	var out []FXRates
	for _, day := range env.Days {
		if _, err := time.Parse("2006-01-02", day.Time); err != nil {
			continue
		}
		rates := make(map[string]float64, len(day.Rates))
		for _, r := range day.Rates {
			if v, err := strconv.ParseFloat(r.Rate, 64); err == nil && v > 0 && len(r.Currency) == 3 {
				rates[r.Currency] = v
			}
		}
		if rates["SEK"] > 0 {
			out = append(out, FXRates{Date: day.Time, Source: "ecb", Base: "EUR", Rates: rates})
		}
	}
	return out, nil
}
