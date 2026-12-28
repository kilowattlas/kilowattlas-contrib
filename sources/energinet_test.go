package sources

import (
	"testing"
	"time"
)

func TestParseEnerginet(t *testing.T) {
	body := []byte(`{"records":[
		{"Minutes5UTC":"2026-12-21T18:25:00","PriceArea":"DK1","OffshoreWindPower":1527.12,"OnshoreWindPower":645.65,
		 "SolarPower":6.33,"ProductionGe100MW":548.66,"ProductionLt100MW":375.38},
		{"Minutes5UTC":"2026-12-21T18:25:00","PriceArea":"DK2","OffshoreWindPower":null,"OnshoreWindPower":22.42,
		 "SolarPower":0,"ProductionGe100MW":476.33,"ProductionLt100MW":315.81},
		{"Minutes5UTC":"2026-12-21T18:25:00","PriceArea":"SE4","OnshoreWindPower":1}
	]}`)
	points, err := ParseEnerginet(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 9 { // 5 for DK1, 4 for DK2 (offshore null left out), none for SE4
		t.Fatalf("got %d points", len(points))
	}
	want := time.Date(2026, 12, 21, 18, 25, 0, 0, time.UTC)
	found := false
	for _, p := range points {
		if !p.Start.Equal(want) {
			t.Errorf("start %v", p.Start)
		}
		if p.Zone == "DK2" && p.Kind == "wind_offshore" {
			t.Error("a null value must be left out")
		}
		if p.Zone == "DK1" && p.Kind == "wind_offshore" && p.MW == 1527.12 {
			found = true
		}
	}
	if !found {
		t.Error("DK1 offshore wind missing")
	}
}
