# Agent search v2 — plan (2026-12-20)

Status: requirements settled with the household by interview (2026-12-20).
Reviewed by an independent reviewer (2026-12-20, verdict go-with-changes);
the changes are adopted in **Review changes** at the end and override the
sections above where they disagree. To be reviewed by an independent reviewer, then built end to end
without further questions to the household.

## Goal

The phone's search agent (`POST /api/agent/search`, the app's AgentOverlay)
answers what was meant, from what really exists, and says why — the way the
household's meeting-note chat answers from retrieved notes. Today it does the
opposite: one model call guesses search words and even song names, the server
searches blindly with them, and the model never sees a single result. The
2026-12-20 logs show the cost:

- "ý là ca sĩ ở Us hot nổi tiếng 2026" → the model planned "US pop hits 2026",
  the server answered with **Vietnam's** chart (fixed 11:13 as a patch:
  `marketOf`), and "list đó ở vn mà nhỉ" was then read as "wants Vietnamese".
- "keywork mày search là gì" → an invented answer: the history does not hold
  what was searched.
- Playlists: 11 of 12 model-named songs paired with the wrong singer; patch
  rules (singer match, 10K view floor, 100K any-singer, mix flags) pile up in
  `agent_search.go`.
- Library search is literal word matching (tsvector + `unaccent`), so
  `fitPlan` carries more patches (all content words, `misreadsAccents`).

What the household will notice (unchanged elsewhere: overlay, chips, mic,
playlist block with Play all / Save, sideways cards, films, X, follow-ups):

- A grey line at once ("mình đang tìm…"), then the real answer **streamed word
  by word, written after the results were seen**, with small tappable ①②③ that
  match numbers on the cards. Cards appear **once**, never shown then removed.
- When nothing fits, it says so and shows the nearest few.
- "video nào nói về X" finds what was **said** in library videos and opens the
  video **at that second**.
- Top videos / top films / top channels and time ranges ("tuần này",
  "tháng trước", "năm 2024", "thập niên 90").
- Later, plugins: weather, lunar calendar, power cuts, news, Home Assistant.
- The conversation is **always remembered**, per profile, across app restarts.

## Decisions (asked and answered, 2026-12-20)

| | decision |
|---|---|
| Core | **The model picks from real results.** Sources become **tools** in a registry (xiaozhi's pattern). Call 1: the model writes a quick line and calls tools (native OpenAI tool calling). Call 2: the model sees the numbered real candidates and writes the answer, streamed, choosing and ordering the cards. Two model calls, as today. |
| Latency | **+1–2 s** for the cards is acceptable; the quick line stays as fast as today (~1–2 s). |
| Streaming | **Yes**, answer streamed with tappable numbers (①) matching numbered cards (meeting note's `[n]`). |
| While waiting | Grey quick line + a card-shaped placeholder; then the streamed answer replaces the grey line; cards land once. |
| Nothing fits | Say so plainly + show the nearest few. |
| Song names | Keep the "name songs" idea **only as candidates** (now arguments of a tool, no separate model call); call 2 decides what enters a playlist. Drop the singer / view-floor / mix patch rules. Keep cheap certain filters: karaoke, beat, the named artist. |
| Scope of picking | find, playlist, films, top videos, top films, top channels, with time ranges. |
| Top video | By the wording: "hot / nhiều view" → YouTube (+ chart for music) in the range, by views; "nhà mình / tao hay xem" → this profile's history. |
| Top films | Plex, ranked by IMDb / Rotten Tomatoes / TMDb scores, filtered by genre / year / range. |
| Top channels | By the wording: "kênh về X hay nhất" → YouTube channel search by topic; "kênh tao hay xem" → history + subscriptions. Needs a **channel card** in the app. |
| Time ranges | **Every source**: YouTube by upload date, library by published date, history by watched date, Plex by release year or date added. "Thập niên 90" is a release era, not an upload date. |
| Top display | A **vertical ranked list** (1, 2, 3…, like the Charts page). |
| Context | Every turn records the tool calls with their arguments, the numbered cards shown, and the answer. The model reads the **last 10 turns in full**. |
| Memory | **Always remember**: the conversation is stored on the gateway **per profile**, survives app restarts and other devices; no auto reset, no "new chat" button. A cap of a few hundred turns. |
| Embeddings | **pgvector** in the existing Postgres. A local multilingual embedding sidecar (lazy load, idle unload). **Video info** (title, channel, description head; ~130K catalogue videos) → library becomes **hybrid search** (existing full-text + vectors, blended like meeting note). **Transcripts** (~7,050 original subtitle files, skip `vi-mt` machine translations; ~22M words ≈ 110K chunks) → a "what was said" tool; a card opens the video at the matched second. Backfill niced in the background, then incremental. Model chosen by a bake-off. |
| Plugins | **MCP client** in the gateway, servers listed in a JSON file on the Mac (like xiaozhi's `.mcp_server_settings.json`); secrets stay there, never sent to the app. First plugins: weather, lunar calendar, power cuts, news (wrapped as one MCP server in `robot-esp32/services`, beside the existing HTTP services), and **Home Assistant's own MCP server**. Read-only tools run at once; side-effect tools need an **in-chat confirm** ([Làm] [Thôi]). The agent stays video-first: plugins enrich searches ("trời mưa nghe gì" reads the real weather) and answer short facts. xiaozhi keeps its own plugins for now. |
| Thinking | **Measure A/B** (call 1 and call 2, thinking on/off) on the recorded sessions; decide by accuracy and seconds. |
| Platforms | Phone only (TV later reuses the gateway). |
| Order | Phase 1 (core + embeddings + transcripts + memory), Phase 2 (top + ranges), Phase 3 (channels), Phase 4 (MCP plugins). An IPA after each phase. No questions to the household in between. |

## Facts verified before planning (2026-12-20)

- **Native tool calling works through the `video_search` combo**: Haiku 5.5
  answered `content` (a Vietnamese line) + `tool_calls`
  (`music_chart {"market":"us"}`) in 1.05–1.52 s with `thinking: disabled`
  (`toolcall_probe.py`, two runs). The DeepSeek fallback's tool calling is
  **not** verified (cannot force a fallback); see Risks.
- OmniRoute must be sent `stream: false` for JSON answers and streams SSE when
  `stream: true` (meeting note's `server.js` streams through it).
- `pgvector`: Homebrew's bottle (1.0.0) ships only for PostgreSQL 18/19, not
  the running 17.10. **0.8.1 was built from source** (`/Volumes/Data2/dev/src/pgvector`,
  `make PG_CONFIG=/opt/homebrew/opt/postgresql@17/bin/pg_config install`) and
  proved in a throwaway database. Not yet created in `localyoutube`.
- `.venv-embed` (torch 2.16, sentence-transformers 6.3) exists in the repo root.
- `github.com/modelcontextprotocol/go-sdk` exists, latest **v1.9.1** (module
  proxy). Its exact client API is to be read from the module before use.
- `buf` and `protoc` are installed (catalog RPC changes are generated).
- Catalogue: 129,963 `kind='youtube'` videos; library search =
  `search_tsv @@ websearch_to_tsquery('simple', unaccent(q))` + channel ILIKE
  (`services/catalog/internal/adapter/postgres/repository.go:205`).
- Subtitles: `catalog.subtitles` (7,110 tracks, 6,727 videos: en 4,756, vi
  1,887); files at `$MEDIA_ROOT/<id>/<file>.<lang>.vtt` (`MEDIA_ROOT` defaults
  to `/Volumes/Data2/Youtube`); 11,588 `.vtt` on disk incl. 4,536 `vi-mt`.
- Data2: 298 GiB free.
- Plex films carry IMDb / RT critics / RT audience / TMDb ratings, year,
  `AddedAt` (`internal/plex/plex.go`).
- The app opens a video through `openVideo(id, queue)` → `WatchSession`; there
  is no start-position field yet (the app's "no default on a rare flag" rule
  applies to a new one).
- The gateway keeps its own state as JSON under `data/` (`plex.json`,
  `agent-config.json`, …); `data/` is gitignored.

## Architecture

### Data shapes (gateway, `services/gateway/internal/api`)

```go
// A tool the model may call. Built per request (tools read the profile).
type agentTool interface {
    name() string
    schema() toolSchema              // OpenAI function schema
    effect() toolEffect              // readOnly | needsConfirm
    run(ctx context.Context, args json.RawMessage) (toolResult, error)
}

type toolResult struct {
    Cards []agentCard // candidates (videos, films, channels)
    Text  string      // facts for the model (weather, an answer from the web, "no such channel")
}

// One turn of the stored conversation.
type agentTurn struct {
    At       time.Time
    Question string
    Status   string        // the quick line
    Calls    []toolCallRec // name + arguments, in order
    Shown    []agentCard   // the cards shown, in display order (① = Shown[0])
    Answer   string        // the streamed answer as finally written
    Kind     string        // videos | playlist | films | top | channels | chat | news
    Title    string        // a playlist's name
}
```

`agentCard` gains `StartSeconds float64` (a transcript match) and a channel
variant (Phase 3).

### The loop (`runAgent` rewritten)

1. Load the profile's conversation (last 10 turns).
2. **Call 1** (`stream:false`, tools = registry, `tool_choice:auto`): system
   prompt (role, Vietnamese friend voice, today's date, the household's taste,
   how to use tools; keeps the useful rules of today's prompt: market, years,
   lengths, "the shown videos are numbered, use `shown_videos`") + history +
   question. Emit `status` with `content` at once.
   - No tool call → a chat turn: the content is the answer; done.
3. Run every tool call in parallel under `agentSourceBudget`; each result
   passes the cheap certain filters (karaoke, beat, named artist, year named
   in title); a failed tool becomes `Text: "<tool> failed"`, never a crash.
4. Number the candidates 1..N (merged, deduped by id and by title+channel,
   capped at 60), one compact line each:
   `7. <title> — <channel> · 29.6M views · 4m50 · 2025-12 · youtube`
   (+ `at 12:34 "<snippet>"` for transcripts, + scores for films).
5. **Call 2** (`stream:true`, no tools): answer prompt + history + question +
   candidates + tool texts. The model writes, in this order:
   ```
   KIND: playlist
   TITLE: Bolero hải ngoại
   PICKS: 7 3 12 1 …
   <the answer, citing candidates as [7], [3] …>
   ```
   The gateway parses the header lines as they stream, emits **one** `cards`
   event (the picks, renumbered 1..k in display order), then `answer` deltas
   with `[7]` rewritten to the display number (`⟦1⟧` on the wire), then `done`.
6. Store the turn; respond `done` with kind, playlist title, open id.

Fallbacks: call 1 fails → today's v1 "question as typed" search (kept as a
tool sequence: `search_youtube(question)` + `search_library(question)`); call 2
fails or exceeds 6 s before PICKS → cards = the deterministic merge (today's
`answerCards`) and the grey line stays as the answer. A malformed PICKS
(unknown numbers) drops those numbers.

### Tools (Phase 1)

| tool | args | source |
|---|---|---|
| `search_youtube` | query, order (relevant/popular/recent), min/max minutes, period (Phase 2) | ingest flat search (as today) |
| `search_library` | query | catalog **hybrid** search (Phase 1C) |
| `search_transcripts` | query | transcript chunks (Phase 1D) |
| `music_chart` | market (vn/us/global), chart (songs/videos) | charts cache |
| `search_songs` | songs: ["Title - Singer", …] (≤12) | one YouTube search each, best match per song (replaces the `songs` model call) |
| `search_films` | query, genre, like, new, vietnamese, max_minutes (2026-12-22) | Plex; every card says where the asker is in it |
| `continue_watching` | who (me, a member, everyone), max_minutes (2026-12-22) | Plex states + catalog history: half watched, next and new episodes, next YouTube part, within 15 days |
| `stop_reminding` | title (2026-12-22) | marks the film, the whole show or the video watched |
| `watch_history` | period (Phase 2) | catalog history |
| `channel_videos` | channel, order | as today |
| `web_search` | query | OmniRoute search → text |
| `shown_videos` | turn (default last), order (popular/recent/shortest/longest), pick [n] | the stored conversation; sorted **by the server** (Haiku miscounted 6.1M > 29.6M) |

### Wire (NDJSON, `POST /api/agent/search`)

The app now sends only `{question}`; the gateway owns the history.

| event | fields |
|---|---|
| `status` | text |
| `cards` | cards (numbered by order), kind, title |
| `answer` | delta (text with `⟦n⟧` markers) |
| `fact` | as today |
| `confirm` (Phase 4) | id, text |
| `done` | kind, openId, playlistTitle, moreQuery, fallback |

New: `GET /api/agent/conversation` → the profile's turns (for the overlay on
open). `POST /api/agent/confirm {id, ok}` (Phase 4).

Conversation storage: `data/agent/conversations/<profile>.json`, written
atomically (temp + rename), capped at 300 turns, one mutex per profile.
Chosen over a Postgres table: the gateway owns no database connection today
(it reaches Postgres only through the catalog RPC), and this is gateway state
like `plex.json`.

### Embeddings (Phase 1C/1D)

- `brew install pgvector`; catalog migration: `CREATE EXTENSION IF NOT EXISTS
  vector;` and
  - `catalog.video_vectors(video_id PK → videos, model, source_hash, embedding vector(D), updated_at)` + HNSW (cosine);
  - `catalog.transcript_chunks(video_id, language, start_seconds, end_seconds, text, model, embedding vector(D))` + HNSW, PK (video_id, language, start_seconds).
- Sidecar `services/embed/embed_server.py` (same venv approach as
  `translate_server.py`; sentence-transformers): `POST /embed {texts, kind:
  query|passage}` → vectors; lazy load, unload after 10 min idle; started by
  `scripts/boot.sh`. A background worker in the same process, niced, batch
  64, one thread pool ≤ 4: every 5 min embeds videos whose `source_hash`
  (title+channel+description[:300]) changed or is missing, and chunks subtitle
  tracks not yet chunked (originals only; skip `*-mt`, `vi-x-mt`, `film.*`).
- VTT chunker: strip timing tags, collapse rolling-caption repeats, windows of
  ~200 words or ~60 s, 20% overlap, keep the window's start second.
- Model bake-off: `intfloat/multilingual-e5-small` (384 d) vs `BAAI/bge-m3`
  (1024 d) on ~20 real questions (Vietnamese + English, music + "nói về");
  pick by hits@5 and embedding throughput; `D` follows the winner.
- Hybrid library search: new catalog RPC `HybridSearchVideos(query,
  query_vector, limit)`: top 200 by `ts_rank`, top 200 by cosine, union,
  min-max normalise each score, blend 50/50 (meeting note's `retrieve()`),
  `media_state = READY` as today's tiebreak. The gateway embeds the query
  through the sidecar (timeout 800 ms; failure → full-text only).
- Transcript search: top 40 chunks by cosine, grouped per video (best chunk
  wins), at most 10 videos, each card `StartSeconds` = chunk start.

### App (KMP)

- `AgentEvent`: `Status(text)`, `Cards(cards, kind, title)`, `AnswerDelta`,
  existing `Fact`, `Done`; `AgentCard.OfVideo.startSeconds`.
- `AgentRepository.conversation()` loads the stored turns when the overlay
  opens; `AgentViewModel` no longer builds or sends history.
- Overlay: grey status line + placeholder; answer text with inline numbered
  chips (tappable → open that card's video); number badge on each card;
  a transcript card shows "▶ 12:34" and opens there (`WatchSession.startAtSeconds`,
  no default); ranked vertical list for `top` (Phase 2); channel row (Phase 3);
  confirm row (Phase 4).
- Tests: DTO mapping from captured gateway lines, ViewModel branches, previews.

## Phases and units

Each unit ends in a check; nothing moves on until it is green. Red-first tests
for every behaviour change. Live checks against the running gateway on :8180
(restart only when `GET /api/cast/sessions` is `[]`). Replays: the 08:42
bolero session, the 11:08 US/VN session, `earlier_loop`, playlist floors.

### Phase 1 — the core

- **1A Tool registry + two-call loop** (gateway). Registry, tools wrapping
  today's sources, call 1 with tools, candidate numbering, call 2 (non-stream
  first), header parsing, fallbacks. Delete `fitPlan`'s patch rules, the
  `songs` model call, `namedSongs`' singer/floor logic, mix flags.
  Check: unit tests with a fake chat client that returns tool calls and a
  scripted answer; replays: US session answers from the US chart and states
  what it searched; bolero playlist has no compilation unless few songs exist;
  "bài nào view cao nhất" picks 29.6M from the shown list.
- **1B Stream + numbers + stored conversation** (gateway + app). SSE parse of
  call 2, `answer` deltas, `⟦n⟧` markers, `GET /api/agent/conversation`,
  per-profile store, app rendering. Check: status ≤ 2.5 s, cards ≤ status +
  2 s on the replays (median of 3); app tests; simulator screenshots of the
  streamed answer, numbered chips, a tap opening the right card.
- **1C pgvector + video vectors + hybrid library** (infra + catalog +
  sidecar). Bake-off, migration, sidecar, backfill (measure time), RPC,
  gateway tool. Check: "nhạc buồn ngày mưa" / "review iphone" library hits
  before/after; backfill progress counts; RAM of the sidecar idle vs busy.
- **1D Transcripts** (sidecar + catalog + gateway + app). Chunker tests on
  real VTTs (rolling repeats collapsed), backfill, `search_transcripts`, card
  at second. Check: 10 hand-written "video nào nói về …" questions against
  known videos (hits@3), a tap opens at the second on the simulator.
- **1E Thinking A/B**. Same replays with thinking on (budget 1024, temperature
  unset) for call 1, call 2, both. Report accuracy table + seconds; keep the
  winner within the +2 s budget.
- **1F Release** — verification command, IPA `agent-v2-1`, memory, changelog
  notes in both repos (uncommitted unless the household asks).

### Phase 2 — top and time ranges

- `period` / `from` / `to` on `search_youtube` (YouTube's own upload-date
  filter via a results URL `sp=` parameter through yt-dlp — **verify first**;
  fallback: wider search + filter by `publishedAt`), `search_library`,
  `watch_history` (history with watched-at range — check the catalog RPC;
  add one if missing), `search_films` (year / added).
- `top_films(genre, years, order)` from Plex scores; `most_watched(period)`
  from history.
- `KIND: top` → app ranked list. Check: replays of "top video tuần này",
  "top phim hành động", "nhạc thập niên 90", "phim mới thêm tháng này".

### Phase 3 — channels

- `search_channels(topic)` (yt-dlp channel search + subscriber counts —
  **verify first**; fallback: channels of the top videos for the topic,
  ranked by views), `my_channels(period)` (history + subscriptions).
- App `AgentCard.OfChannel` + row + opening the Channel route. Check: replays
  "kênh nấu ăn hay nhất", "kênh tao hay xem".

### Phase 4 — MCP plugins

- Gateway MCP client (go-sdk v1.9.1), config `data/agent-plugins.json`:
  `{servers: {name: {url | command+args, headersFile?, readOnly: [...],
  enabled}}}`; a header's secret read from a file path, never copied.
  Tools namespaced `<server>.<tool>`; default effect `needsConfirm` unless
  listed `readOnly`.
- `robot-esp32/services/household_mcp.py`: one MCP server (Python `mcp`
  package — verify in the services venv) exposing weather, lunar, power cuts,
  news by calling the existing HTTP services; started like the others.
- Home Assistant: its MCP endpoint `http://10.25.113.113:8123/api/mcp`, token
  read from `~/.claude/.ha-secrets` via `headersFile` (never printed, never
  copied into the repo).
- Confirm flow: `confirm` event → app row [Làm] [Thôi] → `POST
  /api/agent/confirm`; nothing with an effect runs without it.
- Check: "mai mấy âm", "chiều nay mưa không", "trời mưa nghe gì" (weather
  enriches the search), "đèn phòng khách đang bật không" (read), "tắt đèn
  phòng khách" (confirm shown; **not executed** in tests — the speakers and
  lights are real).

## Risks and what was chosen

- **DeepSeek fallback and tools**: if the combo falls back to a model without
  tool support, call 1 returns no tool calls; that is treated as "search the
  question as typed" (step 2 fallback), never as a chat turn, when the
  question is not small talk (cheap check: the quick line is not the whole
  answer when call 1 had tools available and the message has search words).
- **Call 2 format drift** (no PICKS line): fallback to the deterministic
  merge; a test fixes the parser on the drifts seen.
- **Latency**: two calls in series + tools ≈ today's +1–2 s; measured in 1B.
  If over budget: smaller candidate lines, cap 40, thinking off.
- **Prompt size**: 10 full turns × ~1.5K tokens + 60 candidates ≈ 20K tokens
  per call 2; acceptable for Haiku; measured.
- **Embedding load** on the Mac: niced, ≤ 4 threads, lazy model; the backfill
  runs once; RAM measured idle and busy (mac-services-ram history).
- **YouTube bot checks**: no new per-video YouTube requests (transcripts come
  only from subtitles already on disk; channel/date filters are listing
  calls, one per question).
- **Rollback**: `data/agent-config.json` `"pipeline": "v1" | "v2"` until
  Phase 1 is accepted on the phone, then v1 code is deleted.

## Out of scope

TV agent search; switching xiaozhi to the MCP plugins; a "new chat" button;
token-level streaming of the quick line; embeddings of YouTube results not in
the catalogue.

## Review changes (adopted 2026-12-20, override the sections above)

1. **The sidecar is stateless** (`services/embed_server.py`, `POST /embed
   {texts, kind}`, `GET /health`), like `translate_server.py`, started from
   `scripts/dev.sh` on **:8188** with the busy-port and status entries. The
   **catalog (Go)** owns the chunker, the backfill and the incremental pass
   (a goroutine, niced by batch size and pauses), resolves media through
   `internal/mediaroot`, calls `/embed` and writes the vectors. The catalog
   also embeds the query inside `HybridSearchVideos` / `SearchTranscripts`:
   the gateway sends text only. Model prefixes (`query:` / `passage:`) are the
   sidecar's.
2. **pgvector**: `CREATE EXTENSION IF NOT EXISTS vector;` goes in
   `db/bootstrap.sql` (superuser); the migration uses `public.vector(D)` and
   `OPERATOR(public.<=>)`, with the apply order and role written at its top.
3. **v1 is snapshotted** before each phase (`/Volumes/Data2/dev/snapshots/`,
   tarball of untracked files + `git diff`, both repos). v1 stays compiling
   while the flag exists.
4. **Conversation file**: only ids in `profiles.json` (empty header →
   `devUserID`), file named by a hash of the id, deleted with the profile.
   `GET /api/agent/conversation` returns the last 30 turns.
5. **Rollback flag** in its own file `data/agent-pipeline.json`
   (`{"pipeline":"v2"}`, default v2); v1 is fed the stored conversation.
6. **Embedding model**: the sidecar loads lazily and releases after idle; the
   catalog worker loads it only while there is backlog; the overlay's
   `GET /api/agent/conversation` warms it. A cold or empty transcript index
   returns text ("transcript index not ready" / "no library video was
   transcribed on this") rather than an empty list. The bake-off has a
   throughput gate (full backfill <= 24 h niced) and includes Vietnamese
   questions against English transcripts; labels written before results.
7. **Most watched in a period** comes from recsys `GetMostWatched` with new
   `since`/`until`; history filters by `last_watched_at`. History starts
   2026-07-28 and the model is told so.
8. **Each tool has a ~3 s deadline**; call 2 starts with what has arrived.
   Fast paths needing no model (address, exact film, exact channel) stay and
   are stored as turns.
9. **Call 2's header is one JSON line**: `{"kind":..,"title":..,"picks":[..],
   "open":<cand or 0>,"more":".."}`; candidates are labelled `c7`, display
   numbers are separate; split `[c7` across deltas is buffered; citations of
   unpicked candidates are dropped. Call 1 with tool calls but empty content
   emits a status **code** the app words through `Strings`.
10. **DeepSeek fallback** detected from the response `model` field.
11. **Hybrid**: reciprocal rank fusion (k = 60) over full-text and vector
    lists; the `kind='youtube'` precedence bug in `SearchVideos` is not
    copied (and is fixed).
12. **Transcripts**: a `catalog.transcript_tracks` table (path, mtime, chunk
    count) so a zero-chunk track is not retried; `subtitles.generated` kept on
    chunks.
13. **Wire compatibility**: `status` stays the `reply` event (text + new
    `code`), `answer` gains `delta`, `done` keeps `intent`; the old test build
    degrades to line + cards.
14. **Open at a second**: `startAtBeginning: Boolean` becomes a sealed
    `StartAt { Resume, Beginning, At(seconds) }` across `WatchSession`,
    `advanceTo`, the resume logic and the cast path; a card's start is a
    sealed value, never 0-as-none. Inline chips pass the press/focus guards.
15. **YouTube order**: `SearchRequest` gains `order`; popular/recent re-sort a
    30-result fetch unless `ytsearchdate:` is used for recent.
16. **Phase 4**: the HA token goes into a dedicated 0600 header file under
    `data/`, never read from `~/.claude/.ha-secrets` by the gateway; confirm
    ids are one-shot, bound to the profile, expiring.
17. **Phase 3**: subscriber counts from the search listing or
    `catalog.channels.subscriber_count`, never per-channel page fetches.
18. HNSW built after the backfill (or higher `maintenance_work_mem`);
    `halfvec` if 1024-d. Per-turn log: call 1 / tools / call 2 timings and
    prompt tokens.


## Built (2026-12-20, uncommitted)

All four phases in a first form, live on :8180. Deviations from the sections
above: pgvector lives in the catalog's schema (the service roles have no
access to public), not `public.vector`; the model is multilingual-e5-base
(768-d), not small (bake-off in CHANGELOG); the Home Assistant plugin goes
through `services/agent_plugins/http_bridge.py` because the launchd-started
gateway is refused the LAN; a side-effect plugin waits for a yes typed or
said on the next turn (`confirm_action`), with no confirm button in the app;
`search_transcripts` searches a Vietnamese and an English statement, since a
Vietnamese question found an English passage 10 times in 15. Not built: the
ranked vertical list for "top" answers (the existing list shows them in
order), ranking films by Plex scores, a TV version.

### After the independent review (2026-12-20, afternoon)

Fixed: a confirmed home action could run again after a cancelled turn (now
taken from the store once, before it runs, and only within 5 minutes; several
actions in one turn are all kept); half a choice line could reach the answer
when the pick timer fired; widening "today" to the week ran after the first
listing and could lose both (now asked together); a failed plugin made every
question wait out its connect (now retried after a minute); a deleted
profile's conversation could be written back; a caption file missing once
was skipped for good (now retried daily, and a new path is read again);
every indexer pass hashed the whole library (now hourly); HNSW returned at
most ~40 rows (`hnsw.ef_search` 200); the embedding service held a query
behind 64-passage requests (now 16, with a pause); the catalog's word search
let non-YouTube videos in through the channel-name match (missing brackets);
the app's `catalogueIds` and resume list caught cancellation; a passage at
0:00 opened at the resume point.

Measured, not left undone: the thinking A/B (1E) ran on four questions, no
better answers and up to twice as slow (bolero 8.2 s off, 16.3 s on); left off.

Deviations kept: the tool budget is 6 s, not 3 (YouTube listings take 2-5 s);
a plugin's own `readOnlyHint` is trusted besides the config's `readOnly`
list (Home Assistant marks its two read tools); a video cast to a speaker opens
where it was left, since the speaker takes no start.

Not built: time ranges on `search_library`, `watch_history` and
`search_films` (only `search_youtube` has `within`); YouTube channel search
and `my_channels`; transcript-index warming when the overlay opens; the
mtime and `generated` columns on caption tracks (the path is compared
instead); a ranked vertical list for "top" answers; films ranked by Plex
scores.
