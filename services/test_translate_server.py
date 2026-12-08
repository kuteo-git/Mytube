import re
"""Alignment tests for the batch translation endpoint.

The model is not exercised here. What is exercised is the part that decides
whether the model's answer may be trusted, which is the part that failed in
measurement.
"""
from translate_server import (
    BATCH_PROMPT,
    DEFAULT_STYLE,
    CONTEXT_LINES,
    MERGE_FLOOR,
    MERGE_RATIO,
    context_for,
    OMNIROUTE_API_KEY,
    OMNIROUTE_BASE_URL,
    OMNIROUTE_MODEL,
    aligned_or_none,
    build_body,
    misaligned,
    openai_content,
    parse_numbered,
    parse_ordered,
    resolve_config,
    strip_budget,
)


def test_parse_numbered_reads_dot_and_paren():
    out = parse_numbered("1. một\n2) hai\n3. ba")
    assert out == {1: "một", 2: "hai", 3: "ba"}


def test_parse_numbered_ignores_preamble():
    # Gemma was measured emitting a lead-in outside the requested format.
    out = parse_numbered("Bản dịch:\n1. một\n2. hai")
    assert out == {1: "một", 2: "hai"}


def test_parse_numbered_strips_think_block():
    out = parse_numbered("<think>hmm</think>\n1. một")
    assert out == {1: "một"}


def test_aligned_returns_list_when_every_line_present():
    assert aligned_or_none({1: "a", 2: "b"}, 2) == ["a", "b"]


def test_aligned_returns_none_on_short_answer():
    # The measured failure: 15 sent, fewer returned, rest silently shifted.
    assert aligned_or_none({1: "a", 2: "b"}, 3) is None


def test_aligned_returns_none_on_gap():
    assert aligned_or_none({1: "a", 3: "c"}, 3) is None


def test_openai_content_reads_a_plain_response():
    payload = {"choices": [{"message": {"content": "1. một\n2. hai"}}]}
    assert openai_content(payload) == "1. một\n2. hai"


def test_openai_content_ignores_reasoning():
    # sub_translation routes to a reasoning model, which returns its working in
    # a separate field. Only the answer is the translation.
    payload = {
        "choices": [
            {"message": {"content": "1. một", "reasoning_content": "hmm 2. hai"}}
        ]
    }
    assert openai_content(payload) == "1. một"


def test_openai_content_survives_a_shape_it_does_not_know():
    assert openai_content({"error": "nope"}) == ""
    assert openai_content({"choices": []}) == ""


def test_config_prefers_the_request_over_the_environment():
    # The gateway owns the configuration and sends it down with every batch, so
    # a saved change takes effect on the next batch rather than on a restart.
    got = resolve_config({
        "baseUrl": "http://req:1",
        "model": "req_model",
        "apiKey": "sk-req",
    })
    assert got == ("http://req:1", "req_model", "sk-req")


def test_config_falls_back_to_the_environment():
    # Nothing sent: whatever the process was started with.
    got = resolve_config({})
    assert got == (OMNIROUTE_BASE_URL, OMNIROUTE_MODEL, OMNIROUTE_API_KEY)


def test_config_ignores_blanks_rather_than_taking_them():
    # An empty field is a field the caller did not fill in, not a request to
    # translate against an empty base url.
    got = resolve_config({"baseUrl": "", "model": "", "apiKey": ""})
    assert got == (OMNIROUTE_BASE_URL, OMNIROUTE_MODEL, OMNIROUTE_API_KEY)


def test_batch_request_turns_thinking_off(monkeypatch):
    """The router bills and delays for reasoning we then discard.

    Measured against the real router on a 15-cue batch: with this field the
    call went from 5.1s and 649 completion tokens to 2.5s and 345, and the
    translation was unchanged. The two switches usually reached for first —
    chat_template_kwargs.enable_thinking and a "/no_think" suffix — were both
    accepted and ignored, so this one is load-bearing rather than belt-and-braces.
    """
    import json
    import translate_server

    sent = {}

    class FakeResponse:
        def __enter__(self):
            return self

        def __exit__(self, *_):
            return False

        def read(self):
            return json.dumps(
                {"choices": [{"message": {"content": "1. một"}}]}
            ).encode()

    def fake_urlopen(req, timeout=None):
        sent["payload"] = json.loads(req.data)
        return FakeResponse()

    monkeypatch.setattr(translate_server.urllib.request, "urlopen", fake_urlopen)
    monkeypatch.setattr(translate_server.json, "load", lambda r: json.loads(r.read()))

    translate_server.omniroute_batch(
        ["hello"], [], base_url="http://router", model="m", api_key="k"
    )
    assert sent["payload"]["thinking"] == {"type": "disabled"}
    # Streaming stays off for the same reason it always was: a body of SSE
    # frames is not JSON.
    assert sent["payload"]["stream"] is False


# ---- the per-line time budget -----------------------------------------------
#
# These lines are read aloud over a video, so each has only until the next
# subtitle. A translation that runs long is not trimmed, it is sped up — and
# past about 3x the voice stops being followable, at which point the line is
# dropped. Handing the model the budget moves that from a playback problem to a
# wording one.


def test_build_body_prefixes_each_line_with_its_budget():
    body = build_body(["hello", "world"], [2.4, 1.0])
    assert body == "1. [2.4s] hello\n2. [1.0s] world"


def test_build_body_without_slots_is_the_plain_list():
    # The single-cue retry path knows the text but not always the timing.
    assert build_body(["hello", "world"], None) == "1. hello\n2. world"


def test_build_body_omits_the_budget_when_there_is_none():
    # The last cue of a video has no following cue, so no slot. An empty "[]"
    # would read as a budget of nothing and invite a one-word translation.
    body = build_body(["a", "b", "c"], [2.0, 0, None])
    assert body == "1. [2.0s] a\n2. b\n3. c"


def test_build_body_tolerates_a_short_slot_list():
    assert build_body(["a", "b"], [2.0]) == "1. [2.0s] a\n2. b"


def test_prompt_states_the_budget_rule_and_the_idiom_rule():
    # The budget rule is a format rule and stays in BATCH_PROMPT; the idiom rule
    # is part of the voice and lives in DEFAULT_STYLE, which fills {style} when no
    # style is configured. A prompt that quietly loses either fails in a way no
    # alignment check can see.
    assert "[2.4s]" in BATCH_PROMPT
    assert "NEVER drop information" in BATCH_PROMPT
    assert "{style}" in BATCH_PROMPT
    assert "idioms" in DEFAULT_STYLE.lower()
    # The format rule survives a custom style being substituted in.
    assert "[2.4s]" in BATCH_PROMPT.format(style="bất kỳ", n=1, ctx="", body="1. x")


# ---- the budget must never reach the speakers -------------------------------


def test_strip_budget_removes_a_copied_prefix():
    # Left in place, parse_numbered folds it into the translation and the
    # narrator reads it out: the viewer hears "hai phẩy bốn giây" mid-film.
    assert strip_budget("[2.4s] xin chào") == "xin chào"


def test_strip_budget_tolerates_spacing_and_comma_decimals():
    for line in ("[2.4s] xin chào", "[ 2.4 s ] xin chào",
                 "[2,4s] xin chào", "[2S] xin chào", "[10s]  xin chào"):
        assert strip_budget(line) == "xin chào", line


def test_strip_budget_leaves_real_bracketed_content_alone():
    # Subtitles genuinely open with brackets — speaker labels, sound cues.
    assert strip_budget("[nhạc nền] xin chào") == "[nhạc nền] xin chào"
    assert strip_budget("[2.4] xin chào") == "[2.4] xin chào"
    assert strip_budget("[s] xin chào") == "[s] xin chào"


def test_strip_budget_removes_only_the_leading_one():
    # A duration inside the sentence is content, not a prefix.
    assert strip_budget("[2.4s] chờ [1.0s] nhé") == "chờ [1.0s] nhé"


def test_strip_budget_removes_a_bare_budget_some_models_echo():
    # gemma2:9b (the cold-translation model) drops the brackets and leaves the
    # budget bare at the head of the line: "2.8s Nếu bạn đang xem...". The budget
    # is always written with one decimal, so a leading decimal-second token is
    # the budget and gets read aloud unless it is taken off here too.
    assert strip_budget("2.8s Nếu bạn đang xem") == "Nếu bạn đang xem"
    assert strip_budget("2,6s đợi chút nhé") == "đợi chút nhé"


def test_strip_budget_leaves_real_numbers_that_are_not_a_budget():
    # No 's' after the number, so it is content, not a budget echo.
    assert strip_budget("2.8 triệu người xem") == "2.8 triệu người xem"
    # No decimal, so it is not the budget (build_body always writes one).
    assert strip_budget("5s sau đó tôi về") == "5s sau đó tôi về"


def test_parse_numbered_strips_the_budget_from_every_line():
    out = parse_numbered("1. [2.4s] một\n2. [1.0s] hai")
    assert out == {1: "một", 2: "hai"}


# ---- recovering an answer that labelled lines with the budget ----------------

# gemma2:9b's real answer to a 15-line batch: every line labelled with its time
# budget instead of its sequence number. parse_numbered reads "13" as the line
# number, the numbers are not 1..15, and the batch would be refused.
_GEMMA_BUDGET_LABELLED = """13.7s Trò chơi nếu bạn có đủ xu.
66.8s Ê, thật hay, tui phải nói thật là tui không ngờ, tui có.
7.6s Hãy chờ, Chase, bạn đã từng nghĩ đến việc chiến đấu chống lại thế lực tà ác chưa?
4.5s Chúng ta cần một người chỉ huy, và tui nghĩ bạn có thể làm được.
3.2s Nghe anh ấy, bạn sẽ làm tốt lắm.
17.0s Tôi đang kết nối bạn với chỉ huy của chúng ta.
9.8s Xin chào, Ray, nếu bạn nghe thấy, đây là lúc để mau chóng hành động.
10.0s Quá tuyệt vời.
6.9s Bạn có thể nhìn thấy lời thoại của các nhân vật.
3.5s Rất tuyệt, mình.
2.0s Cái gì thế?
5.5s Vỏ cứng, nóng và phá hủy.
6.9s Được rồi, được rồi, chúng ta bắt đầu thôi.
2.4s Ok, lần đầu tiên này.
5.2s Chết mịa, đây là một trận đấu rất thú vị."""


def test_parse_numbered_cannot_trust_budget_labels():
    # The real symptom: the budget's whole part becomes the "line number".
    parsed = parse_numbered(_GEMMA_BUDGET_LABELLED)
    assert aligned_or_none(parsed, 15) is None


def test_parse_ordered_recovers_budget_labelled_lines():
    out = parse_ordered(_GEMMA_BUDGET_LABELLED, 15)
    assert out is not None
    assert len(out) == 15
    assert out[0] == "Trò chơi nếu bạn có đủ xu."
    assert out[7] == "Quá tuyệt vời."
    assert out[10] == "Cái gì thế?"
    # No budget survives at the head of any recovered line.
    assert not any(re.match(r"^\d+[.,]?\d*\s*s\b", line) for line in out)


def test_parse_ordered_recovers_plain_numbering_too():
    assert parse_ordered("1. một\n2. hai\n3. ba", 3) == ["một", "hai", "ba"]
    assert parse_ordered("1. [2.4s] một\n2. [1.0s] hai", 2) == ["một", "hai"]


def test_parse_ordered_skips_a_lead_in_line():
    # A preamble has no number or budget label, so it is not read as a cue.
    assert parse_ordered("Bản dịch:\n1. một\n2. hai", 2) == ["một", "hai"]


def test_parse_ordered_takes_an_unnumbered_answer_to_a_single_cue():
    # Copied from sub_translation_cold asked for the closing "Thank you." of
    # bWrMAvRtQRE: right, but unnumbered. Refused, it was blank on every pass,
    # and the cold sweep read the blank as an outage and stalled the library.
    assert parse_ordered("Cảm ơn bạn.", 1) == ["Cảm ơn bạn."]
    assert parse_ordered("Bản dịch:\nCảm ơn bạn.", 1) is None
    assert parse_ordered("Cảm ơn.\nCảm ơn bạn.", 2) is None


def test_parse_ordered_refuses_a_wrong_count():
    # A merged or dropped line is not something position can recover.
    assert parse_ordered("13.7s một\n4.5s hai", 3) is None
    assert parse_ordered("1. một\n2. hai\n3. ba\n4. bốn", 3) is None


# ---- alignment of content, not of count -------------------------------------
#
# The cues and answers below are copied from a real pass over _01Sm2lWwgM, where
# the model merged two cues into line 1 and repeated line 2 as line 3 to keep the
# count. Every check that existed at the time passed it.

REAL_CUES = [
    "So, you may or may not know this about me,",
    "but Ive been a huge Pokemon fanatic since the very beginning.",
    "I remember back in 1999 walking into a Best Buy with my dad "
    "and picking up my very first version of Pokemon Blue.",
]

REAL_ANSWER = [
    "Bạn có thể biết hoặc không biết về tôi, nhưng tôi là một fan cuồng "
    "Pokemon từ rất lâu rồi.",
    "Tôi còn nhớ hồi năm 1999, tôi đi vào cửa hàng Best Buy cùng bố và lấy "
    "phiên bản Pokemon Blue đầu tiên của mình.",
    "Tôi còn nhớ hồi năm 1999, tôi đi vào cửa hàng Best Buy cùng bố và lấy "
    "phiên bản Pokemon Blue đầu tiên của mình.",
]


def test_misaligned_catches_the_answer_that_shipped():
    assert misaligned(REAL_CUES, REAL_ANSWER)


def test_misaligned_passes_an_ordinary_batch():
    cues = ["Hello there.", "How are you?", "Fine, thanks."]
    out = ["Chào bạn.", "Bạn khỏe không?", "Mình ổn, cảm ơn."]
    assert misaligned(cues, out) == ""


def test_a_repeat_is_allowed_when_the_cues_repeat_too():
    # The model is not wrong to answer the same line twice for the same words.
    cues = ["Yeah.", "Something else.", "Yeah."]
    out = ["Ừ.", "Chuyện khác.", "Ừ."]
    assert misaligned(cues, out) == ""


def test_a_blank_line_is_not_a_repeat():
    # An untranslated line is absence, and two absences are not a shift.
    cues = ["One.", "Two.", "Three."]
    out = ["Một.", "", ""]
    assert misaligned(cues, out) == ""


def test_a_short_line_may_translate_long():
    # "Yeah." to a full Vietnamese phrase is a ratio of three and is not a merge.
    assert misaligned(["Yeah."], ["Ừ, đúng rồi đấy bạn ạ."]) == ""


# ---- alignment of content: the numbers a line carries ------------------------
#
# The two signatures above both look for the *padding* a shift leaves behind — a
# repeated line, or two cues merged into one over-long line. A model that hands
# back the right number of lines, each the right length, attached to the wrong
# cues leaves no padding at all, and both go blind.
#
# The cues and answers below are copied from a real pass over kXVt4atqMv8,
# narrated on 18 September by the server that already had both signatures. Six
# consecutive cues carried the next cue's words and nothing refused the batch:
# every output line was distinct, and the longest was 54 characters against a
# merge threshold of 122.

ROTATED_CUES = [
    "And of course, it's also worth remembering that with the AirPods 4,",
    "we also got USBC.",
    "So, if you're coming from the three or the twos,",
    "you also get that as an upgrade as well.",
    "And finally, what about any special features that you're getting with the AirPods 5?",
    "Well, if you're upgrading from the AirPods 4,",
    "you now get even better water resistance.",
    "Going from IP54 to IP57,",
]

ROTATED_ANSWER = [
    "Và tất nhiên, cần nhớ rằng với AirPods 4,",
    "Vậy nếu bạn dùng thế hệ 3 hay 2,",
    "bạn cũng được nâng cấp đó.",
    "Cuối cùng, AirPods 5 có những tính năng đặc biệt gì?",
    "Nếu bạn nâng cấp từ AirPods 4,",
    "bạn sẽ có khả năng chống nước tốt hơn.",
    "Chúng tôi cũng nhận được điều đó như một bản nâng cấp.",
    "Từ IP54 lên IP57,",
]


def test_misaligned_catches_a_rotation_with_no_padding():
    assert misaligned(ROTATED_CUES, ROTATED_ANSWER)


def test_the_two_older_signatures_are_blind_to_it():
    # Recorded rather than assumed: this is why a third signature exists. If a
    # later change makes either of these fire, the third is no longer the only
    # thing standing between this batch and the cache.
    seen = {}
    repeated = False
    for i, line in enumerate(ROTATED_ANSWER):
        key = line.strip().casefold()
        first = seen.get(key)
        if first is not None and ROTATED_CUES[first].strip() != ROTATED_CUES[i].strip():
            repeated = True
        seen.setdefault(key, i)
    assert not repeated

    merged = any(
        len(line.strip()) > MERGE_FLOOR + MERGE_RATIO * len(ROTATED_CUES[i].strip())
        for i, line in enumerate(ROTATED_ANSWER)
    )
    assert not merged


def test_a_spelled_out_number_may_be_written_as_a_digit():
    # The whole reason this cannot be "a digit the source does not have": every
    # one of these is a correct translation. "the twos" is 2, "a 6 out of 10" is
    # already digits, and Vietnamese writes them all as digits.
    cues = [
        "So, if you're coming from the three or the twos,",
        "The AirPods 3, however, were about a 6 out of 10.",
        "Let's say they've got a ten out of ten sound quality.",
    ]
    out = [
        "Vậy nếu bạn dùng thế hệ 3 hay 2,",
        "Còn AirPods 3 thì chỉ được khoảng 6 điểm.",
        "Cứ cho là chất lượng âm thanh của chúng là 10 trên 10.",
    ]
    assert misaligned(cues, out) == ""


def test_a_number_the_translator_adds_is_not_a_shift():
    # Nothing nearby carries it either, so there is nothing to have been shifted
    # from. A translator elaborating is not a translator misaligned.
    cues = ["It costs a fortune.", "But it is worth it."]
    out = ["Nó tốn cả gia tài, gấp 3 lần.", "Nhưng đáng đồng tiền."]
    assert misaligned(cues, out) == ""


def test_the_last_line_has_no_next_cue_to_borrow_from():
    cues = ["Here we go.", "It cost 500 dollars."]
    out = ["Bắt đầu nào.", "Nó giá 500 đô."]
    assert misaligned(cues, out) == ""


def test_a_month_name_is_the_number_of_its_month():
    # "starting in July this year" is correctly "bắt đầu từ tháng 7 năm nay",
    # and the cue after it happened to mention 7 as well. Measured across the
    # library, month names were the single largest source of false alarms.
    cues = ["but starting in July this year,", "the average increase has reached 7 to 10%."]
    out = ["nhưng bắt đầu từ tháng 7 năm nay,", "mức tăng trung bình đã lên tới 7 đến 10%."]
    assert misaligned(cues, out) == ""


def test_a_number_written_a_different_way_is_not_borrowed():
    # "how old were you on 911?" is correctly "vào ngày 11/9?" — the digits in
    # the answer are the digits in the question, punctuated for a reader who
    # writes the day first. The next cue saying "nine" is a coincidence.
    cues = ["John, how old were you on 911?",
            "I was a week away from being 8 years old and I was nine."]
    out = ["John, bạn bao nhiêu tuổi vào ngày 11/9?",
           "Tôi còn một tuần nữa sẽ tròn 8 tuổi, hay là tôi đã 9 tuổi."]
    assert misaligned(cues, out) == ""


def test_a_borrowed_number_is_still_caught_when_nothing_explains_it():
    # The shape that must survive both excuses above: the line names a thing
    # from the cue after it and its own cue has no number in any form.
    cues = ["It actually found a security loophole and called it out.",
            "This is a P1 loophole."]
    out = ["Đây là một lỗ hổng P1.",
           "Nó cho bạn một prompt để dán vào agent."]
    assert misaligned(cues, out)


# ---- what a single-cue retry is allowed to see ------------------------------
#
# The retry exists to remove the ordering a batch can get wrong. It was also
# removing the lines around each cue, and those are two different things.
# Measured against the running router on one real line, with and without:
#
#   "So, if you're coming from the three or the twos,"
#     alone    -> "Vậy nếu bạn đến từ đường ba hoặc đường hai,"
#     with 3   -> "Vậy nếu bạn đang dùng thế hệ ba hay hai thì"
#
# "đường ba" is road number three. Nothing in the line says these are AirPods.


def test_context_for_the_first_cue_is_what_the_caller_sent():
    ctx = ["one", "two", "three"]
    assert context_for(ctx, ["a", "b"], 0) == ["one", "two", "three"]


def test_context_for_a_later_cue_slides_onto_the_batch():
    # The cue's real neighbours are the ones in front of it in this batch.
    ctx = ["one", "two", "three"]
    assert context_for(ctx, ["a", "b", "c"], 2) == ["three", "a", "b"]


def test_context_for_holds_its_depth():
    assert len(context_for([], list("abcdefgh"), 7)) == CONTEXT_LINES


def test_context_for_works_when_the_caller_sent_none():
    # The first batch of a video has no preceding lines, and the cues in front
    # of this one are still its context.
    assert context_for([], ["a", "b", "c"], 2) == ["a", "b"]


def test_the_retry_keeps_the_context(monkeypatch):
    """The fallback must not translate each line in a vacuum.

    Alignment is what the retry removes; the surrounding lines are not part of
    that. A context line is marked "do NOT translate" and is not counted, so it
    cannot reintroduce the shift the retry exists to escape.
    """
    import asyncio

    import translate_server

    calls = []

    def fake(cues, context, *a, **k):
        calls.append((list(cues), list(context)))
        return None if len(cues) > 1 else ["vi"]

    monkeypatch.setattr(translate_server, "omniroute_batch", fake)

    class FakeRequest:
        async def json(self):
            return {"cues": ["a", "b", "c"], "context": ["x", "y", "z"],
                    "slots": [1.0, 1.0, 1.0]}

    asyncio.run(translate_server.translate_batch(FakeRequest()))

    assert calls[0] == (["a", "b", "c"], ["x", "y", "z"])   # the batch
    assert calls[1] == (["a"], ["x", "y", "z"])             # then one at a time
    assert calls[2] == (["b"], ["y", "z", "a"])
    assert calls[3] == (["c"], ["z", "a", "b"])


# ---- the event loop is not held by a slow batch --------------------------------
#
# omniroute_batch is blocking (urllib). The handler offloads it to a thread so a
# slow cold batch on one backend cannot stall a hot batch on another. The fakes
# below block the calling thread exactly as urllib would. The assertions use
# thread rendezvous, not wall-clock thresholds, so they do not flake: a handler
# that ran the call on the event loop makes the rendezvous time out instead.

RENDEZVOUS_TIMEOUT = 3.0


class _Req:
    def __init__(self, cues):
        self._body = {"cues": cues}

    async def json(self):
        return self._body


def _decode(resp):
    import json as _json

    return _json.loads(resp.body)


def test_two_batches_in_flight_overlap(monkeypatch):
    """A cold batch and a hot batch are inside omniroute_batch at the same time.

    Each fake waits at a two-party barrier. Only if both calls are running
    concurrently does either get through; serialised on one thread the first one
    waits out the timeout and the barrier breaks.
    """
    import asyncio
    import threading

    import translate_server

    barrier = threading.Barrier(2, timeout=RENDEZVOUS_TIMEOUT)
    outcomes = {}

    def fake(cues, *a, **k):
        try:
            barrier.wait()
            outcomes[cues[0]] = "met"
        except threading.BrokenBarrierError:
            outcomes[cues[0]] = "serialised"
        return [f"vi:{c}" for c in cues]

    monkeypatch.setattr(translate_server, "omniroute_batch", fake)

    async def both():
        return await asyncio.gather(
            translate_server.translate_batch(_Req(["cold"])),
            translate_server.translate_batch(_Req(["hot"])),
        )

    cold, hot = asyncio.run(both())

    assert outcomes == {"cold": "met", "hot": "met"}
    assert _decode(cold)["translations"] == ["vi:cold"]
    assert _decode(hot)["translations"] == ["vi:hot"]


def test_a_fast_batch_returns_while_a_slow_one_is_still_running(monkeypatch):
    """The hot batch finishes before the cold one is released.

    The cold fake blocks until the hot fake runs. If the cold call held the event
    loop, the hot handler would never start and cold would time out unreleased.
    """
    import asyncio
    import threading

    import translate_server

    hot_done = threading.Event()
    cold_saw_hot_finish = []

    def fake(cues, *a, **k):
        if cues == ["cold"]:
            cold_saw_hot_finish.append(hot_done.wait(RENDEZVOUS_TIMEOUT))
        else:
            hot_done.set()
        return [f"vi:{c}" for c in cues]

    monkeypatch.setattr(translate_server, "omniroute_batch", fake)

    async def both():
        # The cold request is sent first, as in production.
        cold = asyncio.ensure_future(translate_server.translate_batch(_Req(["cold"])))
        await asyncio.sleep(0.05)
        hot = await translate_server.translate_batch(_Req(["hot"]))
        assert not cold.done(), "cold must still be in flight when hot returns"
        return await cold, hot

    cold, hot = asyncio.run(both())

    assert cold_saw_hot_finish == [True]
    assert _decode(hot)["translations"] == ["vi:hot"]
    assert _decode(cold)["translations"] == ["vi:cold"]


def test_the_event_loop_keeps_ticking_during_a_blocking_batch(monkeypatch):
    """Direct evidence the loop is free: a coroutine on it keeps getting turns."""
    import asyncio
    import time

    import translate_server

    def slow(cues, *a, **k):
        time.sleep(0.3)  # blocks its thread, as urlopen does
        return ["vi"] * len(cues)

    monkeypatch.setattr(translate_server, "omniroute_batch", slow)

    async def run():
        ticks = 0

        async def ticker():
            nonlocal ticks
            while True:
                await asyncio.sleep(0.01)
                ticks += 1

        t = asyncio.ensure_future(ticker())
        await translate_server.translate_batch(_Req(["a"]))
        t.cancel()
        return ticks

    # 0.3s of blocking leaves room for dozens of 10ms ticks; a held loop gives ~0.
    assert asyncio.run(run()) >= 10


def test_the_per_cue_retry_also_leaves_the_loop_free(monkeypatch):
    """The fallback path calls omniroute_batch once per cue; each is offloaded."""
    import asyncio
    import threading

    import translate_server

    barrier = threading.Barrier(2, timeout=RENDEZVOUS_TIMEOUT)
    met = []

    def fake(cues, *a, **k):
        if len(cues) > 1:
            return None  # the batch is refused, so the handler retries per cue
        if cues == ["a"]:
            try:
                barrier.wait()
                met.append(True)
            except threading.BrokenBarrierError:
                met.append(False)
        return [f"vi:{c}" for c in cues]

    monkeypatch.setattr(translate_server, "omniroute_batch", fake)

    async def run():
        async def other():
            # A second request whose single call rendezvouses with the retry.
            await asyncio.sleep(0.05)
            try:
                await asyncio.get_running_loop().run_in_executor(None, barrier.wait)
            except threading.BrokenBarrierError:
                met.append(False)

        o = asyncio.ensure_future(other())
        resp = await translate_server.translate_batch(_Req(["a", "b"]))
        await o
        return resp

    resp = asyncio.run(run())
    payload = _decode(resp)
    assert payload["fell_back"] is True
    assert payload["translations"] == ["vi:a", "vi:b"]
    assert met == [True]


def test_a_failed_single_in_the_retry_is_an_empty_line_not_a_crash(monkeypatch):
    import asyncio

    import translate_server

    def fake(cues, *a, **k):
        if len(cues) > 1:
            return None
        return None if cues == ["b"] else ["vi:" + cues[0]]

    monkeypatch.setattr(translate_server, "omniroute_batch", fake)
    payload = _decode(asyncio.run(translate_server.translate_batch(_Req(["a", "b", "c"]))))
    assert payload["translations"] == ["vi:a", "", "vi:c"]
    assert payload["fell_back"] is True


# ---- a line in another script -------------------------------------------------
#
# qwen3:8b, measured on 270 lines of real cues, wrote Chinese inside 4 of them
# ("việc tự曝 mình"), and gemma3:4b leaked a Thai syllable. The Vietnamese voice
# cannot say either, and no alignment check sees it: the line is in its place
# and the right length.

def _answering(monkeypatch, answer):
    import translate_server

    monkeypatch.setattr(
        translate_server, "_post_chat",
        lambda url, payload, key: {"choices": [{"message": {"content": answer}}]},
    )
    return translate_server


def test_a_batch_with_a_line_in_another_script_is_refused(monkeypatch):
    ts = _answering(monkeypatch, "1. Việc tự曝 mình rất rủi ro.\n2. Đúng vậy.")
    out = ts.omniroute_batch(["Exposing yourself is risky.", "Yeah."], [],
                             base_url="http://router", model="m", api_key="k")
    assert out is None


def test_a_single_cue_in_another_script_is_refused(monkeypatch):
    ts = _answering(monkeypatch, "1. Sao tao lại mua cái nàyวะ?")
    out = ts.omniroute_batch(["Why did I buy this?"], [],
                             base_url="http://router", model="m", api_key="k")
    assert out is None


def test_fullwidth_punctuation_is_not_another_script(monkeypatch):
    ts = _answering(monkeypatch, "1. Thật hả？Không đùa chứ，bạn.\n2. Ừ。")
    out = ts.omniroute_batch(["Really? No kidding, man.", "Yeah."], [],
                             base_url="http://router", model="m", api_key="k")
    assert out == ["Thật hả？Không đùa chứ，bạn.", "Ừ。"]


def test_vietnamese_with_latin_names_is_kept(monkeypatch):
    ts = _answering(monkeypatch, "1. GPT-5.6 Soul giá 19,10 đô.\n2. Tiếp theo là test MacBook Pro.")
    out = ts.omniroute_batch(["GPT 5.6 Soul came in at $19.10.", "Next is the MacBook Pro test."], [],
                             base_url="http://router", model="m", api_key="k")
    assert out == ["GPT-5.6 Soul giá 19,10 đô.", "Tiếp theo là test MacBook Pro."]


def test_tech_terms_stay_in_english_whatever_the_style(monkeypatch):
    import translate_server

    sent = []

    def fake(url, payload, key):
        sent.append(payload["messages"][-1]["content"])
        return {"choices": [{"message": {"content": "1. Dùng một agent."}}]}

    monkeypatch.setattr(translate_server, "_post_chat", fake)
    for style in ("", "Style:\n- Formal, polite Vietnamese."):
        translate_server.omniroute_batch(["Use an agent."], [], base_url="http://router",
                                         model="m", api_key="k", style=style)
    assert len(sent) == 2
    for prompt in sent:
        assert "agent, agentic, harness, frontier model" in prompt
        assert "Names stay as they are" in prompt


def _one_cue(monkeypatch, source, answer):
    import translate_server

    def fake(url, payload, key):
        return {"choices": [{"message": {"content": "1. " + answer}}]}

    monkeypatch.setattr(translate_server, "_post_chat", fake)
    return translate_server.omniroute_batch([source], [], base_url="http://router",
                                            model="m", api_key="k")


def test_a_line_handed_back_in_english_is_refused(monkeypatch):
    # qwen3:8b answered a whole batch with its own English lines.
    line = "It took quite a while; he left it from morning until afternoon."
    assert _one_cue(monkeypatch, line, line) is None


def test_a_short_line_kept_as_written_is_a_translation(monkeypatch):
    assert _one_cue(monkeypatch, "and Kimmy K3.", "and Kimmy K3.") == ["and Kimmy K3."]


def test_a_leaked_no_think_switch_is_cut_from_the_line(monkeypatch):
    # The switch sits in qwen3's template on .122, and it was copied into a line.
    assert _one_cue(monkeypatch, 'And we\'d be like, "Yeah,', 'Và tụi mình sẽ nói "Đúng vậy, /no_think"') \
        == ['Và tụi mình sẽ nói "Đúng vậy,"']


def test_a_switch_after_a_trailing_comma_is_cut_and_the_line_kept(monkeypatch):
    # Reported 2026-12-08: qwen3 answered this cue the same way every time, and
    # refusing it left the line blank and stopped the background sweep for good.
    assert _one_cue(monkeypatch, "WHEN YOU TALK TO VOTERS, YES,",
                    "[2.5s] Khi bạn nói chuyện với cử tri, có, /no_think") \
        == ["Khi bạn nói chuyện với cử tri, có,"]


def test_a_line_that_is_only_the_switch_is_refused(monkeypatch):
    assert _one_cue(monkeypatch, "Right.", "/no_think") is None


def _batch_against(monkeypatch, answer):
    import asyncio

    import translate_server

    def fake(url, payload, key):
        return None if answer is None else {"choices": [{"message": {"content": answer}}]}

    monkeypatch.setattr(translate_server, "_post_chat", fake)
    monkeypatch.setattr(translate_server, "OMNIROUTE_BASE_URL", "http://router")
    return _decode(asyncio.run(translate_server.translate_batch(_Req(["One two three four."]))))


def test_a_line_the_model_refused_is_answered_blank(monkeypatch):
    # The router answered, so the blank is the model's final word on the line:
    # the cold sweep must not read it as the service being down.
    payload = _batch_against(monkeypatch, "1. One two three four.")
    assert payload["translations"] == [""]
    assert payload["answered"] is True


def test_a_router_that_never_answered_is_not_answered(monkeypatch):
    payload = _batch_against(monkeypatch, None)
    assert payload["translations"] == [""]
    assert payload["answered"] is False
