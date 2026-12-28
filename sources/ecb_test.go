package sources

import "testing"

// The ECB daily file, shortened to three currencies.
const ecbSample = `<?xml version="1.0" encoding="UTF-8"?>
<gesmes:Envelope xmlns:gesmes="http://www.gesmes.org/xml/2002-08-01" xmlns="http://www.ecb.int/vocabulary/2002-08-01/eurofxref">
	<gesmes:subject>Reference rates</gesmes:subject>
	<gesmes:Sender><gesmes:name>European Central Bank</gesmes:name></gesmes:Sender>
	<Cube>
		<Cube time='2026-10-05'>
			<Cube currency='USD' rate='1.1712'/>
			<Cube currency='SEK' rate='10.9865'/>
			<Cube currency='NOK' rate='11.6440'/>
		</Cube>
	</Cube>
</gesmes:Envelope>`

func TestParseECBRate(t *testing.T) {
	date, rate, err := ParseECBRate([]byte(ecbSample))
	if err != nil {
		t.Fatalf("ParseECBRate: %v", err)
	}
	if date != "2026-10-05" || rate != 10.9865 {
		t.Errorf("got %s %v, want 2026-10-05 10.9865", date, rate)
	}
}

func TestParseECBRateRejectsBadInput(t *testing.T) {
	cases := map[string]string{
		"not xml":         "<html>maintenance</html",
		"no SEK":          `<Envelope><Cube><Cube time='2026-10-05'><Cube currency='USD' rate='1.17'/></Cube></Cube></Envelope>`,
		"implausible":     `<Envelope><Cube><Cube time='2026-10-05'><Cube currency='SEK' rate='1109.8'/></Cube></Cube></Envelope>`,
		"not a number":    `<Envelope><Cube><Cube time='2026-10-05'><Cube currency='SEK' rate='n/a'/></Cube></Cube></Envelope>`,
		"no publish date": `<Envelope><Cube><Cube><Cube currency='SEK' rate='10.98'/></Cube></Cube></Envelope>`,
	}
	for name, body := range cases {
		if _, _, err := ParseECBRate([]byte(body)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestParseECBRatesReadsEveryCurrency(t *testing.T) {
	body := []byte(`<gesmes:Envelope xmlns:gesmes="http://www.gesmes.org/xml/2002-08-01" xmlns="http://www.ecb.int/vocabulary/2002-08-01/eurofxref">
  <Cube><Cube time="2026-11-13">
    <Cube currency="USD" rate="1.0850"/>
    <Cube currency="SEK" rate="11.0600"/>
    <Cube currency="NOK" rate="11.7400"/>
  </Cube></Cube>
</gesmes:Envelope>`)
	date, rates, err := ParseECBRates(body)
	if err != nil {
		t.Fatal(err)
	}
	if date != "2026-11-13" || len(rates) != 3 || rates["USD"] != 1.085 || rates["SEK"] != 11.06 || rates["NOK"] != 11.74 {
		t.Fatalf("date %q, rates %v", date, rates)
	}
}

func TestParseECBHistoryReadsEveryDay(t *testing.T) {
	body := []byte(`<gesmes:Envelope xmlns:gesmes="http://www.gesmes.org/xml/2002-08-01" xmlns="http://www.ecb.int/vocabulary/2002-08-01/eurofxref">
  <Cube>
    <Cube time="2026-11-13"><Cube currency="USD" rate="1.0850"/><Cube currency="SEK" rate="11.0600"/></Cube>
    <Cube time="2026-11-12"><Cube currency="USD" rate="1.0800"/><Cube currency="SEK" rate="11.1000"/></Cube>
  </Cube>
</gesmes:Envelope>`)
	days, err := ParseECBHistory(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 2 || days[0].Date != "2026-11-13" || days[1].Rates["SEK"] != 11.1 || days[1].Rates["USD"] != 1.08 {
		t.Fatalf("days = %+v", days)
	}
}
