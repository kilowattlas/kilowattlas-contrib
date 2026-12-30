"""What the bot may merge by itself (tools/review.py: gate)."""

import copy
import os
import sys
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from review import clean, gate  # noqa: E402

OLD = {
    "code": "AL",
    "name": "Albania",
    "zones": [{"code": "AL"}],
    "sources": {
        "zones": {"name": None, "url": None, "licence": None},
        "plants": {"name": "OpenStreetMap contributors", "url": "https://www.openstreetmap.org/copyright", "licence": "ODbL 1.0"},
    },
    "plant_measurements": [],
    "contributors": ["SmilingSweetSwede"],
}


def changed(fn):
    new = copy.deepcopy(OLD)
    fn(new)
    return gate(OLD, new, "newcomer")


class Gate(unittest.TestCase):
    def test_the_first_pull_request(self):
        def f(c):
            c["zones"][0].update(eic="10YAL-KESH-----5", sync_area="continental")
            c["sources"]["zones"].update(name="ENTSO-E, list of EIC area codes", url="https://example.org/eic")
            c["contributors"].append("Newcomer")

        self.assertEqual(changed(f), [])

    def test_nothing_changed(self):
        self.assertEqual(changed(lambda c: None), [])

    def test_a_maintainers_key(self):
        for key, value in [("realtime", "energinet"), ("files", "countries/al/"), ("name", "X"), ("plant_measurements", [{}])]:
            self.assertTrue(changed(lambda c: c.__setitem__(key, value)), key)

    def test_an_eic_code_is_filled_in_not_replaced(self):
        old = copy.deepcopy(OLD)
        old["zones"][0]["eic"] = "10YAL-KESH-----5"
        new = copy.deepcopy(old)
        new["zones"][0]["eic"] = "10Y-SOMETHING-ELSE"
        self.assertTrue(gate(old, new, "newcomer"))

    def test_zones_stay(self):
        self.assertTrue(changed(lambda c: c["zones"].append({"code": "AL2"})))
        self.assertTrue(changed(lambda c: c["zones"][0].update(counties=["x"])))
        self.assertTrue(changed(lambda c: c["zones"][0].update(eic=5)))

    def test_sources(self):
        self.assertTrue(changed(lambda c: c["sources"].update(realtime={"name": "x", "url": None, "licence": None})))
        self.assertTrue(changed(lambda c: c["sources"]["zones"].update(url="http://example.org")))
        self.assertTrue(changed(lambda c: c["sources"]["zones"].update(url="https://a.example b")))
        self.assertTrue(changed(lambda c: c["sources"]["zones"].update(note="buy now")))
        self.assertTrue(changed(lambda c: c["sources"]["zones"].update(name=["x"])))

    def test_contributors_gain_only_the_author(self):
        self.assertTrue(changed(lambda c: c["contributors"].append("someone-else")))
        self.assertTrue(changed(lambda c: c["contributors"].insert(0, "newcomer")))
        self.assertTrue(changed(lambda c: c.__setitem__("contributors", ["newcomer"])))
        self.assertTrue(changed(lambda c: c["contributors"].extend(["newcomer", "newcomer"])))

    def test_not_a_mapping(self):
        self.assertTrue(gate(OLD, ["x"], "newcomer"))


class Clean(unittest.TestCase):
    def test_no_mentions_or_markup(self):
        self.assertEqual(clean("hi @you\n[x](y) <b>"), "hi you x(y) b")


if __name__ == "__main__":
    unittest.main()
