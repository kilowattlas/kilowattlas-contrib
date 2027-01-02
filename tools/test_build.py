"""python -m unittest tools/test_build.py"""
import os
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import build as reg


def registry(files, home="SE", order=()):
    """A registry folder with the given country files (name -> text)."""
    root = tempfile.mkdtemp()
    os.makedirs(os.path.join(root, "countries"))
    with open(os.path.join(root, "registry.yaml"), "w", encoding="utf-8") as fh:
        fh.write(f'home: "{home}"\norder: [{", ".join(chr(34) + c + chr(34) for c in order)}]\n')
    for name, text in {"se.yaml": HOME, **files}.items():
        with open(os.path.join(root, "countries", name), "w", encoding="utf-8") as fh:
            fh.write(text)
    return root


HOME = """code: "SE"
name: Sweden
time_zone: Europe/Stockholm
view: [[11.0, 55.3], [24.2, 69.1]]
zones:
  - code: SE1
    eic: "10Y"
    sync_area: nordic
    city: Luleå
  - code: SE2
    eic: "10Y"
    sync_area: nordic
"""

FULL = """code: "{code}"
name: Country {code}
time_zone: Europe/Oslo
files: countries/{lower}/
view: [[4.6, 57.9], [31.1, 71.2]]
zones:
  - code: {code}1
    eic: "10Y"
    sync_area: nordic
unit_data:
  generation_domain: "10Y"
  outage_zones: [{code}1]
{extra}"""


def full(code, extra=""):
    return FULL.format(code=code, lower=code.lower(), extra=extra)


class SiteTest(unittest.TestCase):
    def test_the_status_page_has_every_country_and_escapes_its_text(self):
        root = registry({"de.yaml": 'code: "DE"\nname: "Ger<many"\nzones:\n  - code: DE_LU\ncontributors: [octo-cat]\n'})
        head, countries = reg.load(root)
        page = reg.render_site(countries, head["home"])
        self.assertIn("Ger&lt;many", page)
        self.assertNotIn("Ger<many", page)
        self.assertIn("countries/de.yaml", page)
        self.assertIn("https://github.com/octo-cat", page)
        self.assertIn("0 / 6", page)
        self.assertIn("2 / 6", page)

    def test_every_link_of_the_status_page_into_the_repository_is_a_file(self):
        import re
        head, countries = reg.load()
        shapes = reg.europe_map()
        page = reg.render_site(countries, head["home"], shapes)
        paths = re.findall(re.escape(reg.REPO_URL) + r"/(?:blob|edit)/main/([^\"#]+)", page)
        self.assertGreater(len(paths), len(countries))
        for path in paths:
            self.assertTrue(os.path.isfile(os.path.join(reg.REPO, path)), path)
        for code in countries:
            row = page[page.index(f'<tr id="{code.lower()}">'):]
            row = row[:row.index("</tr>")]
            self.assertIn(f"/main/countries/{code.lower()}.yaml", row)
            self.assertEqual(len(set(re.findall(r"countries/(..)\.yaml", row))), 1, code)
            self.assertIn(f'href="#{code.lower()}"', page)
            self.assertIn(code, shapes["countries"])

    def test_the_map_for_the_readme_is_well_formed_and_coloured_by_level(self):
        import xml.dom.minidom
        head, countries = reg.load()
        levels = reg.levels_of(countries, head["home"])
        picture = reg.render_status_svg(reg.europe_map(), levels)
        xml.dom.minidom.parseString(picture)
        for level in set(levels.values()):
            self.assertIn(f'fill="{reg.STATUS_COLOURS[level]}"/>', picture)

    def test_the_links_at_the_top_open_the_app_and_the_repository_in_a_new_tab(self):
        head, countries = reg.load()
        page = reg.render_site(countries, head["home"])
        top = page[page.index("<header"):page.index("</header>")]
        self.assertEqual(top.count('target="_blank" rel="noopener"'), top.count("<a "))
        self.assertIn('href="https://app.kilowattlas.com"', top)
        self.assertIn(f'href="{reg.REPO_URL}"', top)
        self.assertNotIn("prefers-color-scheme", page)

    def test_the_next_step_is_the_first_thing_missing(self):
        zone = {"code": "X", "eic": "10Y", "sync_area": "nordic"}
        none = {k: False for k, _, _ in reg.STEPS}
        self.assertIn("EIC", reg.next_step({"zones": [{"code": "X"}]}, none)[0])
        self.assertIn("real-time", reg.next_step({"zones": [zone]}, none)[0])
        self.assertIn("plant register", reg.next_step({"zones": []}, none)[0])
        self.assertIsNone(reg.next_step({"zones": [zone]}, {k: True for k in none}))


class CommittedFilesTest(unittest.TestCase):
    def test_the_coverage_table_is_what_the_registry_gives(self):
        for path, text in reg.outputs().items():
            with open(path, encoding="utf-8") as fh:
                self.assertEqual(fh.read(), text, f"{path} is stale: run tools/build.py")

    def test_norway_is_a_country_and_not_false(self):
        _, countries = reg.load()
        self.assertIn("NO", countries)
        self.assertEqual(countries["NO"]["zones"][0]["code"], "NO1")


class BuildTest(unittest.TestCase):
    def test_a_country_with_files_has_production_and_one_without_is_map_only(self):
        root = registry({"no.yaml": full("NO"), "de.yaml": 'code: "DE"\nzones:\n  - code: DE_LU\nmunicipality_level: 7\n'})
        data = reg.build(*reg.load(root))
        self.assertEqual([c["code"] for c in data["countries"]], ["NO"])
        self.assertEqual(data["map_only"], [{"code": "DE", "zones": [{"code": "DE_LU"}], "municipality_level": 7}])

    def test_the_listed_order_comes_first_and_the_rest_by_code(self):
        root = registry({n.lower() + ".yaml": full(n) for n in ("DK", "FI", "NO", "EE")}, order=("NO", "FI"))
        data = reg.build(*reg.load(root))
        self.assertEqual([c["code"] for c in data["countries"]], ["NO", "FI", "DK", "EE"])

    def test_the_registrys_own_keys_stay_out_of_the_json(self):
        extra = 'sources:\n  plants:\n    name: OSM\nplant_measurements: []\n'
        data = reg.build(*reg.load(registry({"no.yaml": full("NO", extra)})))
        self.assertNotIn("sources", data["countries"][0])
        self.assertNotIn("plant_measurements", data["countries"][0])

    def test_the_home_country_is_left_out_of_the_json_and_comes_first_for_the_frontend(self):
        head, countries = reg.load(registry({"no.yaml": full("NO"), "de.yaml": 'code: "DE"\nzones: []\n'}))
        data = reg.build(head, countries)
        self.assertEqual([c["code"] for c in data["countries"] + data["map_only"]], ["NO", "DE"])
        front = reg.build_frontend(head, countries)
        self.assertEqual(front["home"], "SE")
        self.assertEqual([c["code"] for c in front["countries"]], ["SE", "NO"])
        self.assertEqual(front["countries"][0]["zones"], [
            {"code": "SE1", "syncArea": "nordic", "city": "Luleå"}, {"code": "SE2", "syncArea": "nordic"}])
        self.assertEqual(front["countries"][1]["view"], [[4.6, 57.9], [31.1, 71.2]])

    def test_view_and_city_stay_out_of_the_backends_json(self):
        text = full("NO").replace("    sync_area: nordic\n", "    sync_area: nordic\n    city: Oslo\n")
        country = reg.build(*reg.load(registry({"no.yaml": text})))["countries"][0]
        self.assertNotIn("view", country)
        self.assertNotIn("city", country["zones"][0])

    def test_contributors_go_to_the_frontend_and_not_to_the_backend(self):
        head, countries = reg.load(registry({
            "no.yaml": full("NO", "contributors: [ada-l, Grace1]\n"),
            "de.yaml": 'code: "DE"\nzones: []\ncontributors: [linus]\n'}))
        front = reg.build_frontend(head, countries)
        # Every country with contributors, a country drawn on the map only as well; none for one without.
        self.assertEqual(front["contributors"], {"DE": ["linus"], "NO": ["ada-l", "Grace1"]})
        data = reg.build(head, countries)
        self.assertNotIn("contributors", data["countries"][0])
        self.assertNotIn("contributors", data["map_only"][0])

    def test_a_contributor_that_is_not_a_github_user_name_is_refused(self):
        for bad in ['"@ada"', '"ada l"', '"a/b"', '"-ada"', '"ada--l"', '"<b>"', '"ada", "ADA"', "7"]:
            with self.assertRaises(reg.RegistryError, msg=bad):
                reg.load(registry({"no.yaml": full("NO", f"contributors: [{bad}]\n")}))
        with self.assertRaises(reg.RegistryError):
            reg.load(registry({"no.yaml": full("NO", "contributors: ada\n")}))

    def test_a_registry_without_the_home_country_is_refused(self):
        root = registry({})
        os.remove(os.path.join(root, "countries", "se.yaml"))
        with self.assertRaises(reg.RegistryError):
            reg.load(root)

    def test_a_country_with_production_needs_a_view(self):
        text = full("NO").replace("view: [[4.6, 57.9], [31.1, 71.2]]\n", "")
        with self.assertRaises(reg.RegistryError):
            reg.load(registry({"no.yaml": text}))

    def test_a_view_with_north_and_south_swapped_is_refused(self):
        text = full("NO").replace("[[4.6, 57.9], [31.1, 71.2]]", "[[4.6, 71.2], [31.1, 57.9]]")
        with self.assertRaises(reg.RegistryError):
            reg.load(registry({"no.yaml": text}))

    def test_a_bare_no_is_refused(self):
        with self.assertRaises(reg.RegistryError):
            reg.load(registry({"no.yaml": "code: NO\nzones: []\n"}))

    def test_a_file_named_after_another_country_is_refused(self):
        with self.assertRaises(reg.RegistryError):
            reg.load(registry({"fi.yaml": full("NO")}))

    def test_a_misspelt_key_is_refused(self):
        with self.assertRaises(reg.RegistryError):
            reg.load(registry({"no.yaml": full("NO", "realtme: fingrid\n")}))

    def test_a_country_with_files_needs_an_eic_on_every_zone(self):
        text = full("NO").replace('    eic: "10Y"\n', "")
        with self.assertRaises(reg.RegistryError):
            reg.load(registry({"no.yaml": text}))


MEASURED = """plant_measurements:
  - source: a dataset
    reuse: {reuse}
    consent: {consent}
"""


class StepsTest(unittest.TestCase):
    def steps(self, extra):
        _, countries = reg.load(registry({"no.yaml": full("NO", extra)}))
        return reg.steps(countries["NO"], "SE")

    def test_measurements_free_to_reuse_count(self):
        self.assertTrue(self.steps(MEASURED.format(reuse="free", consent="null"))["measured"])

    def test_measurements_that_need_consent_do_not_count_without_it(self):
        self.assertFalse(self.steps(MEASURED.format(reuse="owner_consent", consent="null"))["measured"])

    def test_measurements_with_the_owners_consent_count(self):
        s = self.steps(MEASURED.format(reuse="owner_consent", consent='"letter of 2027-01-10"'))
        self.assertTrue(s["measured"])

    def test_no_measurements(self):
        self.assertFalse(self.steps("plant_measurements: []\n")["measured"])

    def test_an_entry_without_reuse_is_refused(self):
        with self.assertRaises(reg.RegistryError):
            self.steps("plant_measurements:\n  - source: a dataset\n")

    def test_realtime_and_register(self):
        s = self.steps("realtime: fingrid\nsources:\n  plant_register:\n    name: NVE\n")
        self.assertTrue(s["realtime"] and s["register"] and s["production"])

    def test_capacity_per_municipality(self):
        s = self.steps("municipal_capacity: energinet\nsources:\n  municipal_capacity:\n"
                       "    name: Energinet\n    url: https://example.org\n    licence: CC BY 4.0\n")
        self.assertTrue(s["municipal"])
        self.assertFalse(self.steps("")["municipal"])

    def test_capacity_per_municipality_without_a_licence_is_refused(self):
        with self.assertRaises(reg.RegistryError):
            self.steps("municipal_capacity: energinet\nsources:\n  municipal_capacity:\n"
                       "    name: Energinet\n    url: https://example.org\n    licence: null\n")

    def test_the_publisher_of_capacity_per_municipality_goes_to_the_frontend(self):
        root = registry({"no.yaml": full("NO", "municipal_capacity: energinet\nsources:\n  municipal_capacity:\n"
                                         "    name: Energinet\n    url: https://example.org\n    licence: CC BY 4.0\n")})
        head, countries = reg.load(root)
        self.assertEqual(reg.build_frontend(head, countries)["municipalCapacity"],
                         {"NO": {"name": "Energinet", "url": "https://example.org", "licence": "CC BY 4.0"}})

    def test_the_snapshots_table_names_each_file_with_its_publisher_and_licence(self):
        source = ("municipal_capacity: energinet\nsources:\n  municipal_capacity:\n"
                  "    name: Energinet\n    url: https://example.org\n    licence: CC BY 4.0\n")
        root = registry({"no.yaml": full("NO", source), "dk.yaml": full("DK", source), "fi.yaml": full("FI")})
        folder = os.path.join(root, "data", "municipal_capacity")
        os.makedirs(folder)
        with open(os.path.join(folder, "dk.csv"), "w", encoding="utf-8") as fh:
            fh.write("country,municipality,kind,mw,units,as_of\nDK,101,solar,61.000,,2026-11-01\nDK,751,solar,98.400,4100,2026-11-01\n")
        text = reg.outputs(root)[os.path.join(folder, "README.md")]
        self.assertIn("| Country DK (DK) | [dk.csv](dk.csv) | 2 | 159 | 2026-11-01 | [Energinet](https://example.org) | CC BY 4.0 |", text)
        # A country whose fetcher is new has a row before its first file; one without a fetcher has none.
        self.assertIn("| Country NO (NO) | at the next run |", text)
        self.assertNotIn("Country FI", text)
        self.assertIn("1 countries, 2 municipalities, 159 MW.", text)

    def test_capacity_per_municipality_stays_out_of_the_json(self):
        root = registry({"no.yaml": full("NO", "municipal_capacity: energinet\nsources:\n  municipal_capacity:\n"
                                         "    name: Energinet\n    url: https://example.org\n    licence: CC BY 4.0\n")})
        head, countries = reg.load(root)
        self.assertNotIn("municipal_capacity", reg.build(head, countries)["countries"][0])


if __name__ == "__main__":
    unittest.main()
