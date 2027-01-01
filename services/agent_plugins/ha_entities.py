"""Every Home Assistant entity, as MCP tools for the agent.

Home Assistant's own MCP server (/api/mcp) offers only the entities exposed
to Assist, by area: asked about "đèn nhà tắm" it found no such area and could
do nothing (2026-12-20). The R1 speaker reads and sets entities by id through
the REST API instead, and so does this. The household's named devices
(DEVICES_FILE, R1 Control's list: one "location,name,entity_id" a line) are the
only ones the agent may find, read or change (the household's word,
2026-12-26). They are listed in control's description, so the model sets one in
the turn it is asked, as the R1 does, with no search first: the agent has one
round of tools a question. With no list, nothing is read or changed.

    ha_entities.py HA_URL TOKEN_FILE DEVICES_FILE

TOKEN_FILE holds a long-lived token, or "Name: value" headers one a line (mode
0600); it is read here and never printed. Started by the gateway as the "ha" plugin (data/agent-plugins.json):
the launchd-started gateway is refused the LAN, this Python child is not.

Every tool runs at once: the plugin is "actsAtOnce" in the config, so "bật
đèn" turns the light on with no "nhé?", as the R1 does (agent_plugins.go).
"""
import json
import re
import sys
import time
import unicodedata
import urllib.request
from urllib.parse import urlsplit

from mcp.server.fastmcp import FastMCP
from mcp.types import ToolAnnotations

TIMEOUT = 8
# Room for every device a household names: "what is on?" cut short is a wrong answer.
FOUND_AT_MOST = 80
AREAS_FRESH = 300.0

READ_ONLY = ToolAnnotations(readOnlyHint=True, openWorldHint=False)
CHANGES = ToolAnnotations(readOnlyHint=False, destructiveHint=False, openWorldHint=False)

# Domains that are never what somebody asks a house for; found only when asked by domain.
NOISE = {"update", "event", "notify", "stt", "tts", "conversation", "zone", "sun", "device_tracker"}

# What somebody asking a house means first: its devices, then what it measures
# and its scenes, then settings and helpers, its automations last.
DEVICES = {"light", "switch", "fan", "climate", "cover", "media_player", "lock", "vacuum",
           "humidifier", "water_heater", "valve", "siren"}
MEASURED = {"sensor", "binary_sensor", "scene", "remote", "camera", "weather"}


def kind_rank(kind: str) -> int:
    if kind in DEVICES:
        return 0
    if kind in MEASURED:
        return 1
    return 3 if kind == "automation" else 2


# The household's words for its own short names ("liv.light.1", "kit.switch",
# "bal.mom.plug", "liv.light.ancestral.4") and English device names.
SYNONYMS = {
    "den": ["light"],
    "quat": ["fan"],
    "may lanh": ["air conditioner"],
    "dieu hoa": ["air conditioner"],
    "o cam": ["plug"],
    "loa": ["speaker", "media_player"],
    "tivi": ["tv"],
    "phong khach": ["liv", "living"],
    "bep": ["kit", "kitchen"],
    "nha bep": ["kit", "kitchen"],
    "phong ngu": ["bed", "bedroom"],
    "ban cong": ["bal", "balcony"],
    "ban tho": ["ancestral"],
    "nha tam": ["toilet", "bath"],
    "nha ve sinh": ["toilet"],
    "toilet": ["toilet"],
    "me": ["mom"],
    "phong me": ["mom"],
    "cong": ["gate"],
    "cong tac": ["switch"],
    "nhiet do": ["temperature"],
    "do am": ["humidity"],
    "kho": ["storage"],
    "camera": ["cam", "camera"],
    "rem": ["curtain", "cover"],
    "ngoai troi": ["outdoor"],
}


# Said of every device and of none: "thiết bị" found nothing among 45 of them.
EVERYTHING = ("tat ca", "thiet bi", "danh sach", "trong nha", "dang bat", "dang tat", "all", "device", "devices")


def plain(text: str) -> str:
    """Lower case, no accents, đ as d, dots and underscores as spaces."""
    text = unicodedata.normalize("NFD", text.lower().replace("đ", "d"))
    text = "".join(c for c in text if unicodedata.category(c) != "Mn")
    return " ".join(text.replace(".", " ").replace("_", " ").split())


def search_words(query: str) -> list[list[str]]:
    """What to look for, a group per thing said: the words as said and the
    house's names for them (the longest phrase first, so "công tắc" is a
    switch and not a gate), and each other word on its own."""
    rest = f" {plain(query)} "
    groups = []
    for said in sorted(SYNONYMS, key=len, reverse=True):
        while f" {said} " in rest:
            groups.append([said, *SYNONYMS[said]])
            rest = rest.replace(f" {said} ", " ", 1)
    for said in EVERYTHING:
        rest = rest.replace(f" {said} ", " ")
    groups.extend([word] for word in rest.split())
    return groups


def load_named(path: str) -> dict[str, str]:
    """entity_id -> "name (location)" from R1 Control's list, one
    "location,name,entity_id" a line; a missing file names nothing."""
    try:
        with open(path, encoding="utf-8") as f:
            rows = f.read().splitlines()
    except OSError:
        return {}
    named = {}
    for row in rows:
        rest, _, eid = row.strip().rpartition(",")
        location, _, name = rest.partition(",")
        if "." in eid and name.strip():
            named[eid.strip()] = f"{name.strip()} ({location.strip()})" if location.strip() else name.strip()
    return named


def load_headers(path: str) -> dict[str, str]:
    """What is sent with every request: a long-lived token alone in the file,
    or a header a line."""
    try:
        with open(path, encoding="utf-8") as f:
            rows = [row.strip() for row in f if row.strip()]
    except OSError:
        return {}
    if len(rows) == 1 and ":" not in rows[0]:
        return {"Authorization": f"Bearer {rows[0]}"}
    return {name.strip(): value.strip() for name, _, value in (row.partition(":") for row in rows)}


def words_of(e: dict, areas: dict[str, str], named: dict[str, str]) -> str:
    eid = e["entity_id"]
    return f" {plain(eid)} {plain(name_of(e))} {plain(named.get(eid, ''))} {plain(areas.get(eid, ''))} "


def matched(groups: list[list[str]], haystack: str) -> int:
    return sum(1 for g in groups if any(f" {w} " in haystack or (len(w) > 3 and w in haystack) for w in g))


def ranked(entities: list[dict], areas: dict[str, str], query: str, domain: str,
           named: dict[str, str] | None = None) -> list[dict]:
    """Entities matching the query, the most things said matched first, a
    named device before an unnamed one; noise last."""
    named = {actual(eid, entities): name for eid, name in (named or {}).items()}
    groups = search_words(query)
    # Most of the house's lights are switches (liv.light.1 is switch.liv_light_1).
    kinds = {domain, "switch"} if domain == "light" else {domain}
    found = []
    for e in entities:
        eid = e["entity_id"]
        kind = eid.split(".", 1)[0]
        if domain and kind not in kinds:
            continue
        if not domain and kind in NOISE:
            continue
        haystack = words_of(e, areas, named)
        hits = matched(groups, haystack)
        if groups and hits == 0:
            continue
        # The words as said beat the house's other names for them: "nhà tắm"
        # is the device named so, before a toilet light named for mom's room.
        as_said = sum(1 for g in groups if f" {g[0]} " in haystack)
        lesser = any(x in haystack for x in (" indicator ", " child lock ", " power outage memory ", " wiper "))
        found.append((-hits, -as_said, eid not in named, lesser, kind_rank(kind), eid, e))
    found.sort(key=lambda f: f[:6])
    return [f[6] for f in found]


def name_of(e: dict) -> str:
    return e.get("attributes", {}).get("friendly_name") or e["entity_id"]


def line(e: dict, areas: dict[str, str], named: dict[str, str] | None = None) -> str:
    a = e.get("attributes", {})
    extra = []
    if "brightness" in a and a["brightness"] is not None:
        extra.append(f"brightness {round(a['brightness'] * 100 / 255)}%")
    for key in ("percentage", "temperature", "current_temperature", "volume_level", "media_title", "unit_of_measurement"):
        if a.get(key) not in (None, ""):
            value = a[key]
            if key == "volume_level":
                value = f"{round(value * 100)}%"
            extra.append(f"{key} {value}")
    area = f" [{areas[e['entity_id']]}]" if areas.get(e["entity_id"]) else ""
    more = f" ({', '.join(extra)})" if extra else ""
    name = (named or {}).get(e["entity_id"]) or name_of(e)
    return f"{e['entity_id']} | {name} | {e.get('state')}{area}{more}"


def actual(entity_id: str, entities: list[dict]) -> str:
    """The entity_id of a device called by its display name. The household's
    list, typed on R1 Control, names seven of its lights so ("bal.light.right"
    is switch.bal_light_right), and Home Assistant refuses that. A device
    before its update; as it was when nothing wears the name."""
    if any(e["entity_id"] == entity_id for e in entities):
        return entity_id
    wearing = [e["entity_id"] for e in entities if name_of(e) == entity_id]
    return min(wearing, key=lambda eid: (eid.split(".", 1)[0] in NOISE, kind_rank(eid.split(".", 1)[0])), default=entity_id)


def listed(named: dict[str, str], entities: list[dict]) -> list[dict]:
    """The household's devices among every entity."""
    theirs = {actual(eid, entities) for eid in named}
    return [e for e in entities if e["entity_id"] in theirs]


def named_list(named: dict[str, str]) -> str:
    return "\n".join(f"{eid} | {name}" for eid, name in named.items())


class SameServer(urllib.request.HTTPRedirectHandler):
    """The token goes where the household typed it, and nowhere it is sent on to."""

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        if urlsplit(newurl)[:2] != urlsplit(req.full_url)[:2]:
            return None
        return super().redirect_request(req, fp, code, msg, headers, newurl)


OPENER = urllib.request.build_opener(SameServer)


class HomeAssistant:
    def __init__(self, url: str, headers: dict[str, str]):
        self.url = url.rstrip("/")
        self.headers = headers
        self._areas: dict[str, str] = {}
        self._areas_at = 0.0

    def _ask(self, method: str, path: str, body=None):
        data = None if body is None else json.dumps(body).encode()
        req = urllib.request.Request(f"{self.url}{path}", data=data, method=method)
        for name, value in self.headers.items():
            req.add_header(name, value)
        req.add_header("Content-Type", "application/json")
        with OPENER.open(req, timeout=TIMEOUT) as resp:
            raw = resp.read().decode("utf-8", errors="replace")
        return json.loads(raw) if raw.strip().startswith(("{", "[")) else raw

    def states(self) -> list[dict]:
        return self._ask("GET", "/api/states")

    def state(self, entity_id: str) -> dict:
        return self._ask("GET", f"/api/states/{entity_id}")

    def device(self, said: str) -> str:
        """The entity_id meant. One is domain.object, a single dot; anything
        else is a display name, looked up among every entity."""
        said = said.strip()
        return said if said.count(".") == 1 else actual(said, self.states())

    def areas(self) -> dict[str, str]:
        """entity_id -> area name, asked once in a while: areas seldom move."""
        if time.monotonic() - self._areas_at > AREAS_FRESH:
            template = "{% for s in states %}{% set a = area_name(s.entity_id) %}{% if a %}{{ s.entity_id }}={{ a }}\n{% endif %}{% endfor %}"
            text = self._ask("POST", "/api/template", {"template": template})
            self._areas = dict(l.split("=", 1) for l in str(text).splitlines() if "=" in l)
            self._areas_at = time.monotonic()
        return self._areas

    def call(self, domain: str, service: str, data: dict) -> None:
        self._ask("POST", f"/api/services/{domain}/{service}", data)


def control_help(named: dict[str, str]) -> str:
    """control's description: how to call it, and the named devices to call it on."""
    if not named:
        return f"Change a device at home. {NOTHING_NAMED}"
    help = (
        "Change a device: Home Assistant's service on one entity, by its entity_id. "
        "service is the entity's own domain's service (turn_on, turn_off, toggle; "
        "set_percentage for a fan; volume_set, media_pause, media_play, media_next_track "
        "for a speaker; open_cover, close_cover; turn_on for a scene or a script, which "
        "is how the air conditioners are set; press for a button). data is the service's fields beyond the entity: "
        '{"brightness_pct": 50}, {"percentage": 60}, {"volume_level": 0.3}.'
    )
    return (help + " Use a device's entity_id below at once, no find first. These are "
            "the only devices there are: when what was asked for is not among them, "
            "change nothing and say it is not in the list. The place has to match, not only a "
            "word: a \"đèn ngủ\" is a night light wherever it stands, and is not the light of a "
            "\"phòng ngủ\". A room no device below is in: do the rest of what they asked, change "
            "nothing for that room, and ask which device they mean.\n\nThe household's devices "
            "(entity_id | name (location)):\n" + named_list(named))


def entity_rows(entities: list[dict], areas: dict[str, str]) -> list[dict]:
    """Every entity, for the settings page's device picker, noise left out."""
    rows = []
    for e in entities:
        eid = e["entity_id"]
        domain = eid.split(".", 1)[0]
        if domain in NOISE:
            continue
        rows.append({"entityId": eid, "name": name_of(e), "state": str(e.get("state", "")),
                     "area": areas.get(eid, ""), "domain": domain})
    rows.sort(key=lambda r: (kind_rank(r["domain"]), r["entityId"]))
    return rows


# Fields of a service call that reach devices beyond the one entity named.
WIDER_TARGETS = {"area_id", "device_id", "floor_id", "label_id", "group_members", "entities"}

SWITCHES = {"turn_on", "turn_off", "toggle"}

NOTHING_NAMED = ("The household has named no device yet, so nothing at home can be read or changed. "
                 "Tell them to add devices in Settings, Search, Smart home control, on the web page.")


def reaches_only_it(entity_id: str, domain: str, service: str) -> bool:
    """Whether a service changes the entity it is called on and nothing else.
    Home Assistant takes an entity_id with any service and ignores it where it
    has no use: homeassistant.restart, or another script by its name."""
    own = entity_id.split(".", 1)[0]
    if domain == "homeassistant" or own in ("script", "scene"):
        return domain in (own, "homeassistant") and service in SWITCHES
    return domain == own and service != "reload" and re.fullmatch("[a-z0-9_]+", service) is not None


class NotListed(Exception):
    """Asked for something the household did not put in its list."""


def serve(ha: HomeAssistant, named: dict[str, str]) -> FastMCP:
    mcp = FastMCP("ha")

    def device(said: str) -> str:
        """The entity_id of a listed device; NotListed for anything else."""
        if not named:
            raise NotListed(NOTHING_NAMED)
        said = said.strip()
        if said in named:
            return ha.device(said)
        entities = ha.states()
        eid = actual(said, entities)
        if all(e["entity_id"] != eid for e in listed(named, entities)):
            raise NotListed(f"{said} is not in the household's list of devices. Nothing was done.")
        return eid

    # The settings page's, never the model's: the gateway hides a tool whose
    # _meta says "agent": false. url and headers are what is typed on the
    # page, so devices are picked before Save; empty, the plugin's own.
    @mcp.tool(annotations=READ_ONLY, meta={"agent": False})
    def entities(url: str = "", headers: dict[str, str] | None = None) -> str:
        """Every entity of Home Assistant as JSON, for the settings page."""
        source = HomeAssistant(url, headers or {}) if url.strip() else ha
        return json.dumps(entity_rows(source.states(), source.areas()), ensure_ascii=False)

    @mcp.tool(annotations=READ_ONLY)
    def find(query: str = "", domain: str = "") -> str:
        """Find the household's devices and their state: lights, switches,
        plugs, fans, air conditioners, speakers, scripts. query is what the person said, in
        Vietnamese or English ("đèn bếp", "quạt phòng mẹ", "nhiệt độ"); domain
        narrows to one kind (light, switch, fan, media_player, sensor, scene,
        script...). Many lights are switches. The house names devices
        <room>.<device>: liv = phòng khách, kit = bếp, bed = phòng ngủ,
        bal = ban công, mom = phòng mẹ, ancestral = bàn thờ, toilet = nhà vệ
        sinh. Each line: entity_id | name | state [area] (details)."""
        if not named:
            return NOTHING_NAMED
        try:
            entities, areas = listed(named, ha.states()), ha.areas()
        except Exception as e:  # noqa: BLE001 - said to the model, not raised
            return f"Home Assistant did not answer: {e}"
        found = ranked(entities, areas, query, domain.strip().lower(), named)
        if not found:
            return "No entity matches. Try other words, English ones, or a domain."
        names = {actual(eid, entities): name for eid, name in named.items()}
        shown = [line(e, areas, names) for e in found[:FOUND_AT_MOST]]
        if len(found) > FOUND_AT_MOST:
            shown.append(f"... and {len(found) - FOUND_AT_MOST} more: narrow the query or the domain.")
        groups = search_words(query)
        if matched(groups, words_of(found[0], areas, names)) < len(groups):
            shown.insert(0, f"No device is all of \"{query}\". These only share a word with it: change none of them for it. Whatever else they asked for is still to be done.")
        return "\n".join(shown)

    @mcp.tool(annotations=READ_ONLY)
    def state(entity_id: str) -> str:
        """One entity's state and every attribute, by its entity_id: a named
        device (listed under control) at once, or one from find."""
        try:
            e = ha.state(device(entity_id))
        except NotListed as e:
            return str(e)
        except Exception as e:  # noqa: BLE001
            return f"Home Assistant did not answer: {e}"
        return json.dumps({"entity_id": e["entity_id"], "state": e.get("state"), "attributes": e.get("attributes", {})},
                          ensure_ascii=False)[:3500]

    @mcp.tool(annotations=CHANGES, description=control_help(named))
    def control(entity_id: str, service: str, data: dict | None = None) -> str:
        domain, _, name = service.strip().rpartition(".")
        said = entity_id.strip()
        try:
            entity_id = device(entity_id)
            domain = domain or entity_id.split(".", 1)[0]
            if not reaches_only_it(entity_id, domain, name):
                return f"{domain}.{name} is not a service of {entity_id} alone. Nothing was done."
            fields = {k: v for k, v in (data or {}).items() if k not in WIDER_TARGETS}
            ha.call(domain, name, {**fields, "entity_id": entity_id})
            time.sleep(0.7)
            after = ha.state(entity_id)
        except NotListed as e:
            return str(e)
        except Exception as e:  # noqa: BLE001
            return f"Home Assistant refused {domain}.{name} on {entity_id}: {e}"
        called = named.get(said) or named.get(entity_id) or named.get(name_of(after)) or name_of(after)
        return f"Done: {domain}.{name} on {called} [{entity_id}]. It is now {after.get('state')}."

    return mcp


def main() -> None:
    url, token_file = sys.argv[1], sys.argv[2]
    named = load_named(sys.argv[3]) if len(sys.argv) > 3 else {}
    serve(HomeAssistant(url, load_headers(token_file)), named).run()


if __name__ == "__main__":
    main()
