package sources

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	openMeteoBaseURL = "https://api.open-meteo.com/v1"
)

// http.Get has no timeout; a hung upstream would stall the prefetch loop.
var openMeteoHTTP = &http.Client{Timeout: 30 * time.Second}

// OpenMeteoService handles Open-Meteo API interactions
type OpenMeteoService struct {
	baseURL string
}

// NewOpenMeteoService creates a new Open-Meteo service
func NewOpenMeteoService() *OpenMeteoService {
	return &OpenMeteoService{
		baseURL: openMeteoBaseURL,
	}
}

// WindForecastResponse represents the Open-Meteo API response
type WindForecastResponse struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Timezone  string  `json:"timezone"`
	Hourly    struct {
		Time              []string  `json:"time"`
		WindSpeed80m      []float64 `json:"wind_speed_80m"`
		WindSpeed10m      []float64 `json:"wind_speed_10m"`
		WindSpeed120m     []float64 `json:"wind_speed_120m"`
		WindUComponent80m []float64 `json:"wind_u_component_80m"`
		WindVComponent80m []float64 `json:"wind_v_component_80m"`
		WindDirection80m  []float64 `json:"wind_direction_80m"`
	} `json:"hourly"`
}

// WindDataPoint represents a single wind measurement at a specific time
type WindDataPoint struct {
	Timestamp         time.Time `json:"timestamp"`
	WindSpeed80m      float64   `json:"wind_speed_80m"`       // m/s at 80m height (typical turbine hub)
	WindSpeed10m      float64   `json:"wind_speed_10m"`       // m/s at 10m height (standard measurement)
	WindSpeed120m     float64   `json:"wind_speed_120m"`      // m/s at 120m height (large turbines)
	WindUComponent80m float64   `json:"wind_u_component_80m"` // m/s eastward component at 80m
	WindVComponent80m float64   `json:"wind_v_component_80m"` // m/s northward component at 80m
	WindDirection80m  float64   `json:"wind_direction_80m"`   // degrees (0-360)
}

// GetWindForecast fetches wind forecast for a specific location
func (s *OpenMeteoService) GetWindForecast(lat, lon float64) ([]WindDataPoint, error) {
	url := fmt.Sprintf("%s/forecast?latitude=%.4f&longitude=%.4f&hourly=wind_speed_10m,wind_speed_80m,wind_speed_120m,wind_u_component_80m,wind_v_component_80m,wind_direction_80m&forecast_days=7",
		s.baseURL, lat, lon)

	fmt.Printf("[Open-Meteo] Fetching wind forecast for lat=%.4f, lon=%.4f\n", lat, lon)
	fmt.Printf("[Open-Meteo] URL: %s\n", url)

	resp, err := openMeteoHTTP.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch wind forecast: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API error (status %d): %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var forecast WindForecastResponse
	if err := json.Unmarshal(body, &forecast); err != nil {
		return nil, fmt.Errorf("failed to parse JSON: %w", err)
	}

	fmt.Printf("[Open-Meteo] Parsed forecast with %d hourly data points\n", len(forecast.Hourly.Time))

	// Convert to WindDataPoint array
	dataPoints := make([]WindDataPoint, 0, len(forecast.Hourly.Time))
	for i := range forecast.Hourly.Time {
		timestamp, err := time.Parse("2006-01-02T15:04", forecast.Hourly.Time[i])
		if err != nil {
			fmt.Printf("[Open-Meteo] Warning: failed to parse timestamp %s: %v\n", forecast.Hourly.Time[i], err)
			continue
		}

		dataPoints = append(dataPoints, WindDataPoint{
			Timestamp:         timestamp,
			WindSpeed80m:      forecast.Hourly.WindSpeed80m[i],
			WindSpeed10m:      forecast.Hourly.WindSpeed10m[i],
			WindSpeed120m:     forecast.Hourly.WindSpeed120m[i],
			WindUComponent80m: forecast.Hourly.WindUComponent80m[i],
			WindVComponent80m: forecast.Hourly.WindVComponent80m[i],
			WindDirection80m:  forecast.Hourly.WindDirection80m[i],
		})
	}

	return dataPoints, nil
}

// GetWindForecastGrid fetches wind forecast for a grid of points covering Sweden
func (s *OpenMeteoService) GetWindForecastGrid(bounds struct{ North, South, West, East float64 }, gridSize int) (map[string][]WindDataPoint, error) {
	// Calculate grid spacing
	latStep := (bounds.North - bounds.South) / float64(gridSize-1)
	lonStep := (bounds.East - bounds.West) / float64(gridSize-1)

	fmt.Printf("[Open-Meteo] Fetching wind grid: %dx%d points\n", gridSize, gridSize)

	results := make(map[string][]WindDataPoint)

	for i := 0; i < gridSize; i++ {
		for j := 0; j < gridSize; j++ {
			lat := bounds.South + float64(i)*latStep
			lon := bounds.West + float64(j)*lonStep

			data, err := s.GetWindForecast(lat, lon)
			if err != nil {
				fmt.Printf("[Open-Meteo] Warning: failed to fetch data for lat=%.4f, lon=%.4f: %v\n", lat, lon, err)
				continue
			}

			key := fmt.Sprintf("%.4f,%.4f", lat, lon)
			results[key] = data

			// Rate limiting: be nice to the free API
			time.Sleep(100 * time.Millisecond)
		}
	}

	fmt.Printf("[Open-Meteo] Successfully fetched wind data for %d grid points\n", len(results))
	return results, nil
}
