package sources

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"time"
	"unicode/utf16"
)

// Units of a real export (2026-12-29), cut down to some of their fields: two
// in Münster in operation, one in Schwäbisch Gmünd, one in Münster shut down
// for good (38), one planned (31), one without a municipality key.
const mastrUnits = `<?xml version='1.0' encoding='UTF-16'?><EinheitenSolar>` +
	`<EinheitSolar><EinheitMastrNummer>SEE984033548619</EinheitMastrNummer><Land>84</Land><Bundesland>1409</Bundesland><Landkreis>Münster</Landkreis><Gemeinde>Münster</Gemeinde><Gemeindeschluessel>05515000</Gemeindeschluessel><Postleitzahl>48147</Postleitzahl><Inbetriebnahmedatum>2007-07-20</Inbetriebnahmedatum><EinheitSystemstatus>472</EinheitSystemstatus><EinheitBetriebsstatus>35</EinheitBetriebsstatus><NameStromerzeugungseinheit>Photovoltaikanlage ERWin4</NameStromerzeugungseinheit><Energietraeger>2495</Energietraeger><Bruttoleistung>3.960</Bruttoleistung><Nettonennleistung>3.960</Nettonennleistung><ZugeordneteWirkleistungWechselrichter>4.000</ZugeordneteWirkleistungWechselrichter></EinheitSolar>` +
	`<EinheitSolar><EinheitMastrNummer>SEE901901460125</EinheitMastrNummer><Land>84</Land><Landkreis>Ostalbkreis</Landkreis><Gemeinde>Schwäbisch Gmünd</Gemeinde><Gemeindeschluessel>08136065</Gemeindeschluessel><EinheitBetriebsstatus>35</EinheitBetriebsstatus><Bruttoleistung>7.410</Bruttoleistung><Nettonennleistung>7.410</Nettonennleistung></EinheitSolar>` +
	`<EinheitSolar><EinheitMastrNummer>SEE900000000001</EinheitMastrNummer><Gemeinde>Münster</Gemeinde><Gemeindeschluessel>05515000</Gemeindeschluessel><EinheitBetriebsstatus>35</EinheitBetriebsstatus><Bruttoleistung>12.000</Bruttoleistung><Nettonennleistung>10.000</Nettonennleistung></EinheitSolar>` +
	`<EinheitSolar><EinheitMastrNummer>SEE900000000002</EinheitMastrNummer><Gemeindeschluessel>05515000</Gemeindeschluessel><EinheitBetriebsstatus>38</EinheitBetriebsstatus><Bruttoleistung>5.000</Bruttoleistung><Nettonennleistung>5.000</Nettonennleistung></EinheitSolar>` +
	`<EinheitSolar><EinheitMastrNummer>SEE900000000003</EinheitMastrNummer><Gemeindeschluessel>08136065</Gemeindeschluessel><EinheitBetriebsstatus>31</EinheitBetriebsstatus><Bruttoleistung>900.000</Bruttoleistung><Nettonennleistung>750.000</Nettonennleistung></EinheitSolar>` +
	`<EinheitSolar><EinheitMastrNummer>SEE900000000004</EinheitMastrNummer><EinheitBetriebsstatus>35</EinheitBetriebsstatus><Bruttoleistung>2.000</Bruttoleistung><Nettonennleistung>2.000</Nettonennleistung></EinheitSolar>` +
	`</EinheitenSolar>`

// asUTF16 writes text as the export does: UTF-16, little-endian, with a byte order mark.
func asUTF16(text string) []byte {
	out := []byte{0xFF, 0xFE}
	for _, u := range utf16.Encode([]rune(text)) {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

func checkMaStRSums(t *testing.T, sums map[string]*MaStRSum) {
	t.Helper()
	if len(sums) != 2 {
		t.Fatalf("got %d municipalities, want 2: %+v", len(sums), sums)
	}
	if m := sums["05515000"]; m == nil || m.Units != 2 || m.KW < 13.959 || m.KW > 13.961 {
		t.Errorf("Münster: %+v", m)
	}
	if m := sums["08136065"]; m == nil || m.Units != 1 || m.KW != 7.41 {
		t.Errorf("Schwäbisch Gmünd: %+v", m)
	}
}

func TestSumMaStRSolarUnits(t *testing.T) {
	sums := map[string]*MaStRSum{}
	if err := SumMaStRSolarUnits(bytes.NewReader(asUTF16(mastrUnits)), sums); err != nil {
		t.Fatal(err)
	}
	checkMaStRSums(t, sums)

	// The same when the bytes come one at a time: a character is two of them.
	sums = map[string]*MaStRSum{}
	if err := SumMaStRSolarUnits(iotest.OneByteReader(bytes.NewReader(asUTF16(mastrUnits))), sums); err != nil {
		t.Fatal(err)
	}
	checkMaStRSums(t, sums)

	if err := SumMaStRSolarUnits(strings.NewReader("<html>not the export</html>"), map[string]*MaStRSum{}); err == nil {
		t.Error("a file without units must be an error")
	}
}

func TestMaStRCapacity(t *testing.T) {
	day := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	got := MaStRCapacity(map[string]*MaStRSum{"08136065": {KW: 7.41, Units: 1}, "05515000": {KW: 13960, Units: 2}}, day)
	want := []MunicipalCapacity{
		{Country: "DE", Municipality: "05515000", Kind: "solar", MW: 13.96, Units: 2, AsOf: day},
		{Country: "DE", Municipality: "08136065", Kind: "solar", MW: 0.00741, Units: 1, AsOf: day},
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// Part of the real download page (2026-12-29): the day's export first, then quarterly ones.
const mastrPage = `<a href="https://download.marktstammdatenregister.de/Gesamtdatenexport_20261229_26.2.zip">Download Daten</a>
<a href="https://download.marktstammdatenregister.de/Stichtag/Dokumentation%20MaStR%20Gesamtdatenexport%2001-10-2026.zip">Beschreibung</a>
<a href="https://download.marktstammdatenregister.de/Stichtag/Gesamtdatenexport_20240101_23.1.zip">Download Daten</a>`

func TestParseMaStRExportLink(t *testing.T) {
	link, asOf, err := ParseMaStRExportLink([]byte(mastrPage))
	if err != nil {
		t.Fatal(err)
	}
	if link != "https://download.marktstammdatenregister.de/Gesamtdatenexport_20261229_26.2.zip" {
		t.Errorf("link = %s", link)
	}
	if !asOf.Equal(time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("as of %s", asOf)
	}
	if _, _, err := ParseMaStRExportLink([]byte(`<a href="https://download.marktstammdatenregister.de/Stichtag/Gesamtdatenexport_20240101_23.1.zip">`)); err == nil {
		t.Error("a page with quarterly exports only must be an error")
	}
}

// An archive like the export's, read by range: the solar files are summed,
// the others not opened, and a range that fails is asked for again.
func TestRangeReaderReadsTheSolarFilesOfAnArchive(t *testing.T) {
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	for name, text := range map[string]string{
		"EinheitenSolar_1.xml": mastrUnits,
		"EinheitenSolar_2.xml": mastrUnits,
		"EinheitenWind.xml":    strings.ReplaceAll(mastrUnits, "Solar", "Wind"),
	} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(asUTF16(text))
	}
	w.Close()

	ranges, failed := 0, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			ranges++
			if !failed {
				failed = true
				http.Error(w, "busy", http.StatusServiceUnavailable)
				return
			}
		}
		http.ServeContent(w, r, "export.zip", time.Time{}, bytes.NewReader(archive.Bytes()))
	}))
	defer srv.Close()

	r := &rangeReader{url: srv.URL, client: srv.Client(), tries: 3}
	if err := r.stat(); err != nil {
		t.Fatal(err)
	}
	if r.size != int64(archive.Len()) {
		t.Fatalf("size %d, want %d", r.size, archive.Len())
	}
	dir, err := zip.NewReader(r, r.size)
	if err != nil {
		t.Fatal(err)
	}
	sums := map[string]*MaStRSum{}
	for _, f := range dir.File {
		if !strings.HasPrefix(f.Name, "EinheitenSolar_") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		if err := SumMaStRSolarUnits(rc, sums); err != nil {
			t.Fatal(err)
		}
		rc.Close()
	}
	if m := sums["05515000"]; m == nil || m.Units != 4 {
		t.Errorf("Münster in two files: %+v", m)
	}
	if ranges < 2 || ranges > 8 {
		t.Errorf("%d range requests for a small archive", ranges)
	}

	gone := &rangeReader{url: srv.URL + "/x", client: srv.Client(), tries: 1}
	srv.Config.Handler = http.NotFoundHandler()
	if err := gone.stat(); err == nil {
		t.Error("HTTP 404 must be an error")
	}
}
