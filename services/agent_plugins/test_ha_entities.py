import asyncio
import http.server
import os
import tempfile
import threading
import unittest
import urllib.error

from ha_entities import HomeAssistant, actual, control_help, entity_rows, line, load_headers, load_named, plain, ranked, search_words, serve


def entity(eid, name, state="off", **attributes):
    return {"entity_id": eid, "state": state, "attributes": {"friendly_name": name, **attributes}}


HOUSE = [
    entity("light.mom_toilet_light", "mom.toilet.light"),
    entity("switch.kit_light_2", "Đèn nhà bếp"),
    entity("switch.kit_light_1", "kit.light.1"),
    entity("switch.0x54ef4410006813ca_flip_indicator_light", "kit.switch Flip indicator light", "on"),
    entity("switch.liv_light_1", "liv.light.1"),
    entity("switch.sonoff_1001714080_2", "liv.light.ancestral.4"),
    entity("fan.mom_room_fan", "Bấm vào đây để chỉnh tốc độ"),
    entity("update.home_assistant_core_update", "Home Assistant Core Update"),
    entity("automation.toilet_button_turn_on_off_light", "toilet.button Turn on/off light", "on"),
    entity("sensor.kitchen_temperature", "kit.temperature", "31", unit_of_measurement="°C"),
    entity("switch.shower_toilet_top", "shower.toilet.top"),
]
SENSOR = HOUSE[-2]
AREAS = {"fan.mom_room_fan": "Mom Room"}


def ids(query, domain=""):
    return [e["entity_id"] for e in ranked(HOUSE, AREAS, query, domain)]


class Find(unittest.TestCase):
    def test_the_bathroom_light_is_found_by_the_house_s_own_words(self):
        # Measured: HA's own MCP found no area "nhà tắm" and did nothing.
        self.assertEqual("light.mom_toilet_light", ids("đèn nhà tắm")[0])

    def test_a_device_comes_before_the_automation_that_drives_it(self):
        # Measured on the house: five toilet automations came before the light.
        found = ids("đèn nhà tắm")
        self.assertLess(found.index("light.mom_toilet_light"), found.index("automation.toilet_button_turn_on_off_light"))

    def test_the_kitchen_lights_come_before_its_indicator(self):
        found = ids("đèn bếp")
        self.assertEqual({"switch.kit_light_1", "switch.kit_light_2"}, set(found[:2]))
        self.assertLess(found.index("switch.kit_light_2"), found.index("switch.0x54ef4410006813ca_flip_indicator_light"))

    def test_the_altar_light_and_an_area(self):
        self.assertEqual("switch.sonoff_1001714080_2", ids("đèn bàn thờ")[0])
        self.assertEqual(["fan.mom_room_fan"], ids("quạt phòng mẹ")[:1])

    def test_lights_asked_for_by_domain_include_the_switches_that_are_lights(self):
        # Measured: domain "light" found no altar light, all of them switches.
        self.assertEqual("switch.sonoff_1001714080_2", ids("bàn thờ", "light")[0])

    def test_every_device_is_asked_for_in_general_words(self):
        for said in ("thiết bị", "tất cả thiết bị trong nhà", "all devices", "đang bật"):
            self.assertEqual(ids(""), ids(said))

    def test_a_switch_is_not_a_gate(self):
        self.assertEqual([["cong tac", "switch"]], search_words("công tắc"))

    def test_noise_only_when_its_domain_is_asked_for(self):
        self.assertNotIn("update.home_assistant_core_update", ids("home assistant"))
        self.assertEqual(["update.home_assistant_core_update"], ids("", "update"))

    def test_a_line_says_state_area_and_details(self):
        self.assertEqual("fan.mom_room_fan | Bấm vào đây để chỉnh tốc độ | off [Mom Room]", line(HOUSE[6], AREAS))
        self.assertEqual("sensor.kitchen_temperature | kit.temperature | 31 (unit_of_measurement °C)", line(SENSOR, AREAS))

    def test_plain_drops_accents_and_separators(self):
        self.assertEqual("den nha bep kit light 1", plain("Đèn nhà bếp kit.light_1"))


class Picker(unittest.TestCase):
    def test_every_entity_but_the_noise_devices_first(self):
        rows = entity_rows(HOUSE + [entity("update.core", "Core")], AREAS)
        self.assertNotIn("update.core", [r["entityId"] for r in rows])
        self.assertEqual(rows[0]["domain"] in DEVICE_KINDS, True)
        light = next(r for r in rows if r["entityId"] == "switch.shower_toilet_top")
        self.assertEqual({"entityId", "name", "state", "area", "domain"}, set(light))


DEVICE_KINDS = {"light", "switch", "fan", "climate", "cover", "media_player"}


# R1 Control's list, as the R1 keeps it (ha_devices): location,name,entity_id.
R1_LIST = """Nhà tắm,Đèn nhà tắm,switch.shower_toilet_top
Phòng mẹ,đèn toilet phòng mẹ,light.mom_toilet_light
quạt của mẹ,Bấm vào đây để chỉnh tốc độ,fan.mom_room_fan
,not a row
"""


class Named(unittest.TestCase):
    def setUp(self):
        fd, self.path = tempfile.mkstemp()
        with os.fdopen(fd, "w", encoding="utf-8") as f:
            f.write(R1_LIST)
        self.named = load_named(self.path)

    def tearDown(self):
        os.remove(self.path)

    def test_r1_controls_list_is_read_by_its_columns(self):
        self.assertEqual({
            "switch.shower_toilet_top": "Đèn nhà tắm (Nhà tắm)",
            "light.mom_toilet_light": "đèn toilet phòng mẹ (Phòng mẹ)",
            "fan.mom_room_fan": "Bấm vào đây để chỉnh tốc độ (quạt của mẹ)",
        }, self.named)
        self.assertEqual({}, load_named(self.path + ".missing"))

    def test_the_household_s_own_name_wins(self):
        # Measured: without the list the toilet light of mom's room was taken
        # for the bathroom's, which the household calls switch.shower_toilet_top.
        found = [e["entity_id"] for e in ranked(HOUSE, AREAS, "đèn nhà tắm", "", self.named)]
        self.assertEqual("switch.shower_toilet_top", found[0])
        self.assertIn("Đèn nhà tắm (Nhà tắm)", line(HOUSE[-1], AREAS, self.named))

    def test_control_lists_the_named_devices_so_one_round_is_enough(self):
        help = control_help(self.named)
        self.assertIn("switch.shower_toilet_top | Đèn nhà tắm (Nhà tắm)", help)
        self.assertIn("no find first", help)
        self.assertIn("named no device", control_help({}))

    def test_a_device_listed_by_its_display_name_is_found_under_it(self):
        named = {"liv.light.ancestral.4": "Đèn phòng trong (Nhà trên)"}
        found = ranked(HOUSE, AREAS, "đèn phòng trong nhà trên", "", named)
        self.assertEqual("switch.sonoff_1001714080_2", found[0]["entity_id"])


class FakeHouse(HomeAssistant):
    """Home Assistant as it answers: 404 for an entity_id it does not have."""

    def __init__(self, entities):
        super().__init__("http://house", {"Authorization": "Bearer token"})
        self.by_id = {e["entity_id"]: {**e} for e in entities}
        self.calls = []
        self.sent = []

    def _ask(self, method, path, body=None):
        if path == "/api/states":
            return list(self.by_id.values())
        if path.startswith("/api/states/"):
            return self.by_id[path.removeprefix("/api/states/")]
        if path == "/api/template":
            return ""  # no device is in an area
        eid = body["entity_id"]
        self.calls.append((path, eid))
        self.sent.append(body)
        self.by_id[eid]["state"] = "on" if path.endswith("turn_on") else "off"
        return []


class DisplayNames(unittest.TestCase):
    """Reported 2026-12-26: "tắt đèn ban công bên trái" was refused. Seven rows of
    the household's list name a device by its display name, "bal.light.right",
    where Home Assistant wants switch.bal_light_right."""

    def setUp(self):
        self.ha = FakeHouse([
            entity("update.bal_light_right", "bal.light.right"),
            entity("switch.bal_light_right", "bal.light.right", "on"),
            entity("switch.bal_light_right_child_lock", "bal.light.right Child lock"),
            entity("switch.kit_light_1", "kit.light.1"),
        ])
        self.mcp = serve(self.ha, {"bal.light.right": "Đèn ban công (bên trái)", "switch.kit_light_1": "Đèn bếp",
                                   "bed.light.9": "Đèn phòng ngủ"})

    def tool(self, name, **args):
        return str(asyncio.run(self.mcp.call_tool(name, args)))

    def test_control_sets_the_device_wearing_that_name(self):
        said = self.tool("control", entity_id="bal.light.right", service="turn_off")
        self.assertEqual([("/api/services/switch/turn_off", "switch.bal_light_right")], self.ha.calls)
        self.assertIn("It is now off", said)

    def test_what_was_done_names_the_device(self):
        # "bật đèn phòng ngủ" turned on the ancestral floor's night light and
        # was told as done: the answer had only an id to go by.
        for said in ("bal.light.right", "switch.bal_light_right"):
            self.assertIn("Đèn ban công (bên trái)", self.tool("control", entity_id=said, service="turn_on"))

    def test_a_room_with_no_such_device_is_said_before_the_near_ones(self):
        # "đèn phòng ngủ" found the night light upstairs, turned on and told as done.
        self.assertTrue(self.tool("find", query="đèn nhà tắm").count("No device is all of"))
        self.assertFalse(self.tool("find", query="đèn bếp").count("No device is all of"))

    def test_state_reads_it_too(self):
        self.assertIn("switch.bal_light_right", self.tool("state", entity_id="bal.light.right"))

    def test_an_entity_id_is_used_as_it_is(self):
        self.tool("control", entity_id="switch.kit_light_1", service="turn_on")
        self.assertEqual([("/api/services/switch/turn_on", "switch.kit_light_1")], self.ha.calls)

    def test_a_name_nothing_wears_is_left_to_be_refused(self):
        self.assertEqual("bed.light.9", actual("bed.light.9", HOUSE))
        self.assertIn("refused", self.tool("control", entity_id="bed.light.9", service="turn_on"))


class OnlyTheListedDevices(unittest.TestCase):
    """The household's word (2026-12-26): the agent uses the devices entered in
    the list, and nothing else of Home Assistant."""

    def setUp(self):
        self.ha = FakeHouse([
            entity("switch.liv_light_1", "liv.light.1", "on"),
            entity("switch.bal_light_right", "bal.light.right", "on"),
            entity("switch.pump", "pump", "on"),
            entity("sensor.kitchen_temperature", "kit.temperature", "31"),
        ])
        self.ha.areas = lambda: {}
        self.listed = {"switch.liv_light_1": "Đèn phòng khách trong (Phòng khách)", "bal.light.right": "Đèn ban công (Nhà trên)"}
        self.mcp = serve(self.ha, self.listed)

    def tool(self, name, **args):
        return str(asyncio.run(self.mcp.call_tool(name, args)))

    def test_nothing_else_is_controlled(self):
        self.assertIn("not in the household's list", self.tool("control", entity_id="switch.pump", service="turn_off"))
        self.assertEqual([], self.ha.calls)

    def test_nor_reached_through_an_area(self):
        self.tool("control", entity_id="switch.liv_light_1", service="turn_off", data={"area_id": "garden", "device_id": "x"})
        self.assertEqual([{"entity_id": "switch.liv_light_1"}], self.ha.sent)

    def test_nothing_else_is_read_or_found(self):
        self.assertIn("not in the household's list", self.tool("state", entity_id="sensor.kitchen_temperature"))
        found = self.tool("find")
        self.assertIn("switch.liv_light_1", found)
        self.assertIn("switch.bal_light_right", found)
        self.assertNotIn("switch.pump", found)
        self.assertNotIn("sensor.kitchen_temperature", found)

    def test_a_listed_device_answers_to_either_of_its_names(self):
        self.assertIn("It is now off", self.tool("control", entity_id="switch.bal_light_right", service="turn_off"))
        self.assertIn("It is now on", self.tool("control", entity_id="bal.light.right", service="turn_on"))

    def test_with_no_list_nothing_is_read_or_controlled(self):
        # The household's word (2026-12-27); an empty list used to offer the
        # whole house.
        self.mcp = serve(self.ha, {})
        for said in (self.tool("find"), self.tool("state", entity_id="switch.pump"),
                     self.tool("control", entity_id="switch.pump", service="turn_off")):
            self.assertIn("named no device", said)
            self.assertNotIn("switch.pump |", said)
        self.assertEqual([], self.ha.calls)

    def test_nor_by_a_service_that_is_not_the_device_s_own(self):
        # Home Assistant runs these whatever entity_id is sent along.
        for service in ("homeassistant.restart", "script.open_the_gate", "shell_command.reboot", "switch.reload",
                        "scene.apply", "persistent_notification.create", "switch.reload?x", "switch.%2e%2e/homeassistant/restart",
                        "switch.../homeassistant/restart"):
            self.assertIn("Nothing was done", self.tool("control", entity_id="switch.liv_light_1", service=service))
        self.assertEqual([], self.ha.calls)
        self.tool("control", entity_id="switch.liv_light_1", service="homeassistant.turn_off")
        self.assertEqual([("/api/services/homeassistant/turn_off", "switch.liv_light_1")], self.ha.calls)

    def test_a_listed_script_starts_itself_only(self):
        self.ha.by_id["script.ac_on"] = entity("script.ac_on", "AC on")
        self.mcp = serve(self.ha, {"script.ac_on": "Bật máy lạnh"})
        self.assertIn("Nothing was done", self.tool("control", entity_id="script.ac_on", service="open_the_gate"))
        self.tool("control", entity_id="script.ac_on", service="turn_on")
        self.assertEqual([("/api/services/script/turn_on", "script.ac_on")], self.ha.calls)


class Redirected(unittest.TestCase):
    def test_the_token_never_follows_to_another_server(self):
        got = []

        def server(answer):
            class Handler(http.server.BaseHTTPRequestHandler):
                def log_message(self, *args):
                    pass

                do_GET = answer

            s = http.server.HTTPServer(("127.0.0.1", 0), Handler)
            threading.Thread(target=s.serve_forever, daemon=True).start()
            self.addCleanup(s.server_close)
            self.addCleanup(s.shutdown)
            return f"http://127.0.0.1:{s.server_port}"

        def other(handler):
            got.append(handler.headers.get("Authorization"))
            handler.send_response(200)
            handler.end_headers()

        elsewhere = server(other)

        def house(handler):
            handler.send_response(302)
            handler.send_header("Location", elsewhere + "/api/states")
            handler.end_headers()

        with self.assertRaises(urllib.error.HTTPError):
            HomeAssistant(server(house), {"Authorization": "Bearer FAKE"}).states()
        self.assertEqual([], got)


class Headers(unittest.TestCase):
    def read(self, text):
        fd, path = tempfile.mkstemp()
        self.addCleanup(os.remove, path)
        with os.fdopen(fd, "w", encoding="utf-8") as f:
            f.write(text)
        return load_headers(path)

    def test_a_token_alone_or_a_header_a_line(self):
        self.assertEqual({"Authorization": "Bearer ey.a-b"}, self.read("ey.a-b\n"))
        self.assertEqual({"Authorization": "Bearer x", "X-Proxy": "a:b"}, self.read("Authorization: Bearer x\nX-Proxy: a:b\n"))
        self.assertEqual({}, load_headers("/nowhere/ha.token"))


if __name__ == "__main__":
    unittest.main()
