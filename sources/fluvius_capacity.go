package sources

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Flanders' installed solar capacity per municipality, from Fluvius, the
// operator of every distribution grid in the Flemish Region (open data
// portal, dataset "Lokale productie-installaties per gemeente"; licence
// "Open data license - FLUVIUS": free re-use, also commercial, with the name
// Fluvius and the date of the last update as credit). Monthly: the
// installations in service at the end of the month.
//
// The capacity is the installations' kVA, that is, of the inverters; 1 kVA
// is counted as 1 kW. Installations on the transmission grid (a few large
// plants) are not in it.
//
// Belgium's other two regions have no such source: this is the Flemish
// Region's 285 municipalities only. The dataset names a municipality and
// gives no code, so the file has the Flemish municipalities' NIS codes by
// name (flemishNIS, the list of 2025). A name not in the list is left out:
// the dataset has a few installations in a Walloon border municipality.
//
// The API (Opendatasoft Explore v2.1) needs no key.

const fluviusCapacityURL = "https://opendata.fluvius.be/api/explore/v2.1/catalog/datasets/1_33-lp-open-data-fluvius/exports/json"

// FluviusCapacityClient asks the dataset.
type FluviusCapacityClient struct {
	baseURL string
	client  *http.Client
}

// NewFluviusCapacityClient creates the client.
func NewFluviusCapacityClient() *FluviusCapacityClient {
	return &FluviusCapacityClient{baseURL: fluviusCapacityURL, client: &http.Client{Timeout: 60 * time.Second}}
}

// Fetch asks for every municipality's solar installations.
func (s *FluviusCapacityClient) Fetch() ([]MunicipalCapacity, error) {
	q := url.Values{}
	q.Set("where", `technologie="ZONNE-ENERGIE"`)
	resp, err := s.client.Get(s.baseURL + "?" + q.Encode())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// The whole answer is under 100 kB.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body[:min(len(body), 200)])))
	}
	return ParseFluviusCapacity(body)
}

// ParseFluviusCapacity reads the rows into the municipalities' figures, of
// the newest month in the answer. A municipality served by two grid
// operators has two rows, which are summed. Rows of another technology, of
// no municipality or of a name that is no Flemish municipality are left out.
func ParseFluviusCapacity(body []byte) ([]MunicipalCapacity, error) {
	var rows []struct {
		Month        string   `json:"peildatum"`
		Municipality *string  `json:"hoofdgemeente"`
		Technology   string   `json:"technologie"`
		Units        *float64 `json:"aantalinstallaties"`
		KVA          *float64 `json:"geinstalleerdvermogen_kva"`
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, err
	}
	newest := ""
	for _, r := range rows {
		if r.Month > newest {
			newest = r.Month
		}
	}
	if newest == "" {
		return nil, nil
	}
	month, err := time.Parse("2006-01", newest)
	if err != nil {
		return nil, fmt.Errorf("peildatum %q is no month", newest)
	}
	// The last day of the month: the day before the next one starts.
	asOf := month.AddDate(0, 1, -1)
	sums := map[string]*MunicipalCapacity{}
	for _, r := range rows {
		if r.Month != newest || r.Technology != "ZONNE-ENERGIE" || r.Municipality == nil || r.KVA == nil || *r.KVA < 0 {
			continue
		}
		code, ok := flemishNIS[strings.ToUpper(strings.TrimSpace(*r.Municipality))]
		if !ok {
			continue
		}
		c := sums[code]
		if c == nil {
			c = &MunicipalCapacity{Country: "BE", Municipality: code, Kind: "solar", AsOf: asOf}
			sums[code] = c
		}
		c.MW += *r.KVA / 1000
		if r.Units != nil {
			c.Units += int(*r.Units)
		}
	}
	out := make([]MunicipalCapacity, 0, len(sums))
	for _, c := range sums {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Municipality < out[j].Municipality })
	return out, nil
}

// flemishNIS is the NIS code (Statbel's, five digits, the `ref:INS` of the
// boundary in OpenStreetMap) of every municipality of the Flemish Region,
// by its Dutch name in capitals without accents, as Fluvius writes it. The
// municipalities as they are since the mergers of 1 January 2025.
var flemishNIS = map[string]string{
	"AALST":                        "41002",
	"AALTER":                       "44084",
	"AARSCHOT":                     "24001",
	"AARTSELAAR":                   "11001",
	"AFFLIGEM":                     "23105",
	"ALKEN":                        "73001",
	"ALVERINGEM":                   "38002",
	"ANTWERPEN":                    "11002",
	"ANZEGEM":                      "34002",
	"ARDOOIE":                      "37020",
	"ARENDONK":                     "13001",
	"AS":                           "71002",
	"ASSE":                         "23002",
	"ASSENEDE":                     "43002",
	"AVELGEM":                      "34003",
	"BAARLE-HERTOG":                "13002",
	"BALEN":                        "13003",
	"BEERNEM":                      "31003",
	"BEERSE":                       "13004",
	"BEERSEL":                      "23003",
	"BEGIJNENDIJK":                 "24007",
	"BEKKEVOORT":                   "24008",
	"BERINGEN":                     "71004",
	"BERLAAR":                      "12002",
	"BERLARE":                      "42003",
	"BERTEM":                       "24009",
	"BEVER":                        "23009",
	"BEVEREN-KRUIBEKE-ZWIJNDRECHT": "46030",
	"BIERBEEK":                     "24011",
	"BILZEN-HOESELT":               "73110",
	"BLANKENBERGE":                 "31004",
	"BOCHOLT":                      "72003",
	"BOECHOUT":                     "11004",
	"BONHEIDEN":                    "12005",
	"BOOM":                         "11005",
	"BOORTMEERBEEK":                "24014",
	"BORNEM":                       "12007",
	"BOUTERSEM":                    "24016",
	"BRAKEL":                       "45059",
	"BRASSCHAAT":                   "11008",
	"BRECHT":                       "11009",
	"BREDENE":                      "35002",
	"BREE":                         "72004",
	"BRUGGE":                       "31005",
	"BUGGENHOUT":                   "42004",
	"DAMME":                        "31006",
	"DE HAAN":                      "35029",
	"DE PANNE":                     "38008",
	"DEERLIJK":                     "34009",
	"DEINZE":                       "44083",
	"DENDERLEEUW":                  "41011",
	"DENDERMONDE":                  "42006",
	"DENTERGEM":                    "37002",
	"DESSEL":                       "13006",
	"DESTELBERGEN":                 "44013",
	"DIEPENBEEK":                   "71011",
	"DIEST":                        "24020",
	"DIKSMUIDE":                    "32003",
	"DILBEEK":                      "23016",
	"DILSEN-STOKKEM":               "72041",
	"DROGENBOS":                    "23098",
	"DUFFEL":                       "12009",
	"EDEGEM":                       "11013",
	"EEKLO":                        "43005",
	"ERPE-MERE":                    "41082",
	"ESSEN":                        "11016",
	"EVERGEM":                      "44019",
	"GAVERE":                       "44020",
	"GEEL":                         "13008",
	"GEETBETS":                     "24028",
	"GENK":                         "71016",
	"GENT":                         "44021",
	"GERAARDSBERGEN":               "41018",
	"GINGELOM":                     "71017",
	"GISTEL":                       "35005",
	"GLABBEEK":                     "24137",
	"GRIMBERGEN":                   "23025",
	"GROBBENDONK":                  "13010",
	"HAACHT":                       "24033",
	"HAALTERT":                     "41024",
	"HALEN":                        "71020",
	"HALLE":                        "23027",
	"HAMME":                        "42008",
	"HAMONT-ACHEL":                 "72037",
	"HARELBEKE":                    "34013",
	"HASSELT":                      "71072",
	"HECHTEL-EKSEL":                "72038",
	"HEERS":                        "73022",
	"HEIST-OP-DEN-BERG":            "12014",
	"HEMIKSEM":                     "11018",
	"HERENT":                       "24038",
	"HERENTALS":                    "13011",
	"HERENTHOUT":                   "13012",
	"HERK-DE-STAD":                 "71024",
	"HERSELT":                      "13013",
	"HERSTAPPE":                    "73028",
	"HERZELE":                      "41027",
	"HEUSDEN-ZOLDER":               "71070",
	"HEUVELLAND":                   "33039",
	"HOEGAARDEN":                   "24041",
	"HOEILAART":                    "23033",
	"HOLSBEEK":                     "24043",
	"HOOGLEDE":                     "36006",
	"HOOGSTRATEN":                  "13014",
	"HOREBEKE":                     "45062",
	"HOUTHALEN-HELCHTEREN":         "72039",
	"HOUTHULST":                    "32006",
	"HOVE":                         "11021",
	"HULDENBERG":                   "24045",
	"HULSHOUT":                     "13016",
	"ICHTEGEM":                     "35006",
	"IEPER":                        "33011",
	"INGELMUNSTER":                 "36007",
	"IZEGEM":                       "36008",
	"JABBEKE":                      "31012",
	"KALMTHOUT":                    "11022",
	"KAMPENHOUT":                   "23038",
	"KAPELLE-OP-DEN-BOS":           "23039",
	"KAPELLEN":                     "11023",
	"KAPRIJKE":                     "43007",
	"KASTERLEE":                    "13017",
	"KEERBERGEN":                   "24048",
	"KINROOI":                      "72018",
	"KLUISBERGEN":                  "45060",
	"KNOKKE-HEIST":                 "31043",
	"KOEKELARE":                    "32010",
	"KOKSIJDE":                     "38014",
	"KONTICH":                      "11024",
	"KORTEMARK":                    "32011",
	"KORTENAKEN":                   "24054",
	"KORTENBERG":                   "24055",
	"KORTRIJK":                     "34022",
	"KRAAINEM":                     "23099",
	"KRUISEM":                      "45068",
	"KUURNE":                       "34023",
	"LAAKDAL":                      "13053",
	"LAARNE":                       "42010",
	"LANAKEN":                      "73042",
	"LANDEN":                       "24059",
	"LANGEMARK-POELKAPELLE":        "33040",
	"LEBBEKE":                      "42011",
	"LEDE":                         "41034",
	"LEDEGEM":                      "36010",
	"LENDELEDE":                    "34025",
	"LENNIK":                       "23104",
	"LEOPOLDSBURG":                 "71034",
	"LEUVEN":                       "24062",
	"LICHTERVELDE":                 "36011",
	"LIEDEKERKE":                   "23044",
	"LIER":                         "12021",
	"LIERDE":                       "45063",
	"LIEVEGEM":                     "44085",
	"LILLE":                        "13019",
	"LINKEBEEK":                    "23100",
	"LINT":                         "11025",
	"LINTER":                       "24133",
	"LO-RENINGE":                   "32030",
	"LOCHRISTI":                    "44087",
	"LOKEREN":                      "46029",
	"LOMMEL":                       "72020",
	"LONDERZEEL":                   "23045",
	"LUBBEEK":                      "24066",
	"LUMMEN":                       "71037",
	"MAARKEDAL":                    "45064",
	"MAASEIK":                      "72021",
	"MAASMECHELEN":                 "73107",
	"MACHELEN":                     "23047",
	"MALDEGEM":                     "43010",
	"MALLE":                        "11057",
	"MECHELEN":                     "12025",
	"MEERHOUT":                     "13021",
	"MEISE":                        "23050",
	"MENEN":                        "34027",
	"MERCHTEM":                     "23052",
	"MERELBEKE-MELLE":              "44088",
	"MERKSPLAS":                    "13023",
	"MESEN":                        "33016",
	"MIDDELKERKE":                  "35011",
	"MOL":                          "13025",
	"MOORSLEDE":                    "36012",
	"MORTSEL":                      "11029",
	"NAZARETH-DE PINTE":            "44086",
	"NIEL":                         "11030",
	"NIEUWERKERKEN":                "71045",
	"NIEUWPOORT":                   "38016",
	"NIJLEN":                       "12026",
	"NINOVE":                       "41048",
	"OLEN":                         "13029",
	"OOSTENDE":                     "35013",
	"OOSTERZELE":                   "44052",
	"OOSTKAMP":                     "31022",
	"OOSTROZEBEKE":                 "37010",
	"OPWIJK":                       "23060",
	"OUD-HEVERLEE":                 "24086",
	"OUD-TURNHOUT":                 "13031",
	"OUDENAARDE":                   "45035",
	"OUDENBURG":                    "35014",
	"OUDSBERGEN":                   "72042",
	"OVERIJSE":                     "23062",
	"PAJOTTEGEM":                   "23106",
	"PEER":                         "72030",
	"PELT":                         "72043",
	"PEPINGEN":                     "23064",
	"PITTEM":                       "37011",
	"POPERINGE":                    "33021",
	"PUTTE":                        "12029",
	"PUURS-SINT-AMANDS":            "12041",
	"RANST":                        "11035",
	"RAVELS":                       "13035",
	"RETIE":                        "13036",
	"RIEMST":                       "73066",
	"RIJKEVORSEL":                  "13037",
	"ROESELARE":                    "36015",
	"RONSE":                        "45041",
	"ROOSDAAL":                     "23097",
	"ROTSELAAR":                    "24094",
	"RUMST":                        "11037",
	"SCHELLE":                      "11038",
	"SCHERPENHEUVEL-ZICHEM":        "24134",
	"SCHILDE":                      "11039",
	"SCHOTEN":                      "11040",
	"SINT-GENESIUS-RODE":           "23101",
	"SINT-GILLIS-WAAS":             "46020",
	"SINT-KATELIJNE-WAVER":         "12035",
	"SINT-LAUREINS":                "43014",
	"SINT-LIEVENS-HOUTEM":          "41063",
	"SINT-MARTENS-LATEM":           "44064",
	"SINT-NIKLAAS":                 "46021",
	"SINT-PIETERS-LEEUW":           "23077",
	"SINT-TRUIDEN":                 "71053",
	"SPIERE-HELKIJN":               "34043",
	"STABROEK":                     "11044",
	"STADEN":                       "36019",
	"STEENOKKERZEEL":               "23081",
	"STEKENE":                      "46024",
	"TEMSE":                        "46025",
	"TERNAT":                       "23086",
	"TERVUREN":                     "24104",
	"TESSENDERLO-HAM":              "71071",
	"TIELT":                        "37022",
	"TIELT-WINGE":                  "24135",
	"TIENEN":                       "24107",
	"TONGEREN-BORGLOON":            "73111",
	"TORHOUT":                      "31033",
	"TREMELO":                      "24109",
	"TURNHOUT":                     "13040",
	"VEURNE":                       "38025",
	"VILVOORDE":                    "23088",
	"VLETEREN":                     "33041",
	"VOEREN":                       "73109",
	"VORSELAAR":                    "13044",
	"VOSSELAAR":                    "13046",
	"WAASMUNSTER":                  "42023",
	"WAREGEM":                      "34040",
	"WELLEN":                       "73098",
	"WEMMEL":                       "23102",
	"WERVIK":                       "33029",
	"WESTERLO":                     "13049",
	"WETTEREN":                     "42025",
	"WEVELGEM":                     "34041",
	"WEZEMBEEK-OPPEM":              "23103",
	"WICHELEN":                     "42026",
	"WIELSBEKE":                    "37017",
	"WIJNEGEM":                     "11050",
	"WILLEBROEK":                   "12040",
	"WINGENE":                      "37021",
	"WOMMELGEM":                    "11052",
	"WORTEGEM-PETEGEM":             "45061",
	"WUUSTWEZEL":                   "11053",
	"ZANDHOVEN":                    "11054",
	"ZAVENTEM":                     "23094",
	"ZEDELGEM":                     "31040",
	"ZELE":                         "42028",
	"ZELZATE":                      "43018",
	"ZEMST":                        "23096",
	"ZOERSEL":                      "11055",
	"ZONHOVEN":                     "71066",
	"ZONNEBEKE":                    "33037",
	"ZOTTEGEM":                     "41081",
	"ZOUTLEEUW":                    "24130",
	"ZUIENKERKE":                   "31042",
	"ZULTE":                        "44081",
	"ZUTENDAAL":                    "71067",
	"ZWALM":                        "45065",
	"ZWEVEGEM":                     "34042",
}
