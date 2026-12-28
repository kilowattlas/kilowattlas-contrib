package sources

import (
	"testing"
	"time"
)

// Rows of a real answer (2026-12-28), cut down to four municipalities: two
// months, the row "1" that is no municipality, and one without a figure.
func TestParseEnerginetCapacity(t *testing.T) {
	body := []byte(`{"total":8,"sort":"Month DESC","dataset":"CapacityPerMunicipality","records":[
		{"Month":"2026-11-01T00:00:00","MunicipalityNo":"1","SolarPowerCapacity":3.62692,"NumberSolarPanels":470},
		{"Month":"2026-11-01T00:00:00","MunicipalityNo":"101","SolarPowerCapacity":36.25022,"NumberSolarPanels":2131},
		{"Month":"2026-11-01T00:00:00","MunicipalityNo":"580","SolarPowerCapacity":357.96514,"NumberSolarPanels":2502},
		{"Month":"2026-11-01T00:00:00","MunicipalityNo":"360","SolarPowerCapacity":null,"NumberSolarPanels":null},
		{"Month":"2026-10-01T00:00:00","MunicipalityNo":"101","SolarPowerCapacity":36.1,"NumberSolarPanels":2120},
		{"Month":"2026-10-01T00:00:00","MunicipalityNo":"580","SolarPowerCapacity":357.9,"NumberSolarPanels":2499}
	]}`)
	got, err := ParseEnerginetCapacity(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 { // the newest month's 101 and 580
		t.Fatalf("got %d rows: %+v", len(got), got)
	}
	want := MunicipalCapacity{Country: "DK", Municipality: "580", Kind: "solar", MW: 357.96514, Units: 2502,
		AsOf: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}
	found := false
	for _, c := range got {
		if c == want {
			found = true
		}
		if c.Municipality == "1" || c.Municipality == "360" {
			t.Errorf("%s must be left out", c.Municipality)
		}
	}
	if !found {
		t.Errorf("Aabenraa (580) missing or wrong: %+v", got)
	}
}

// An older month first in the answer must not win over the newest.
func TestParseEnerginetCapacityTakesTheNewestMonthInAnyOrder(t *testing.T) {
	body := []byte(`{"records":[
		{"Month":"2026-10-01T00:00:00","MunicipalityNo":"101","SolarPowerCapacity":36.1,"NumberSolarPanels":2120},
		{"Month":"2026-11-01T00:00:00","MunicipalityNo":"101","SolarPowerCapacity":36.25022,"NumberSolarPanels":2131}
	]}`)
	got, err := ParseEnerginetCapacity(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].MW != 36.25022 {
		t.Fatalf("got %+v", got)
	}
}
