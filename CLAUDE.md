# Local Mytube — Project Charter

> Source of truth for every architectural decision. If a new decision contradicts this file, update this file rather than quietly going another way.
> Long-form history and debug narrative has been moved to `CLAUDE-history.md`.

## 1. What the system is

A **self-hosted** media library running on a Mac M4 at home. `yt-dlp` is an **ingest tool**, not a realtime YouTube proxy — a video is fetched to disk once and then served from the LAN.

- 2–5 users in one household (light multi-user, no public sign-up)
- Final target: watching on the **television** — now through the native app's
  Android TV build (Mytube App, `/Volumes/Data2/mytube-app`), not a Smart TV
  browser; see Phase 3 in §7. Phase 1 built desktop web first
- Reference layout: YouTube's own desktop, read from screenshots while the UI was
  built. **Those files are gone** — `Example/*.png` was 22 MB of somebody else's
  interface in a public repository, and the tokens taken from them are written
  down in `design-system/local-youtube/MASTER.md`, which is the reference now.
  What this app actually looks like is in `docs/screenshots/`.

## 2. Hard constraints

| | |
|---|---|
| Disk | External SSD at `/Volumes/Data2/Youtube`, 437 GiB free. The cache under it has one budget, 20 GiB unless set on the Storage page (see Eviction) |
| Machine | Apple M4, 10 cores |
| Installed | `ffmpeg`, `yt-dlp`, `go`, `node`, `python3` |
| Not installed | `docker`, `postgres`, `redis` (Postgres via Homebrew) |
| Network | The Mac must stay on; needs a static LAN IP. HTTPS for the TV is no longer needed: the television plays through the native app over the same plain HTTP as the phones (2026-10-24) |

## 3. Architecture

| Item | Decision |
|---|---|
| Model | Self-hosted library (NOT a stream proxy to YouTube) |
| Topology | **Real microservices**: `identity` · `catalog` · `ingest` · `recsys` + **API Gateway** |
| Language | **Go throughout**, using [`lrstanley/go-ytdlp`](https://github.com/lrstanley/go-ytdlp) |
| Transport | **ConnectRPC + protobuf** (`buf` codegen). The gateway is the **only** place that speaks REST/JSON outward |
| DB | **One Postgres instance**, each service with **its own schema + its own DB user** |
| Queue | Postgres table + `SELECT … FOR UPDATE SKIP LOCKED` |
| Serving | **Caddy** reverse proxy: TLS + serving `/media` statically; everything else proxied to the gateway |
| Media URLs | Unprotected (the LAN is trusted) |
| CDN | **Out of scope** — meaningless on a LAN |

### Immovable rules

1. **No service queries another service's database.** The boundary is enforced by DB permissions, not by a promise. Breaking it makes this a distributed monolith.
2. **Clean architecture is about the direction of dependencies**, not the number of processes. `domain` imports no DB, HTTP or framework.
3. The ingest worker runs in **its own process** (ffmpeg/yt-dlp block; sharing would stall the API).

## 4. Media pipeline

`GET /api/videos/{id}/stream` **lists** every source that can play right now. The player chooses.

| Source | What it is | Seek |
|---|---|---|
| `local` | File on disk | ✅ |
| `hls` | The same two adaptive tracks, described as a playlist the browser combines. **720p** | ✅ |
| `remux` | Two adaptive tracks muxed directly into fMP4, **720p** on auto, **1080p** when pinned | ⚠️ reopen stream |
| ~~`instant`~~ | YouTube progressive file (itag 18, 360p). **No longer offered** — see below | — |

The player opens on the best tier the browser can play — `local` if it is there, else `hls`, else `remux` — and climbs to `local` once the download lands. Still no transcoding: HLS here is a description of YouTube's own files, not a re-encoding of them.

### The mux does not work on a phone, and HLS does (2026-08-20)

**HLS is offered beside the mux, and it is the opening tier wherever the browser can play it.** Measured on the household's iPhone (iOS 18.7), the same video minutes apart, through the app:

| | muxed stream | HLS |
|---|---|---|
| pressing play | **no picture, ever** | plays |
| duration reported | none — no index | **641.8s** |
| seeking | — | **works**, twice, native |

- **This is not a preference, it is the only tier that works there.** iOS has `ManagedMediaSource` and **no `MediaSource`** (measured), so hls.js cannot stand behind native HLS the way it can on Chrome. A phone with no local copy and no HLS has nothing to play.
- **Why it stayed hidden for a week**: the mux works fine in desktop Chrome, and every measurement before the phone was taken there. The reverse is also true — Chrome cannot play these playlists at all (`MEDIA_ERR_SRC_NOT_SUPPORTED`), so it keeps the mux until hls.js is wired in. Neither tier covers both.
- **`canPlayType('application/vnd.apple.mpegurl')` must not be believed.** It answers `"maybe"` on Chrome, which fails, and `"maybe"` on iOS, which succeeds. `web/public/mse-check.html` asked exactly that, and the HLS work was built believing it. `hls-source.ts` reads the engine instead: `ManagedMediaSource` present, or Apple vendor and not Chromium.
- **HLS is seekable because a media playlist *is* an index.** That one difference is what the mux's offsets, marks, leads, reopens and handover timing all exist to work around — so a video on this tier needs none of them. That is the whole argument for Phase 2.
- **`remuxFailed` does not hold HLS back.** That flag records a muxed stream that could not keep up, which says nothing about a tier that never goes through ffmpeg.
- **A segment's byte range is in its URL (`video-1080?bytes=2154-558339`), never `EXT-X-BYTERANGE`** (2026-12-19). The 32-bit libVLC on the Chromecast writes a Range header with garbage in its upper 32 bits, so every segment was refused 416 and the television spun for ever on every video not downloaded. A URL range is answered 200, whole; a Range header is still read.
- **A `stalled` event is not a stall.** iOS fired one during linear playback with no `waiting` beside it — network idle after the buffer filled, not a starved picture. `waiting` is the one that means the picture stopped, and it appeared only at start-up and after seeks. Segments were measured at 12–510 ms for 3–7 s of video, through the gateway and through the Vite proxy alike, against 0.61 MB per 5.4 s needed.
- **The codec string is now checked before a playlist is written** (`domain.ValidCodec`). It comes straight from yt-dlp, which says `vp9` and `none` as readily as `avc1.4d401f`, and a `CODECS` value a player cannot read is refused before a byte is fetched — no request, no log, a generic error. On the one device with nothing behind it, that is the end. A playlist that cannot be described correctly is not served at all.
- **A refused segment drops the cached URLs and resolves once more.** Only the playlist path did that, and the playlist is fetched once at the start — so a signed URL dying mid-video broke every remaining segment for the rest of the 90-minute TTL while nothing re-resolved, and the player could report only a stream that stopped.
- **A playlist belongs to one file, and YouTube writes a young upload's files again.** The old URLs then answer 404 for some ranges until they expire (`ZAR4DpkabIg`, 2026-12-24: resolved at 14:05, 38 refusals by 14:53, a reload reading the same cached resolve; Chrome spun 22 s on six retries). 404 is a refusal now, and every segment URL names its file (`v=<itag>-<lmt>`): when the resolve holds another file the answer is **410**, never the new file cut at the old offsets, and the player opens the playlist again where the viewer was. A fatal hls.js error reopens the same way, once; it used to only ask for the stream again, get the same URL, and reload nothing.
- **Autoplay still does not happen on iOS, and that is §5's decision, not a fault.** Audible autoplay needs a gesture Safari has not been given; the first frame sits still rather than the video playing muted.

### The ladder goes to 4K, and the phone does not (2026-08-28)

**HLS was already ABR and nothing could reach either end of it.** `maxRenditions`
was 3 and the ceiling 1080, so the ladder was 1080/720/480 — no rung to drop to
on a bad minute, and no rung above the file on disk. It is now **seven: 240 · 360
· 480 · 720 · 1080 · 1440 · 2160**, measured on the running stack.

- **The old floor argument named the wrong bottleneck.** It said "on a LAN the
  moves that matter are the first two". The LAN is not the constraint; the road
  from googlevideo to this gateway is, and §4 has it refusing this address in
  waves. 144p is still absent — §7 cuts it, and an automatic ladder reaches
  anything it can reach, so a rung never worth watching has to be gone rather
  than last.
- **Above 1080p there is no H.264 at all.** Measured on a real 4K upload: 1440p
  and 2160p are published as vp9 and av01 and nothing else. So the ceiling could
  not rise without letting another codec in.
- **VP9 needed no rule.** YouTube ships it as webm over https or as vp09 in mp4
  over m3u8, and the existing container and protocol filters remove both without
  being asked. The change is AV1 only.
- **Bitrate stopped being a quality comparison, and that was a live bug.** The
  rule was "keep the best bitrate at each height", written when every candidate
  at a height was H.264. At 1080p YouTube publishes both, and on one measured
  video avc1 carries 3358k against av01's 1619k *for the same picture* — AV1 at
  half the bits is the entire point of AV1. `preferRendition` now puts
  compatibility first and lets bitrate break ties within a codec, so **1080p and
  below are exactly what they were** and AV1 appears only where nothing else is
  offered. Confirmed on the running stack: `avc1` at 1080/720/480/360/240,
  `av01` at 1440/2160.
- **Seven rungs cost no extra wall clock.** `ResolveTracks` verified every URL in
  turn, 1 MiB apiece, in front of the viewer; the probes now run concurrently and
  the first refusal cancels the rest. Every rung is still probed and one refusal
  still fails the attempt — only the sum became the slowest.

**A phone is capped at 720p, and the cap is enforced by the server.** That is not
a preference: on iOS, HLS plays natively and a page has **no way to pin or limit
a level** — Safari picks from whatever ladder it is handed. So the ceiling
travels as `?max=720` on the master playlist URL and the rungs above it are never
written. A condition in the player would work on Chrome and do nothing on the
device it is for.

- 720p already exceeds an iPhone 16e's long edge (2532×1170); everything above is
  bytes spent on pixels the screen cannot draw, over the one road measured to be
  refused in waves.
- **Applied when the master is written, not when the tracks are resolved**, so a
  phone and a desktop watching the same video share one resolve and one cache
  entry.
- **A cap below every rung a video publishes gives the whole ladder back.** A
  picture larger than the screen is a waste; no picture is a fault.
- **The gateway had to stop swallowing the query string.** `handleHLS` built its
  target from the path alone, so `?max=720` would have arrived as no cap — a
  phone quietly playing 4K with nothing anywhere saying why the setting did
  nothing.
- `coarse` decides what a phone is, reused from the control bar rather than
  measured again, so the two cannot disagree.

**The menu names the rungs this video publishes**: `Auto · 4K · 2K · 1080p ·
720p · 480p`. 360 and 240 are on the ladder and deliberately not in the menu —
they are an escape for a bad minute, not a preference, and a row for one is a row
whose only honest use is admitting the connection is bad. `QualityChoice` is
`'auto' | number`; a stored `'high'`/`'low'` migrates to 1080/360 rather than
being reset.

- **Auto says which rung it settled on** (`Auto (720p)`), in the menu and on the
  badge over the picture. The badge already claimed to state "the resolution
  actually on screen" and was reading the height the *server* started from, so it
  said "1080p live" over a 360p picture. Without it a soft picture that will
  improve and a broken one are indistinguishable.
- **A pin outliving the video that could honour it was drawn as nothing at all.**
  Pinning 4K and opening a 1080p video: hls.js is told 2160, finds no such rung
  and goes to automatic — right, since substituting the nearest rung hands
  somebody a different picture under the label of the one they asked for. But the
  menu drew `value={2160}` against a list with no 2160 in it, so **no segment was
  highlighted** and nothing said the player was on automatic. The control now
  shows Auto with the rung beside it while the pin itself survives, so the next
  video that does publish 4K plays 4K. Found by writing the test first; held by
  it.

**A climb must not make the picture worse.** The ladder reaches 2160 and the file
on disk is 1080p, so "the copy has landed" and "the copy is better" stopped being
the same statement — `targetTier` used to switch anyway and would drop a viewer
from 4K to 1080p mid-video, which is the opposite of what every piece of tier
machinery here exists to do. It now declines the local file only while a
genuinely taller rung is playing; at equal heights the file still wins, because
it is on the disk and cannot be refused halfway through. (The download is
expected to go away entirely, which retires this question rather than
complicating it.)

### A broadcast still on air is its own tier (2026-08-22)

**A live video publishes no file, so nothing else here can play it.** Measured on `iipR5yUp36o` (ABC News Live, `is_live`, `duration: None`): **all seven formats are `m3u8_native`** — five video-only avc1 rungs from 144p to 720p, two audio-only — and **not one plain https URL among them**. `resolveTracksOnce` filters on https, so live resolved to nothing at all; the local, HLS and remux tiers all begin from a file with an index, and there is no file.

Measured end to end through this server, Chrome and hls.js:

| | |
|---|---|
| ladder | **144p, 240p, 360p, 480p, 720p** |
| opens at | `t=3589.7` — the live edge, not zero |
| `seekable` | **0..3605** — an hour of rewind |
| rewinding 60s | `playing` again **0.4s** later |

Confirmed on the household's iPhone as well, which is the reading that mattered: Safari plays it natively.

- **The segments are MPEG-TS, and that was the open question.** Every other tier serves fragmented MP4. Reading the code could not answer whether Safari and hls.js accept `.ts` through a proxy, so it was measured rather than assumed.
- **The proxy is not a preference.** googlevideo answers a browser's request with **200 and no `access-control-allow-origin` at all**, so a page cannot fetch these playlists directly whatever the URL says. `/api/live/{id}/master.m3u8` builds the master, `/playlist.m3u8` rewrites the media playlist's segment URLs, and `/segment` carries the bytes — the same reason `/instant` was proxied, arriving from CORS instead of from signing.
- **The signed URL travels base64'd in the query, behind a `.googlevideo.com` host allowlist.** Without the allowlist the segment route is an open proxy to anywhere on the internet, reachable by anyone on the LAN.
- **Rewinding is YouTube's window, not ours.** `playlist_duration/3600` is where the hour comes from; there is nothing on this side to extend it.
- **`expire` is about six hours out**, so a playlist held open longer than that stops serving and has to be resolved again. Not yet measured, and recorded as unmeasured.
- **Nothing about this tier downloads.** §4 already refuses a live broadcast as a download job — it has no end to download to, and one occupied the single worker slot for hours. That rule is untouched and is exactly why watching one needs a tier of its own.
- `web/public/live-check.html` is the page these numbers came from, kept for the same reason as `hls-eq-check.html`: the question returns with every browser release, and reading a library's source is not the same as playing a broadcast on the device.

### Finding the broadcasts, and the chip that gathers them (2026-08-22)

**Nothing here could see a live broadcast, and the reason was the tab.** The hourly scan walks `/videos`; measured on ABC News, one request each: `/videos` carried `live_status` on **0 of 40** entries and listed no broadcast at all, while `/streams` carried it on **40 of 40** — 1 `is_live`, 39 `was_live`. RSS is worse than useless for it: no live marker of any kind, and it answered **404** for that channel outright.

- **A flat listing reports liveness perfectly well.** `domain/ingest.go` said only a full metadata fetch does, for a release. That was wrong, and believing it is why nobody looked: yt-dlp fills `live_status`, not `is_live`, and `isStillBroadcasting` has always read that field first. So this costs nothing that §8 risk 6 counts — **0.6s per channel** at `--playlist-end 5`, measured across ABC News, NASA, LofiGirl and MKBHD.
- **`ScanLive` runs on its own timer** (`LIVE_SCAN_INTERVAL`: twenty minutes in code, one hour in `dev.sh` since 2026-12-13; zero disables), over subscribed channels only. A pass is ~0.87s a channel: ~3.5 minutes over 375 of them, ~9.6 over 662 (2026-11-07), which left a ten-minute timer no rest. An hour would let most of a broadcast finish before anyone was told. **Measured on the real stack: 375 channels, 18 on air.**
- **It must not go through `listSource`.** That prefers the browse API for channels, and browse carries view counts and upload dates but no live status — a pass through it would run, cost the requests, log cheerfully and find nothing, which is the worst kind of failure because it looks like an answer.
- **`is_upcoming` is recorded, and recording is not listing.** Conflating the two was a fault: a scheduled broadcast appears in Home like any other video, and with nothing stored `handleStream` had no idea — measured on `mYPF7KARk5Q`, a subscribed channel's stream, yt-dlp answers **"This live event will begin in a few moments"** while the app offered `hls` and a mux built from adaptive tracks YouTube has not published, and the viewer got a generic failure over a video that waiting would have fixed. The stream answer is now `{"upcoming": true}` and the player says so.
  - **Not `unavailable`**: that means permanent, offers no retry and names a reason. This is the opposite — nothing is wrong and the answer changes on its own.
  - **`cacheDisabled` is deliberately not set here**, unlike the live branch. Its one job is to stop the player re-asking, and re-asking is exactly what has to keep happening: the broadcast starting is a change in this answer and nothing else reports it. Setting it would have made "it will begin playing on its own" a lie.
- **`is_upcoming` is not Live.** It genuinely comes back — NASA had one sorted *above* two `is_live` — and pressing it plays nothing. A dead control is bad; one wearing a red dot is worse.
- **The answer expires, so it is stored with the moment it was given.** `live_status` (yt-dlp's own word, not a boolean — `was_live` is what tells a broadcast from its recording) plus `live_checked_at`, and **one** definition of "on air now": `live_status = 'is_live' AND live_checked_at > now() - 30 min`, computed in SQL beside the index that serves it. Sending the timestamp to each reader would be a second definition, agreeing with the first until one of them changed.
  - **`COALESCE` is not optional there.** A comparison against NULL is NULL, not false, and NULL is the ordinary case — nothing has asked about all but a few hundred rows. Without it every video in the library failed to scan into a bool.
- **A broadcast is exempt from the 365-day age filter.** ABC News Live was published **479 days ago**, so Home dropped it for being stale while it was broadcasting. The filter measures a publish date as a proxy for how old the content is, and for a 24/7 stream that date is the day somebody switched the encoder on.
- **The field had to be copied in *both* directions.** `featuresToProto` carries a note about `is_short` crossing the wire as a field nobody mapped; this went the same way on the way *in*, and it was caught only because a real pass found 18 broadcasts and wrote **none** of them. Nothing failed anywhere — an empty string is absent from proto3 JSON, so the wire looked exactly like a field that had not been added yet.
- **The Live chip is a list, not a ranking.** `GET /api/live`, no page token: "everything on air" is the whole promise, the set is a few dozen, and `applyChannelDiversity` would hide some of it. Filtered to the member's own subscriptions — one member follows 8 channels and another 152.
- **The chip is absent when nothing is on air.** A red dot is a claim that something is happening; one lit over an empty grid teaches people to stop believing it.
- **The dot's ring animates, the dot does not.** A blinking dot takes the word beside it with it and reads as a fault light, in a row that is scanned rather than stared at. It is applied through `motion-safe:` and **not** the global reduced-motion rule at `index.css:270` — that rule shortens animations to `0.01ms`, which is right for a one-shot transition and a **strobe** for one that repeats for ever, the exact hazard the setting exists to prevent.
- **`handleStream` answers a live video and goes no further.** Everything past that point is about a file — whether the disk has one, whether to schedule fetching one, which of two ways to describe one upstream — and a broadcast has none. It returns `live` alone, with `cacheDisabled` set so the player stops polling for a copy that is not coming. Offering `hls` beside it would have the player climb toward a playlist built from adaptive tracks the broadcast does not publish.
- **Nothing else in the player needed changing.** The live URL ends `.m3u8`, so `isHLSPlaylist` routes it through hls.js on Chrome and straight to `src` on iOS, exactly as the ordinary HLS tier is routed. Measured through the running app on `4e0smSaUfhg`: 144p–720p, opening at the live edge (`t=1270`), `seekable 0..1285`, and playing again **0.2s** after rewinding 60s.
- **A broadcast declares no duration, and the bar was drawn against it anyway.** `position / Math.max(duration, 1)` on a stream 26 minutes in is **155,700%** — a bar painted solid red from the first second, reading **"25:57 / 0:00"** beside it. Seen on the phone the first time a live video played.
  - **What a live playlist does declare is `seekable`**, and that is the only honest statement of length here. Measured on two real broadcasts through this server: `0..3605` and `0..1285`. It is read on `progress` rather than once at metadata, because the window slides forward while the broadcast runs.
  - **The bar is measured from the window's start, not from zero.** A broadcast has no zero that can still be played, and drawing from zero gives a bar whose filled part *shrinks* as the picture advances. `SeekBar` gained an `origin`, defaulting to 0 for everything with a beginning.
  - **The readout is a LIVE button, not two numbers.** One of the two was always wrong, and what a viewer wants to know is whether they are watching what is happening — lit means yes, dimmed shows how far back they are and presses to return. Without it, rewinding is a one-way trip short of reloading.
  - **The arithmetic lives in `application/live-timeline.ts`**, and `SeekBar` calls the same function for every tier. Written twice, the bar and the label would agree until one of them was fixed.
- **The card's duration badge says LIVE.** A live row carries `duration_seconds` 0, so it read **"0:00"** — which a viewer reasonably reads as broken. Same corner, same box, so a grid holding both does not step.

### itag 18 stopped serving, so it stopped being a tier (2026-08-18)

**The opening tier is the muxed stream.** This reverses the rule that stood here before it — that 480p/720p cannot be the *opening* tier because itag 18 is the only progressive format YouTube publishes. That was true and is now beside the point: itag 18 is published and does not play.

Measured across 16 videos of this library, freshly resolved URLs, one request each:

| track | head (`bytes=0-1048575`) | middle (`bytes=4194304-5242879`) |
|---|---|---|
| itag 18 — 360p progressive | 206 | **403 on 12 of 14; 206 never** |
| itag 136 — 720p H.264 | 206 | **206 on 13 of 14** |
| itag 137 — 1080p H.264 | 206 | **206** |
| itag 140 — AAC audio | 206 | **206 on 12 of 14** |

- **The head always serves, which is why this took a week to see.** A video either would not open (`MEDIA_ELEMENT_ERROR: Format error`) or opened and lost its source a megabyte in (`PIPELINE_ERROR_READ`), and the player — standing on a dying tier with nothing beneath it — could not climb off. It is also what `verifyURL` probes, so a dead URL passed the check and was handed over as a verified one. The trap `verify.go` warns about, one level deeper.
- **The tier is not offered and not resolved for.** Each resolve is a full metadata fetch repeated three times (`resolveAttempts`) against the address §8 risk 6 counts, to build a tier nothing can play. The route and proxy stay: upstream stopped serving what they fetch, which is not the same as the code being wrong.
- **The 409/`Unavailable` answer no longer comes from that resolve.** The download scheduled on the same request meets upstream and records it, and the catalog check at the top of `handleStream` is what the next poll reads.
- **The one progressive measurement that still holds** is the old one's conclusion in reverse: what YouTube withdrew is progressive delivery, not adaptive. H.264 and AAC serve at any depth.

### A pinned yt-dlp is a requirement, not a preference — and the pin is a release again (2026-08-20)

`YTDLP_PATH` names the binary; `ytdlp/session.go` applies it with `SetExecutable`, before the `purposeListing` return — which binary runs is not a question about credentials, and a listing resolved by a different yt-dlp than the one fetching bytes describes formats nothing here can play.

```sh
pipx install --suffix=-2026.12.12 "yt-dlp[default]==2026.12.12"
```

**2026.12.12 since 2026-12-27, and never without `YTDLP_PLAYER_CLIENT=visionos`.** Left to choose, it asks as a television and every link it is given answers 403. 2026.8.19 had begun to be refused videos that play on YouTube; it is uninstalled, and the way back is `pipx install --suffix=-stable "yt-dlp==2026.8.19"` with `YTDLP_PATH=$HOME/.local/bin/yt-dlp-stable`. What follows is how 2026.8.19 was chosen. **Before moving the pin again, fetch bytes, not only formats**: the new release listed everything and served nothing.

**A nightly was required and no longer is.** The stable release of the day (2026.07.04) resolved URLs that did not serve, so the pin moved to `2026.8.17.73947.dev0`. `2026.8.19` is stable, postdates that nightly, and carries the same YouTube player-client work (`#17261`, `#17185`, `#17461`, `#17462`).

Measured before switching, both binaries in one sitting, five videos of this library, freshly resolved URLs, one request each:

| track | nightly 2026.8.17 | stable 2026.8.19 |
|---|---|---|
| itag 136 / 137 / 140 — adaptive | 206 head **and** middle, wherever published | **identical, video for video** |
| itag 18 — 360p progressive | 206 head, **403 middle, 5 of 5** | **not published at all, 5 of 5** |
| 10s of `137+140` through yt-dlp | rc=0 in 9s | rc=0 in 9s, **byte-identical output** |

- **Stable is equal on everything the tiers rest on**, and it stops offering the progressive format that stopped serving. That is the conclusion "itag 18 stopped serving" reached from measurement, arriving independently from upstream.
- **Pinned, not tracked**, and now that is free: a nightly that upgrades itself is a stack that breaks on a morning nobody changed anything, and a release does not.
- The nightly was kept beside it as the way back until 2026-12-27.
- **What did *not* change**, recorded so nobody re-runs it: the scanner's `This channel does not have a videos tab` failures are identical on both binaries. `#17386` is not about them. Most of them were not channels with no Videos tab at all, but the scanner asking for the wrong channel (a playlist owner's handle stamped onto other channels, so a subscription was listed by a handle that is not its own); the rest publish only Shorts or broadcasts, and are read from their uploads playlist (`UU…`). A subscribed channel is listed by its ID, never its handle (CHANGELOG, Unreleased).
- A path that is not there falls back to `PATH`, the same rule as `YTDLP_COOKIES` and for the same reason: a typo must not take down every request in the library.
- `docs/youtube-sabr.md` carries the measurements and what the earlier, wrong conclusion got wrong.

`instant`'s URL is proxied (`GET /api/videos/{id}/instant`) rather than handed to the browser raw. Googlevideo signs it to the IP that resolved it — the gateway's — and a viewer's IP differs from that on any LAN behind CGNAT, which is the ordinary case here, not an edge one. The raw URL then gets refused by YouTube in a way the `<video>` element reports as a generic format error, so a video with no local copy yet — everything that has never been downloaded — never starts playing on its own. Resolved fresh per request rather than cached at the gateway, since ingest already caches and refreshes the signed URL for as long as it stays valid.

### Never ask googlevideo for an open-ended range

**An upstream request must always carry a bounded `Range`, and the bound must stay small.** Ask for the rest of the file — `Range: bytes=0-`, or no range at all — and googlevideo answers with a redirect to a host that then refuses: **403**, on 9 of 12 attempts on one video and varying by the minute. The identical URL asked for 1 MiB or 2 MiB answers **206 every time, 10 of 10**.

`bytes=0-` is exactly what Chrome sends to open a video. This is the whole of "some videos play, some don't": a video with a local copy never needs an upstream request, so it always played, while a video without one could not start — and the player has no way to say why, reporting only a generic format error.

- **Size is the safeguard, so it must stay under the line rather than near it.** 8 MiB tracked the open-ended request exactly, succeeding and failing in step with it. ffmpeg's `-request_size` is **1 MiB** (`httpRequestSizeBytes`), lowered from 2 MiB when 2 MiB turned out to be *on* the line: measured on four videos' adaptive tracks, fresh URLs, same second — video track 206 at 512 KiB/1 MiB/2 MiB/4 MiB, **audio track 206 at ≤1 MiB and 403 at ≥2 MiB, 8 of 8**. That is the whole of `in#1 … 403 Forbidden` (in#1 is the second input) and of a remux that answered **502 for every video** while the picture would have opened fine. Never raise it without measuring **both tracks** again.
- **A resolved URL is verified before it is handed over, and re-resolved when refused** (`ytdlp/verify.go`, `resolveAttempts` = 3). Measured over 24 fresh resolves of two videos, same address, same credentials, seconds apart: **17 were refused to any ordinary HTTP client and 7 answered**, while yt-dlp's own transfer succeeded throughout — which is why the download always landed while the player showed a format error, and why this looked like the player being broken. Not the User-Agent (the gateway's, yt-dlp's and none at all were all 206 on a good URL and 403 on a bad one), not the credentials (both directions, both outcomes), not the player client. It is decided per URL when it is issued: every refused URL carried `fexp=…51946838` and every working one `…51946837`, 24 of 24 — YouTube moving progressive playback behind its own delivery protocol. **The flag is not what is tested**: it is an opaque experiment id that will be renumbered. The probe asks upstream the only question that matters, and asks for **the same 1 MiB the readers will go on to ask for** — a `bytes=0-0` probe was the first attempt and under-reports, passing an audio URL that then refused ffmpeg's real request in the same second.
- **When nothing verifies, the tier is not offered** — deliberately the same answer as a video that publishes no progressive format (`ErrNoProgressiveFormat` → `FailedPrecondition`), and the gateway turns that into *no tier and no error* rather than a `streamError`. Nothing is broken and the file is on its way: the download is the one thing here that has never failed. The player already has the progress bar for it. Offering a URL measured seconds earlier to be dead is how the viewer got a red format error instead.
- **`instantChunkBytes` is 2 MiB and always was.** This file said 1 MiB for a release, describing a value the gateway never held. It is moot since the instant tier stopped being offered, and it is recorded because a charter that misquotes a constant is worse than one that omits it.
- **A request that carried no range still gets the whole file under a 200**, fetched a piece at a time. Answering it with one bounded piece would hand a television 2 MiB of a video and call that the end.
- **Both tiers re-resolve once on refusal**, for the residue that bounding does not cover. `ResolveStreamRequest.refresh` drops ingest's cached URL, because retrying the same dead URL fails identically — the refusal is a property of the URL, measured at 20 of 20 on one. Refused twice is a real answer and is passed to the browser; a third request only adds to whatever count upstream keeps against this address.
- **The remux tier waits for the first bytes before committing a status.** `OpenRemux` returns when ffmpeg *starts*, long before it has read anything, so a refusal used to arrive as `200` with an empty body — which the browser reports only as `DEMUXER_ERROR_COULD_NOT_OPEN`. Those first bytes are the fMP4's initialisation segment and are written ahead of the rest, never discarded.
- **An upstream status ≥400 is logged.** It arrives as a *successful* round trip — `err` is nil, the status carries the bad news — so passing it through left no trace anywhere. A day was spent looking at the player for a fault that never logged a line.

- **ffmpeg and ffprobe read open-ended unless told not to, and that is the same rule.** They do their own HTTP, so the gateway's chunking cannot cover them: `-request_size` **and** `-initial_request_size` (2 MiB, matching `instantChunkBytes`) go before every `-i`, per input. Without them, measured on a real 1080p URL — `ffprobe` → 403 Forbidden; `ffprobe -request_size 2M` → the answer in 0.14s; `curl -r 0-1048575` → 206; `curl -r 0-` → 302 to a host that then 403s. This was the whole of `probe keyframe: exit status 1` → `open remux: EOF` → **502**, which the ingest log carried for *every* video; the mux only ever opened when the retry happened to be let through.
- **ffmpeg's stderr is kept** (`tailBuffer`, last 4 KiB). A mux that fails writes no bytes, and the caller can only call that `EOF` — a word about the pipe, not the fault. Every remux failure in the log read `error=EOF` while ffmpeg was saying "403 Forbidden" a few kilobytes away.

### The live rendition is not the stored rendition

`DEFAULT_HEIGHT` (1080) is what goes on disk; `LIVE_HEIGHT` (**720**) is what the mux serves. They were one constant, and one constant answering two questions is how a change meant for one of them reaches the other.

- **The file stays 1080p.** A library holds its files for months; trading that for a smoother thirteen seconds is the wrong direction. Phase 2's answer is to fetch 720p *as well*, not instead.
- **The live mux is 720p** because this tier only bridges the gap until the file lands, and that gap is short: over **109 completed downloads, a median of 13s and 88 of them under 30s**. Half the bytes means the mux is ready sooner — which is the whole difficulty with this tier, since one that is not ready before the viewer reaches its mark cannot be used at all — and it costs half the bandwidth for a picture replaced within a minute. The step the viewer feels is 360p → 720p.
- **480p/720p could not be the *opening* tier, and now are.** The reasoning was that itag 18 is the only progressive format published, so nothing higher can start without a mux. Both halves are still true; what changed is that itag 18 no longer plays, so the mux is the opening move for every video. See "itag 18 stopped serving" above.
- **1080p live is real but never automatic.** `?height=1080` on the remux route serves H.264 1080p with AAC (measured: 124 MB in 30s). Auto stays at `LIVE_HEIGHT`, because this tier is only worth having while it is ready before the viewer reaches its mark and twice the bytes is twice the wait. Pinning it is somebody deciding to wait, which is theirs to decide.

### Remux rules

- ffmpeg flags for correct A/V alignment: `-avoid_negative_ts make_zero -muxdelay 0 -muxpreload 0 -frag_duration 1000000 -movflags frag_keyframe+empty_moov+default_base_moof`.
- When opening at `T > 0`, `ProbeKeyframe` finds the actual video keyframe `K` (ffmpeg seeks to the nearest keyframe at or before the mark). The audio input is seeked to `K`, the video to `T`, so both tracks share the same content origin. The stream reports `audioAt = K`; the player uses `K` as the offset.
- Do not seek both inputs to `K`; ffmpeg would step back to the previous keyframe.
- fMP4 through a pipe has no index, so seeking means reopening the stream with `?t=<seconds>`. The seek bar is enabled on every tier.
- A handover record carries the URL it was made for; the player rejects records that do not match the element's current `src`. **A failure is tested the same way**: an `error` on the layer being prepared abandons the climb only when the element's `src` is still the claim's. The claim moves ahead of the element — the local file landing writes a new one, the `src` follows on the next commit — so a 502 travelling from the stream that was there a moment ago used to take the climb to the local file with it.
- **A player that gave up must unlock when the file lands.** `playable` is `frontSrc && !loadFailed`, and nothing but navigating to another video ever cleared `loadFailed` — survivable while a failed mux could retreat to a progressive tier, and not survivable once the mux is the only source before the copy arrives. A refused mux ended the video for as long as the page stayed open, while the download beside it finished in a median of thirteen seconds; the viewer read "The stream could not be loaded" over a file already on the disk, and reloading was the only way out. The local URL appearing now clears it and **starts over rather than climbing**: the climb protects a picture that is still running, and the source in front is the one upstream just refused. Guarded on `loadFailed`, or the ordinary case — file landing while a mux plays fine — would black out a working video.
- **Losing the climb to the local file is not final.** `useStream` stops polling once the answer carries a local file, and that poll was the only thing re-running the climb effect — so an abandoned climb was abandoned for good, and the viewer watched the rest at 360p with the whole file on disk beside them. Pressing 1080p or reloading "fixed" it only by starting the machinery over. Abandoning now bumps `climbAttempt` for the local tier too, capped at `MAX_LOCAL_ATTEMPTS = 3` — not for cost (there is none) but because a drive that has gone away fails identically forever.
- **A climb is measured from a playhead, and a dead playhead measures nothing.** The 20s lead exists because the viewer keeps moving while the mux is prepared; when the instant tier is refused (403, twice, inside one of the refusal waves above) the front layer stops at 0 with an `error` on it and never moves. The claim parked at 0:20 was then handed over anyway — twice over, because *two* comparisons read the negative difference as "both elements already agree on where they are" instead of "the replacement begins after the viewer". What the viewer saw: the tier flipping itself to 1080p, the clock at 0:19, and play resuming twenty seconds into a video they never started. Reloading "fixed" it only because by then the download had landed. So: the lead is **zero** while the front carries an error, a front error **drops the claim** measured from it (without counting against the remux's three attempts — the mux did not fail), and a replacement starting *after* the viewer is refused at both comparison sites. A backwards jump was already guarded; a forwards one was not.
- **A stream reported `seekable: false` must never be seeked — not even inside what has already arrived.** The handover had two paths that moved the replacement's playhead and only one of them asked. Parking at the mark checked `tier.seekable`; `catchUpToViewer`, which runs when the climb is late — and it usually is, because preparation takes about as long as the lead allows — did not. **The browser then failed on the audio packet at exactly the seek target**: `0.766259` on a stream whose offset was 18.936 with the viewer at 19.70, and the same coincidence on three other videos at three other marks, every time reported as `PIPELINE_ERROR_DECODE: Failed to send audio packet`. The number in the browser's error was the number the player had just written to `currentTime`. A late climb to the muxed tier is now handed over where it stands when it is within `HANDOVER_OVERSHOOT_TOLERANCE`, and given up beyond that — costing a mux rather than the sound. The catch-up remains for tiers that really can seek.
- **That rule now lives in a function, because written down it kept being forgotten** (`application/player-seek.ts`, 2026-08-20). It was enforced at three of the **five** places that move a playhead. The fourth was **restoring the viewer's saved position**, and it did not matter while videos opened on the progressive rendition — which seeks like any file — then became the whole of "the video will not start" once the mux became what every video opens on. Measured on `ZIaOBAjvc38`, left at 336s: the mux opened, delivered 3.6 MB, and closed 175 ms later with **no error on the server at all** — no `remux stream ended early`, no `live mux complained`. A browser asked to seek an unindexed stream does not refuse; it takes the number and buffers toward it, showing nothing, until it has streamed the whole way there. The picture arrived when the *download* finished, 45s later, which is why this read as "you have to wait for it to download".
  - `seekElement(el, tier, seconds)` is the only thing allowed to write `currentTime`, and `player-seek.guard.test.ts` fails the build on any other assignment in the feature. oxlint has no `no-restricted-syntax`, so it is a source scan — crude, and it cannot forget.
  - **A stream that cannot be moved is *opened* where it is wanted instead** — `sourceURL(tier, mark, audioStart)` plus `resolveRemuxStart`, the same two calls the climb already made. Its zero becomes the mark, so by the time the element reports metadata there is nothing left to seek.
  - **The fifth site was the one that had a comment saying it was safe.** Reopening at a mark lands on the keyframe before it, and the code closed that gap by seeking the last couple of seconds "within what has already arrived". That is the same arithmetic as the failure above: `0.766259` is `19.70 − 18.936`, a mark minus its keyframe. Buffered is not seekable. The viewer now lands at the keyframe — two seconds early, and the bar says so honestly, because the position is read from the stream's own origin.
- **A tier that fails after the viewer is on it must retreat, not stop.** `targetTier` has always known how to — once `remuxFailed`, auto asks for the low rendition again — but only an abandoned *climb* ever counted a remux failure, so a mux that broke after being handed over counted nothing. The player sat on a dead element with a working 360p source one step away, and the viewer's only way out was reloading. An `error` on the front layer is a statement about that source, not about the video.
- **A mux can half work, and half working looked exactly like working.** Observed: a stream whose video ran 68s and whose **audio stopped at 0.812698s** — the same timestamp the browser named in `PIPELINE_ERROR_DECODE: Failed to send audio packet`. One input died while the other carried on. Because bytes flowed, `OpenRemux` counted it a success, `Close` killed ffmpeg without ever reading its stderr, and the log said `live mux closed bytes=18889763`. **Root cause not established** — a direct mux from the same formats, and from URLs 25 minutes old, both produced full audio (222.7s), so neither the ffmpeg arguments nor URL age reproduce it. What is in place is the means to catch it next time: ffmpeg's stderr is now logged whenever it says anything at all (`live mux complained`), even on a mux that produced a stream. A complaint also **drops the cached URL pair** — `forget` was only reached when a mux failed to *open*, so a pair that opened and then lost an input stayed cached for its full 90 minutes and every attempt at that video rebuilt the same soundless stream.
- **The lead is measured, not chosen, and being late is not a failure of the tier.** Preparation was measured at ~4.4s for a five-minute video against 10.8s for a seventy-eight-minute one, so no constant can be right: the 20s that cleared the long case spent thirty extra seconds of 360p on the short one. The first climb of a video guesses (`remuxLead` in `application/remux-lead.ts`, a pure decision kept out of the player); every climb after it uses what the previous one actually cost plus a margin, bounded so neither a measurement of nothing nor one of two minutes can set it. A climb that still lands behind the viewer is **reopened at a fresh mark** (`MAX_CLIMB_REOPENS` = 3), not counted against `MAX_REMUX_ATTEMPTS` — counting it was the trap: preparation takes about as long as the lead allows, so every climb on a long video was late, three late climbs switched 1080p off for the rest of the video, and pinning it by hand was the only thing that worked.
- **The server proves the mux is usable before answering, not merely that it opened.** The head read is ~1.5 MiB (`remuxHeadBytes`), about a second and a half of the stream, so ffmpeg has had a second with *both* inputs by the time it is asked how it is getting on; at `-loglevel error` anything it has written is a fault, and a fault there means the stream is withheld — dropping the cached URLs, resolving again, opening again, all before a byte reaches the browser. Measured on the real stack: **0.40s to first byte with the URLs cached, 2.71s cold**, the cold case still dominated by the resolve and the keyframe probe. This does not explain why the audio stops and does not claim to; it withholds the stream without needing to know.
- If the remux cannot open within ~20s on Auto, the tier is abandoned for that video.
- Pinning a tier is an order; it does not climb or drop on its own.

### General playback rules

- `?prefetch=1` resolves and caches the stream URL; it **does not** queue a download.
- First viewing is 360p by design; the player labels which tier it is on.
- Cancelled downloads use `NoPart()` + `NoContinue()`: partial data is discarded so a resume does not ask YouTube for an impossible range.
- **Cancelling has to reach the process, and the heartbeat is the only place it can.** The worker runs on its own, so the job row is the one thing both sides see: `Heartbeat` updates only a row still `RUNNING` and returns `ErrJobNotRunning` otherwise, which cancels the transfer's context. Marking the row alone left yt-dlp downloading a video nobody was waiting for. A cancelled video is written `EVICTED`, not `FAILED` — nothing went wrong, and `FAILED` offers a Retry.
- **A live broadcast is refused as a download job.** It has no end to download to: yt-dlp follows it for as long as it lasts, and the single worker slot stayed occupied for hours while every later job sat queued at 0%. `is_live`/`is_upcoming` are refused; `was_live` and `post_live` are ordinary videos with a finite recording.
- **The second attempt waits ~10s before resolving again** (`resolveAgainDelay`). A new URL is only worth having if whatever refused the last one has moved on, and some refusals are the address being turned away for a stretch rather than one dead URL. Measured on `g55XEx2oFaE`, a three-hour mix: claimed at 18:06:17, refused at :21, retried immediately, refused again at :23 — two attempts inside six seconds, both in the same refusal. Minutes later the same URL shape answered **206** to a bounded range and **200** to no range at all, first ask. Cancelling during the wait abandons the attempt.
- **A refused transfer is retried once in a fresh yt-dlp process.** The refusal usually belongs to the signed URL, not the video, and yt-dlp resolves once at start-up — so `Retries(5)`/`FragmentRetries(5)` throw the same dead URL at the same host and fail identically. Measured on `cT_ZlNvkW60`: three attempts, three seconds each, not one byte, then a fourth process carried 70MB. Never for a permanent refusal. The yt-dlp retries stay: they cover a request that drops on its own, which a DASH transfer of hundreds of requests will meet.

### Asking YouTube as somebody

Every call into yt-dlp goes through **one builder** (`ytdlp/session.go`, `newCommand(purpose)`), because there were nine bare `ytdlp.New()` calls and anything to be said to all of them had to be said nine times — during a refusal, which is not the moment to be editing nine call sites.

- **`purposeMedia`** (resolve, download, subtitles, comments, remux URLs) carries credentials. **`purposeListing`** (search, flat playlists, channel info — the scanner and the backfill) carries none, ever. That traffic is the most bot-like thing here (93 sources an hour, 200 videos a pass) and the least often refused; attaching an account to it is the fastest way to lose the account, and §8 risk 6 is already about exactly that volume.
- `YTDLP_COOKIES` is a path to a Netscape `cookies.txt`. **A file, not `--cookies-from-browser`**: this runs as a background service on a Mac whose browser a person is using at the same time, and reading Chrome's jar on macOS goes through the Keychain and fails while Chrome holds it. A missing file is dropped rather than passed on — yt-dlp fails the whole request over a jar it cannot find, so a typo would take down every download instead of doing without.
- `YTDLP_PLAYER_CLIENT` sets `youtube:player_client`, `visionos` in `dev.sh`: it goes with the pinned binary (above). Any other value switches the fast path off, which asks as that client.
- Cookies were considered and *not* switched on: they tie a real YouTube account to every media request, and yt-dlp's own warning about accounts is about traffic that looks like this.

### A transfer that failed

Two rules, answering different questions, both reached through `Submit`:

- **Do not try again immediately.** A URL whose transfer failed under `failureCooldown` (2 min) ago is refused. Measured on `53KMZ_uRJOc`: **three jobs in twenty-six seconds**, each dying on the same 403, because the player re-asks `/stream` every 5s, every ask schedules a download, and `Enqueue` is idempotent only while a job is QUEUED or RUNNING — a failure left nothing to attach to. This is §4's "thirteen jobs in two minutes" reached through the door that must stay open: a temporary 403 is deliberately never recorded as a permanent refusal. The gateway also stops asking (`askedRecently`, 1 min) — ingest's rule is the rule, the gateway's is the manners.
- **Do try again later.** `RequeueFailed` puts **one** failed job back per sweep (1 min), waiting `retryBackoff` = **2 min → 10 min → 30 min** by `attempts`, then leaving it FAILED for good. One at a time because there is a single worker slot, so requeueing ten only produces a burst at an address that has just been refusing them. Skips dismissed jobs and anything in `unavailable_sources` — that question already has exactly one place that answers it.
- **A person pressing Retry is held by neither** (`submit(..., automatic: false)`), the same reasoning that already lets Retry clear a permanent refusal.
- No new job state. A job waiting for its next go stays `FAILED` with the Retry button it always had; `RETRYING` would change the proto, the UI, and the meaning of `FAILED` everywhere, to tell the viewer something they only need to know if it is not working.

**What the retries are for**: googlevideo refuses this address in waves lasting a few minutes, and inside a wave everything is refused — `/instant`, the mux, and yt-dlp's own transfer alike. Three hypotheses for a narrower cause were tested and **all failed to reproduce** outside a wave: the audio track being special (206/206 on both tracks, ×3), two requests close together (3 concurrent pairs, all 206), and the mux competing with the download of the same video (a real download running alongside, all 206). The 6-of-6 log correlation between a mux failure and a download claim is an artefact — pressing play starts both, so they always coincide.

**The remux tier cannot be retried this way.** It already re-resolves once, 1.5s later, which is inside the same wave; waiting minutes is not something a viewer waiting for a picture can do. The answer there is the tier machinery: stay on the low rendition and climb to the local file when it lands.

### Captions are refused by the hour, so they are asked for by the hour (2026-08-26)

**YouTube rate-limits the `timedtext` endpoint by address and answers 429 in
waves.** Measured across a dozen videos in one evening: the same video, the same
flags, succeeding and failing minutes apart — and a plain `yt-dlp` run outside
this app refusing identically, which is what rules out the code.

- **It is not the tool, and no library is better here.** Anonymous InnerTube
  `WEB` — the path every lightweight captions library takes — answers with
  **zero caption tracks at all**; `ANDROID` and `IOS` answer 400. yt-dlp at
  least *sees* the tracks and is then refused the file. Swapping it out would
  see less, not more.
- **It is not a PO token either, and that was measured rather than assumed.**
  `bgutil-ytdlp-pot-provider` v1.3.2 was built and run, and it does mint tokens
  (`Generated IntegrityToken`, `poToken: …`). Captions still 429ed on some
  videos and not others, and `--list-subs` on the failing video listed **en and
  vi with the provider on and with it off**. PO tokens gate the *player*
  request; the caption file is fetched from a different endpoint that they do
  not cover. The provider is kept at `~/.local/share/bgutil-pot-provider`,
  **deliberately not at `~/bgutil-ytdlp-pot-provider`**, which is the path the
  plugin's script providers default to — sitting there, a broken deno
  invocation was prepended to the stderr of every caption pass in the log.
- **The retries that happen while a viewer waits cannot be enough.** There are
  four, over about ninety seconds (`subtitleRetryDelays`), and they ask the
  viewer's window to coincide with upstream's. When it does not, the video has
  no captions for as long as the page stays open — and with them the
  translation and the read-aloud, both of which read the `.vtt`.
- **So a refusal is written down and asked about again later**
  (`ingest.subtitle_retries`, `0005_subtitle_retries.sql`). This is
  `RequeueFailed` for captions and deliberately the same shape: one video at a
  time, on the worker's existing sweep ticker, waits of **1 → 5 → 20 → 60
  minutes**, then it stops. Shorter first wait than a transfer's because a
  caption fetch holds no worker slot and costs tens of kilobytes.
- **Not a row in `jobs`.** That table means "transfer a video", and every reader
  of it — the activity page, the single worker slot, the Retry button — would
  have to learn about a kind of job that transfers nothing.
- **`refused` had to become a return value.** yt-dlp exits 0 both when upstream
  turns it away and when the video has no captions, and writes which to stderr;
  from the caller both look like an empty folder. They want opposite responses,
  so `FetchSubtitles` now answers both questions. `isRateLimited` matches
  upstream's own wording, narrowly — anything wider would spend four extra full
  extracts on every video that simply has no captions, against the address §8
  risk 6 counts.
- **A hover must not answer the question pressing play asks.** `?prefetch=1`
  fetches no captions and queues no transfer by design, and `useStreamPrefetch`
  wrote its answer under the *player's* own query key with a five-minute
  `staleTime` — so hovering a card and then opening it meant the real request
  was never issued. Measured on `2JajSt59wqc`: every `/stream` request the
  gateway ever saw for it carried `prefetch=true`, and its folder was never
  created. The prefetch has a key of its own now; what the hover really warms is
  ingest's resolve cache, which is on the server and shared by both.
- **The caption pass says what happened.** It was `_, _ = cmd.Run(...)`, so a
  refusal and an absence left the same evidence: an empty folder and not one
  line anywhere. It cost a debugging session to learn the answer had been 429.

### The block is on the address, so the setting is a proxy (2026-08-28)

**YouTube refuses the caption endpoint by *public address*, and nothing about a
request changes that.** Measured on four videos in one minute, one machine:
asking directly was `IpBlocked` **4 of 4**; asking through a rotating
residential proxy answered **4 of 4**. The library is unaffected throughout —
videos play normally while captions are refused.

This replaces the **Transcript** settings entirely, and the premise those were
built on is worth recording as wrong. They asked *which other machine to ask*,
reasoning that another machine is another address. Measured on this household's
Home Assistant box: the same 429, in the same minute. **A second door in the
same wall is not a second door.**

- **The Python helper stays and stops being configurable.** It is on loopback
  (`127.0.0.1:8185`), started by `dev.sh` from `.venv-transcript`, and holds no
  credential. What it provides is not a different computer but
  `youtube_transcript_api`, which can be pointed at a proxy — the Go side
  cannot.
- **The proxy is named per request, in a header** (`X-Transcript-Proxy`), not
  read from that process's environment. Same rule the caption path already
  followed and for the same reason: a fetch can be started by the retry sweep on
  a timer, with no request to carry a setting on, so a value read once at
  start-up would mean saving the form did nothing until somebody restarted a
  *different* process. A header rather than a query string because it carries a
  password and query strings land in access logs.
- **The shared secret is gone.** It guarded a door that is now loopback-only; a
  secret protecting nothing is one more thing to configure wrongly.
- **A port is not an identity, and treating it as one cost a release.** The
  helper was on `:8009`; another project on this machine took that port while the
  stack was stopped, and `dev.sh` — copying the speech server's "already running,
  leaving it alone" — reported the helper as up. Every caption fetch then came
  back **404 from a stranger**, so captions silently stopped arriving and nothing
  named the cause. Two changes: the port moved into this app's own **818x** block
  (`8185`), and what is listening is now **asked who it is** (`GET /health` →
  `local-mytube-transcript`) rather than assumed. A port held by anything else is
  reported loudly, with the command line of whatever is holding it. A 404 from
  the helper is also named on the ingest side rather than logged as a bare
  status.

**Which traffic goes through the proxy is chosen one kind at a time**, because a
residential proxy is metered by the gigabyte and these differ by three orders of
magnitude:

| switch | per video |
|---|---|
| Subtitles | tens of KB — what this was built for |
| Metadata & search | small, but 93 sources an hour |
| Comments | small, only when opened |
| Video downloads & playback | **hundreds of MB** |

- **The media switch is off by default and asks before turning on.** Not hidden:
  a geo-blocked video is a real reason to want it, and a switch that does not
  exist cannot be used. But turning it on without saying the price is the
  `instant` trap again — everything looks fine until the month's allowance is
  gone. Turning it *off* never asks; a confirmation on the way out of an
  expensive state is a toll on doing the safe thing.
- **The switches are read per call, through `internal/proxycfg`,** and the *use* is named
  explicitly at each of the nine yt-dlp call sites. It cannot be derived from
  `purpose`: `purposeMedia` covers resolving, downloading, subtitles **and**
  comments, so deriving it would have moved every download onto a metered proxy
  in order to move captions there.
- **One URL field, `scheme://user:pass@host:port`.** What every provider hands
  out and what both consumers take (`go-ytdlp`'s `.Proxy()`, Python's
  `GenericProxyConfig`). Four boxes would mean everybody splits the string and
  the server joins it again.
- **The password is masked, not withheld.** Every other credential here is never
  sent to the browser; this one lives *inside* the field somebody must be able
  to read, and blanking it leaves them unable to tell which provider they
  configured. So `http://user:••••@host:80` goes out, and a submitted URL
  carrying the mask keeps the stored password — editing the host or port around
  it still works.
  - **A masked URL cannot be parsed.** `url.Parse` rejects the bullets outright
    (`invalid userinfo`), so the parse-edit-print version silently returned the
    mask *as the password* and would have saved it. It is string replacement
    now, and a test says so.
- **Test reports three things because three fail separately**: the address
  without the proxy, the address through it, and one real caption fetch. Equal
  addresses mean a proxy that carries the request and changes nothing — the
  failure most easily mistaken for a broken proxy when it is doing exactly what
  it was told, and invisible without both numbers. Codes, not sentences: the
  server does not know what language the viewer reads.
- **Which of two things failed is measured, not inferred from an exception
  type.** `youtube_transcript_api` catches transport failures itself and
  re-raises them as its own `IpBlocked` — measured with a deliberately wrong
  password, the same request surfaced a raw `ProxyError` once and `IpBlocked`
  the next time. So a proxy nobody could connect to was reported as YouTube
  refusing the address, which is the worst available answer: it sends somebody
  to wait out a block that does not exist. The helper now asks the proxy whether
  it carries a request at all, on the failing path only.
- **Measured end to end on the running stack**: yt-dlp refused with `429`, the
  helper answered through the proxy, `outcome=landed langs=en` and the `.vtt` on
  disk — 4 seconds later.

**"Proxy" stays English in both dictionaries** (§4b's technical-term rule):
every provider, operating system and application uses that word, and *máy chủ
trung gian* is a phrase somebody would have to translate back before they could
match it to their provider's dashboard. The sentences around it are translated.

### A file called `.vtt` holding XML (2026-08-28)

**`fmt` was appended to a URL that already had one, and YouTube takes the
first.** The caption track addresses in a player response carry `fmt=srv3`;
`download` added `&fmt=vtt`, leaving two of them. Measured on a real track URL:

| asked | answered |
|---|---|
| `…&fmt=srv3&fmt=vtt` | `<?xml …><timedtext format="3">` |
| `…&fmt=vtt` (replaced) | `WEBVTT` |

What reached the disk was an **81 KB file named `.vtt` holding XML**, and the
reason it took a long evening to find is that **nothing failed**. The fetch
succeeded, the file was written, the catalogue listed the track, `/media` served
it 200, and the log said `outcome=landed langs=en`. The browser then parsed zero
cues, the subtitle menu offered a track that displayed nothing, and the
translation pass reported *"No subtitles available"* over a file plainly sitting
there.

- **`withFormat` sets the parameter rather than adding one**, and is its own
  function so the rule can be asserted without a network.
- **A body that does not begin `WEBVTT` is refused rather than written.** On disk
  it is indistinguishable from a real subtitle file until somebody opens it, and
  this app treats a file that exists as captions that arrived. The remote helper
  already refused on the same test; this path did not.
- **Two diagnoses were wrong before the right one, and both were wrong in the
  same way** — reading code and reasoning about what *should* happen. The first
  was "the client never asks again after captions land"; the client's own log
  showed the pass re-running four times. The second was "the pass gives up
  terminally"; the same log showed `cuesKnown=0`, not `-1`, which says the file
  *was* fetched and parsed and yielded nothing. Only then did looking at the
  bytes on disk answer it. The lesson is the one §4 keeps relearning: the
  evidence is what the thing actually produced, not what the code says it does.

### Where the library lives, and whether it is kept (2026-08-22)

**The folder is a setting, and the saved value beats the environment.** `MEDIA_ROOT` is read at start-up by three services — ingest writes there, catalog deletes there, the gateway serves it — and used to be changeable only by editing `scripts/dev.sh`. It is now `data/storage.json`, resolved through `internal/mediaroot`.

- **The file wins, and the order is the whole point.** `dev.sh` exports `MEDIA_ROOT` on every run, so the other way round would mean the Storage page saves a folder, survives a restart, and changes nothing — with nothing anywhere to say why. The environment is the default for a machine never set up.
- **Applies on restart**, deliberately. Three processes hold it; changing it under a running job, an open `/media` response and an eviction sweep is three things losing their footing at once. The switch below takes effect at once because one process reads it per request — two mechanisms, two reasons, not carelessness.
- **The path must be absolute and must already exist.** Relative would mean three different directories the day a service is started outside `dev.sh`. Creating on demand is how a typo becomes an empty library at `/Volumes/Data2/Youtub`, noticed only when everything needs downloading again.
- **Verify reports free space and how many video folders are already there.** That count is the reason to press it: pointing at a disk used before brings the library back, and it should be visible before saving rather than after restarting. Measured on the real disk: 914 folders, 235 GB free.
- **Changing away from a root that still holds files needs confirmation**, with the count from the catalog — 32,377 here. `media_path` is relative, so nothing in the database breaks; the files simply are not under the new base and would be fetched again.
- **Verifying stats a path this request names**, so anyone on the LAN can learn whether a directory exists. Consistent with §6b's trust model — the LAN is trusted, media URLs are unprotected — and recorded rather than left to be noticed.

**Streaming only is one switch, and it stops exactly one thing.** Pressing play no longer schedules a download.

- **Subtitles still arrive**, through a new `FetchSubtitles` RPC. They used to ride inside `Submit` as a side effect of queueing a transfer, so switching caching off would have taken captions with it — and translation and read-aloud with them, since both read the `.vtt`. Captions are tens of kilobytes against hundreds of megabytes; losing them to save that would be the worst trade in the app. Not a flag on `Submit`: that name means "queue a transfer", and a flag that stops it doing so lies to every later reader. Verified on the running stack — `job claimed` unchanged, `1080p.mp4.en.vtt` on disk, no video.
- **Retry still works.** Somebody pressing it on `/activity` is saying "I want this one", and refusing would make the button dead exactly while the mode is on.
- **Nothing is deleted and the sweep still runs.** The switch is not a purge, and somebody may well turn it on *because* the disk is full — the worst moment to also stop the thing that frees space.
- **The stream answer carries `cacheDisabled`.** The player polls it every five seconds until `local` appears, which is how it notices a download landing; with caching off that never comes, and a three-hour video would ask two thousand times about a file that will never exist. One answer says what can play and what is on its way, rather than the client reading a second setting it would have to keep in step.

### Eviction

**One budget for the whole cache** (`evict.go`, 2026-12-25): everything under `MEDIA_ROOT` counts, whatever its kind, the short videos too (2026-12-29). Default 20 GiB, set on the Storage page, kept in `data/cache.json` (`internal/cachesettings`), and read at every sweep, so a change needs no restart. It replaced three environment variables that counted only what the catalog recorded (thumbnails, clips and captions were never seen) and a separate 30-day rule for narration clips.

- **The folder is measured, not the database.** The catalog walks it every 15 minutes, or within a minute of the budget changing. Past the budget it removes what was used longest ago until a tenth below it, so the next file does not start another sweep.
- **A short video somebody has watched goes before anything else**, being shown to nobody twice; one nobody has seen goes in its turn. Which may go at all is the clips service's to say (`ListSpare`, `Evict`), and it alone deletes them. With clips on the disk and that service not answering there is no sweep: YouTube's videos would go in their place.
- **Used** is the later of the file's own date and, for a video's folder, the last time anybody watched it. A picture's date is when it was fetched. Starting a narration dates its clips (`markNarrationClipsUsed`).
- **Never removed, though counted**: anything used in the last three hours, a saved video's media file, a film's pictures and subtitles (every sync copies them again, for the whole library), and anything not recognised as the cache's. The folder is a path typed by hand and may hold somebody's own files, so a folder is a video's only when the catalog has that id.
- **An unreadable `cache.json`, an unplugged drive or no database means no sweep**, never the default budget.
- **A cache file that is gone or broken is fetched again when it is asked for**: pictures by `/media/` itself (`artwork.go`), captions and storyboards on playing, a film's subtitles when its marker's files are missing. A new kind of cache file goes under `MEDIA_ROOT`, gets a line in `scan`, and must answer for its own absence.
- **`data/` holds settings and records only.** Voice samples and chapters moved from it to `MEDIA_ROOT`. The charts stay: each keeps yesterday's order, which cannot be fetched again.

### A media state describes the disk, not an intention

`media_state` is `ABSENT · DOWNLOADING · READY · EVICTED · FAILED · UNAVAILABLE`. **`ABSENT` was called `QUEUED` and nothing was ever queued by it**: it is the column's `DEFAULT`, so every row the scanner inserts starts there — measured at **26,233 of the 26,958 videos in the catalogue**, against zero jobs queued or running in ingest. The activity UI reads jobs, so it was not the cause of "two videos downloading at once" (that was a queued job drawn identically to a running one), but the name was a claim about a download queue on twenty-six thousand rows that had nothing to do with one.

- **Whether a transfer is queued is a question about `ingest.jobs`**, which has its own `QUEUED` and means it. That one is untouched, and the two must not be conflated again.
- `ABSENT` and `EVICTED` are both "no file", and the difference is worth keeping: `EVICTED` means there was one and the sweep took it back, which is what lets the UI say "Removed — press to fetch again". `ABSENT` means there has never been one.
- The proto enum value keeps **number 1** (`MEDIA_STATE_ABSENT`), so the rename is wire-compatible; only the name moved.

Applying `services/catalog/migrations/0018_media_state_absent.sql` is required before running the new code — it rewrites the rows, the `DEFAULT` and the CHECK constraint together, and the constraint rejects `ABSENT` until it runs.

### Files that disappear without being evicted

`handleStream` stats the file before offering `local`:

| Disk state | Result |
|---|---|
| File exists | `local` offered |
| Root present, file gone | `SetMediaState(EVICTED)`, fall through to `instant`/`remux`, queue repair with `repaired: true` |
| Root unreadable | Return `streamError`; write nothing |

Order matters: check the root first. A loose cable must not mark the whole library evicted.

### Shorts

**A Short is confirmed by asking YouTube, never inferred from duration.** `GET https://www.youtube.com/shorts/<id>` serves a Short with **200** and redirects anything else to `/watch` with **303**. Measured on this library: `CpvaxO7Ec30` (40s) and `AgkeJCAJl3Y` (59s) → 200; `tpjJeH1pPws` (**14s**) and `0i78zdYFQGI` (828s) → 303. That 14-second clip is why a length rule is wrong — any threshold catching a 40-second Short throws it out too.

- The redirect **is** the answer, so `CheckRedirect` must refuse to follow it. Followed, the probe lands on `/watch` and reads its 200 — the same status a Short gives — and every video in the library classifies as a Short.
- Stored on `catalog.videos.is_short` as a **tri-state**: `NULL` = never asked, and that is what the pass selects on. A probe that fails (404, 429) writes **nothing**; recording it as "not a Short" would close the question forever on an answer YouTube never gave.
- **Unknown reads as "not a Short"** everywhere (`COALESCE(is_short,false)`). The backlog is thousands of rows, so treating unasked as suspect would empty Home while it cleared.
- `ProbeShorts` runs on `SHORT_PROBE_INTERVAL` (5 min, after `SHORT_PROBE_START_DELAY` of 2 min; zero disables). Bounded at 200 a pass, 4s apart, stopping after 15 consecutive failures — the same discipline as the metadata backfill and for the same reason: §8's block is on the address, not the endpoint. **The interval is idle time between passes, not the request rate**, which stays at one per 4s inside a pass; at 30 min the waiting was most of the wall clock.
- **The order is how long the feed stays wrong.** Candidates likeliest to be a Short go first: `duration BETWEEN 1 AND 180`, then unknown duration, then everything else — newest first within each. Every Short confirmed here ran 0–152s against YouTube's 3-minute cap, and unknown durations ride with them because a confirmed Short in this library has duration 0 (a flat listing carried none). This **orders** the work, it does not answer the question: a long video is still asked, just last, so a change to that cap costs a slow week rather than a wrong column.
- Recsys excludes them as a twelfth rule (`excludedShort`), **Home only** — search and the channel page still find them, exactly as a disliked video does. This is a statement about the feed, not about whether the video exists.
- **They do not arrive through `topics.yaml`.** Every source there ends in `/videos`, and YouTube's Videos tab excludes Shorts — verified: IGN's shortest listed entries (9s, 30s, 31s) all answer 303. They come in through `ExpandLibrary` (InnerTube related + search) and through subscribed channels' RSS, neither of which can be closed without closing what it is for. Hence a per-video question rather than a filter on the way in.

Applying `services/catalog/migrations/0011_is_short.sql` is required before running the new code.

### Videos upstream will not hand over

`MEDIA_STATE_UNAVAILABLE` — members-only, private, removed. Separate from `FAILED`, which means "the attempt did not work" and carries an offer to retry; that offer is what turned one members-only video into **13 download jobs in two minutes** (83 failed jobs over 10 URLs in the library).

- `domain.ClassifyUnavailable` (ingest) is the only place a yt-dlp failure is called permanent. It matches yt-dlp's own wording and **excludes anything mentioning a rate limit, a bot check, or "try again later"** — a temporary refusal recorded as permanent would bury hundreds of videos in one bad afternoon. Age-gating and geo-blocking are deliberately temporary: cookies or a route can answer both.
- Recorded in `ingest.unavailable_sources` (ingest's own schema — "can this URL be fetched" is ingest's question about upstream). **`Submit` refuses a recorded URL**, which is the one chokepoint every route in shares: play, prefetch, repair, scanner.
- Every path that meets upstream records it — Preview, comments, stream resolve, remux — because a video nobody has downloaded is met first by the player asking for a stream. Catalog is told through the service and marked `UNAVAILABLE`; a report the catalogue never received is finished by `ReconcileUnavailable` at start.
- Never retried automatically. **Pressing Retry on `/activity` clears the record**, because a members-only video does sometimes open to everyone later.
- HTTP: **409 + `{"code":"video_unavailable","reason":"members_only|private|removed|unavailable"}`**, never 500/502. Nothing is broken; YouTube answered.
- **A refusal that is only for now gets neither.** `POST /comments/fetch` answers **200 + `{"imported":0,"unavailable":true}`** when upstream declines, logged at WARN. It used to be a 500 — a claim that this system had failed — over "HTTP Error 403" on the one thing on the watch page nothing depends on; the console went red while the video played perfectly. It is not the 409 either: that means permanent, offers no retry and names a reason, and this video answers on the next press. The comment section shows the same line and the same Retry it already had for a failed request.
- Excluded from Home and up-next (`explainOne`), still reachable through search and the channel page.
- The player names the reason and offers no retry; the comments section is not mounted at all.

Applying `services/ingest/migrations/0004_unavailable_sources.sql` and `services/catalog/migrations/0010_media_state_unavailable.sql` is **required before running the new code**: the catalog `media_state` CHECK constraint rejects `UNAVAILABLE` until the second one runs.

### Phase 2 upgrade

Also fetch the 720p rendition YouTube already publishes and remux `-c copy` into HLS → real ABR at ≈ 0 CPU. "No transcoding" ≠ "no ABR"; the expensive thing is re-encoding.

### Films come from the household's Plex (2026-12-12)

The phone app's Films tab (app v0.3.0) and the web's Films page (2026-12-16)
read the household's Plex Media Server through the gateway; nothing else
talks to Plex.

- **The gateway holds the token, set from the app's Settings** (2026-12-13,
  `GET|PUT|DELETE /api/films/plex`), kept in `<configDir>/plex.json` (0600);
  no environment variable. A save is refused unless Plex answers with the
  address and token (`error`: `address`, `token` or `unreachable`); the token
  is never sent back, and an empty one keeps the saved one. The library is
  swapped whole at runtime (`films()`, an atomic pointer read once per
  request or pass; a background pass stops when it changes). The token goes
  to Plex in a header, never in a query string. No Plex, no films: the API
  answers 404 and the app hides the tab.
- **A film is a catalogue video** of kind `movie` or `episode` (migration
  0021), id `plex-<rating key>`. That is what gives films History, Saved,
  playlists, per-profile progress and narration with no new code. They never
  reach the feeds or the recommendations (`recordSignal` returns early).
- **Synced every 15 minutes**, at once on `POST /api/films/sync`, retried in
  30 s when the catalogue is not up at boot.
- **Subtitles are Plex's, on disk once**: a sidecar file read where it lies
  (inside the media roots only), an embedded text track pulled out by ffmpeg
  (Plex answers 501 for those). Vietnamese, then English, then the first.
- **The file is served with only the picture's positions in its index**
  (`internal/mkv`, 2026-12-28): VLC reads the whole index before the first
  frame and seeks by the picture's. F1 has 44 tracks and 88,788 positions,
  8 s of the Xiaomi television's processor; with the picture's 4,590 it opens
  in 2.1 s (8.3 before). The room left is a Void, so every other byte, the
  length and every range are the file's, and the file on disk is untouched.
  72 of the household's 73 MKVs were checked so, and by seeking; a file whose
  index cannot be read is served as it is (one is cut short).
- **Played as the file** (`/api/films/{id}/file`, ranges) **or through Plex's
  transcoder** (`/hls/start.m3u8?height=1080|720|480&audio=`). Plex ignores
  `audioStreamID` on a transcode, so the track is set on the part first; the
  decision call precedes the start; a profile's new transcode stops its last.
- **The browser's stream is Plex's, declared as iOS** (2026-12-16,
  `?quality=original&hevc=1`): the file's H.264 is copied, its HEVC too
  when the browser says it decodes it, and the audio converted; a 4K HEVC
  film for a browser without HEVC is converted to 1080p H.264. Measured in
  `docs/films-web-plan.md` (Unit 0). **A session nobody reads is not
  throttled** (a quarter of a 23 GB film onto the internal disk in
  seconds), so the web player ends it: `POST /api/films/hls/stop?film=` on
  closing, on leaving the page and on another video, ending it only while
  it is still that film's.
- **Each Plex segment is asked on its own connection** (`DisableKeepAlives`
  on the stream client): after a player gave up on a segment, the next one
  asked over the same kept-alive connection hung (a seek waited 241 s; 0.94
  s on a new connection). Inferred from the experiment, not from Plex's
  source.
- **Artwork falls back**: Plex lists art it cannot serve (404), so a backdrop
  tries the art, then the thumb.
- **English is fetched, not translated** (2026-12-13): `Accept-Language: en`
  answers with each item's English title, tagline, summary and genres, asked
  of Plex's metadata provider by its `plex://` guid after a sync and kept in
  `films-en.json`. Anything not known yet answers in the library's language.
  **Every film row that leaves the gateway goes through `filmRow`** (the
  catalog keeps the library's words): a handler returning catalog videos
  calls it, or an English app reads Vietnamese there (up next did).
- **Deleting goes through Plex** (`DELETE /api/films/{id}`, a movie or an
  episode only), which removes the file; the sync after it is what takes
  it off the tab. Never delete files from the library's folders directly.
- **A stream's audio track says its codec**: the phone's VLC has no TrueHD
  decoder, and the app routes such a track through the transcoder.
- **Go's JSON decoder matches field names without case.** Plex sends `guid`
  (string) and `Guid` (array) on one item; until `Guid` was declared on its
  own field, the array landed on the string and every film page failed.
  Declare both whenever a wire object carries two keys that differ in case.
- **A WebVTT cue under an hour has no hours** (`MM:SS.mmm`); read it, or a
  film's narration starts at 1:00:00.

### The search agent (2026-12-20, branch feat/agent-search)

The phone app's search is an agent (`/api/agent/search`, NDJSON), built in
the gateway; the plan, its review and what was built are in
`docs/agent-search-v2-plan.md`.

- **On the web too** (`/ask`, `features/agent/`): a question typed in the
  search box and sent with Enter goes to the agent while this browser's
  switch is on (Settings → Search, localStorage, on by default); a title
  picked from the suggestions still searches its words. The conversation is
  the profile's kept one, then what is asked on the page; the URL forgets
  `?q=` once it is asked. The answer's ①② open its cards; a passage opens at
  its second (`/watch/<id>?t=`, `openingSecond`); its sound cues are never
  shown (`answerParts`, the app's rule).

- **A change to its prompt, tools or model is run against the catalogue**
  (`scripts/agent-catalog.py run`, then `compare` with the last graded run),
  and the answers are read and graded, not only checked: the unit tests script
  the model, and a check passed the wrong lamp.
- **Two model calls.** Call 1 chooses tools from a registry with native
  tool calling (`agent_registry.go`, plus plugin tools and `confirm_action`);
  the tools run side by side (6 s); call 2 streams a choice line, then an
  answer citing the numbered results. The server sends the answer's words
  (the model's), but every fact it states as a code (`fact`, `status`) is
  still worded by the client. The old pipeline stays behind
  `data/agent-pipeline.json`.
- **The conversation is the gateway's**, per known profile,
  `data/agent/conversations/<hash>.json` (300 turns kept, 10 read, 30
  shown), cached in memory and read again when the file changes by hand.
- **Meaning search lives in the catalog.** pgvector in the `catalog`
  schema (`db/bootstrap.sql`, migration 0022), `services/embed_server.py` on
  :8188 (multilingual-e5-base, loaded at start and kept: dropping it
  when idle gave no memory back and cost the next question 4 s, 2026-12-26;
  one encode at a time), and a background indexer that embeds titles, then
  one caption track per video, in requests of 16 passages so a person's query
  waits under a second behind it. `hnsw.ef_search` is 200 on every catalog
  connection: the default 40 capped nearest-100 queries at about 40 rows.
- **Time is a filter, not a sort.** A question about today or this week
  asks YouTube's own upload-date filter (`SearchRequest.uploaded_within`);
  sorting a relevance search by date found videos up to two years old.
- **The television asks out loud**: `POST /api/agent/hear` turns the
  remote's recording (a wav, at most 2 MiB) into words through the
  household's speech-to-text service, the R1's on :8001 unless
  `data/agent-hear.json` names another; the app says the answer through
  `POST /api/tts`. A phone dictates on itself.
- **"Tiếp bộ phim" plays at once, with no model** (`carriesOn`,
  `carriedOn`): the latest film or episode they are in the middle of. A
  series is one thing being watched, at its latest (`latestOfEach`,
  `seriesOf`: the words before "Tập N", as a last episode is "Tập 47 Cuối"),
  and the episode after the one just finished counts from when that ended.
- **What was watched on a day is read from the day's watch reports**
  (`watch_history` with `day`, over recsys's signals), never from the
  history, which keeps only the last time each video was seen. Days are the
  calendar's at home (`agoText`), and which episodes of a series is counted
  here (`bySeries`): the model counted them wrong.
- **No question waits for a plugin to start**: they are started with the
  gateway (`RunAgentPlugins`), and one not ready is left out of the question
  (2026-12-26, CHANGELOG).
- **An answer being made is never silent**: a blank line every three seconds
  (`agentStream`), since the Android app hangs up after ten without a byte.
  Nothing writes to the response but the stream (2026-12-26, CHANGELOG).
- **What the house can be asked is a service set on the web**
  (`agent_services.go`, `data/agent-services.json`, 0600), never code written
  for one house: a name, when to use it, an address, headers and params, and
  how to read it in plain words. Each is a tool `service_<id>` the gateway reads
  itself, GET only, 5 s, 4,000 characters. What may fill a `{blank}` is said
  in the blank's own description (`saysOf`): in the tool's alone it was ignored,
  3 times in 3. A service's answer never opens a second round of tools, or a web
  page could switch the lights. Its keys are masked on the way out, redacted from
  answers and errors, and never follow the address to another server.
  macOS refuses the launchd-started gateway the LAN ("no route to host"), so
  such an address is asked again by a Python child (`lan_get.py`), which is
  allowed.
- **Home Assistant is the one plugin**, an MCP server the gateway starts
  (`data/agent-plugins.json`, `services/agent_plugins/ha_entities.py`): `find`,
  `state`, `control` over **the named devices only** (`data/ha-devices.txt`, one
  `location,name,entity_id` a line); an empty list is nothing. They are listed in
  `control`'s description: the agent has one round of tools a question, so a
  device found first could never be set in the same turn (measured: "bật quạt
  phòng của mẹ" ran only `find`). A turn whose calls only read the house gets a
  second round (`onlyLookedAtHome`). It acts at once, as the R1 does; a plugin
  without `"actsAtOnce"` waits for a yes in the next turn, within 5 minutes,
  taken from the store before it runs so it can never run twice. A device is
  named in the answer as people call it, never by its id. Its page is
  `agent_plugin_settings.go`; the device picker asks the plugin's `entities`
  tool, hidden from the model.
- **The TTS engine serves whoever is waiting most** (`tts_gate.go`): a line
  somebody waits to hear now and tied to no video (the agent's answer, a
  voice's sample) goes before a watched video's narration, which goes before
  a video nobody watches. On the television the video is only paused while
  the agent answers, and its pass, still polled, kept the engine.

### Short TikTok videos (2026-12-29, `services/clips`)

For the phone app's TikTok tab and the web's `/tiktok`, and for nothing else. A clip is not a video of
the catalogue: it reaches no feed, no history and no recommendation, and the
clips service (:8189, schema `clips`) owns it from the finding to the bytes.

```
GET  /api/clips/next?count=&have=     unseen, on disk, the countries chosen by their shares
GET  /api/clips/covers?count=&keep= to pick from (the TV's Home): keep's own first, while unseen; offers nothing
GET  /api/clips/{id}/file | /cover | /avatar    bytes in ranges, passed through
POST /api/clips/{id}/speech?voice=&style=   speak its first lines before it is swiped to
POST /api/clips/{id}/view             {watchedSeconds, loops, picked}; safe to repeat
PUT  /api/clips/{id}/reaction         {"reaction": "like" | "dislike" | "none"}
PUT | DELETE /api/clips/{id}/saved    GET /api/clips/saved?offset=
PUT | DELETE /api/clip-channels/{handle}    GET /api/clip-channels
GET | PUT /api/clips/genres           {"keys": [...]}; empty is every genre
GET | PUT /api/clips/regions          {"keys": [...]}, of vn, us, kr, jp; empty is refused
```

- **`Next` never waits for TikTok.** It chooses among the files that are here.
  The `Keeper` finds and fetches ahead of it: 40 for a profile at rest, 100 for
  one swiping, of each country as much as its share.
- **A profile has Vietnam alone until it ticks more, and nothing ticks one for
  it.** Those ticked share the clips by how long each one's hold (`shares`),
  starting from the languages of the last 100 videos watched on Mytube, films
  left out (`Lean`; YouTube seldom says where a video is from, and of 40
  channels' own pages the language gave the same shares within .01). None is
  under a tenth. English counts as American.
- **Four clips in five are of channels followed** (`Choose`, since 2027-01-01),
  one in eight of those being news of the last two days. A channel is drawn as
  often as it is liked and then gives its best clip: the best of all channels,
  as it was, gave 403 views to 60 of 476 followed. News gives its newest. Of
  the other fifth half is of channels liked and not followed, half the best of
  a genre. 250 clips replayed on the household's own data went from 41 % to
  82 % followed and from 170 channels to 211.
- **A channel comes again after twenty clips** (`between`), and sooner only
  when its country has no other left. This goes before the four in five: who
  follows five channels has each once in twenty.
- **The countries' clips are shuffled together** (`chooser.inRegion`): each clip's
  country is drawn by the shares, whatever came before. Each in turn, and then
  a run of each, were both tried and both felt like a pattern.
- **A country held less is pulled back by its most viewed clips**, the top tenth
  by views of all found there: every pick of one at the least share, half of
  one under an even share. They are few (some 27 in Japan on the first day), so
  ordinary clips follow when they run out. Channels followed or liked are not
  held to it. A country not chosen is not shown even of
  a channel followed (`Taste.Hides`), nor read by the keeper while no profile
  wants it. Adding one takes a line in each of `domain.Regions`,
  `ofLanguage`, `sweeps`, `places`, the two wire maps and the weekly report's
  names, and a migration for the two CHECKs on
  `region`; a test fails for each one forgotten.
- **A clip seen is never offered again.** Views are kept for good, a clip
  somebody saw is never forgotten, and the phone names what it holds and has
  not yet reported (`have`). What one device was sent in the last day another
  is given only when nothing else is left (`JustOffered`).
- **Clips for children and school pupils are hidden** (`Clip.ForChildren`), as
  they are by their hashtags, unless the channel is followed: Roblox and
  Minecraft, cartoons, exams, a teenager's year of birth. Of 362 watches the 37
  such clips were gone past within 3 s in 38 %, the rest in 22 % (p 0.04).
  TikTok marks no audience on a clip, so one that says nothing gets through.
- **A channel disliked once is hidden**, until the dislike is taken back or the
  channel is followed (`Taste.Hides`).
- **A channel liked is read for more** (`Taste.Favourites`): one like, one save
  or one long watch is enough. It is asked for its newest clips within a minute
  and every six hours after, as a followed one is, three of them are kept ready
  whatever else is. Of a followed channel's news only that of two days counts
  towards the three, or last week's would keep today's out. When each channel
  was last asked for is kept over a restart (`channel_reads`). A watch is judged in
  seconds as well as in shares (`feeling`): of the first 52, none reached 30 s
  and 19 passed 10.
- **A taste is read by feeling** (`Watched.feeling`): what each watch says for or
  against. Reading it by the seconds a genre holds was tried beside it for 700
  watches and made no difference (1.02 times as long, 0.97 to 1.08).
- **Mytube leans the genres too**: the one watched most there comes half as
  often again until its clips are watched, then ever less. It is read again
  daily, by the first ask, with 500 ms at most; a failure is left for ten
  minutes. Only the first reading guesses the ticks. The other way, from clips
  to the videos recommended, waits for the recommendation trial's end
  (2027-01-26).
- **A genre not ticked is not shown** (`Taste.Wants`) but of a channel followed,
  or when nothing else is left. One clip in eight was from outside the ticks, and
  a genre that held long counted as ticked: an unticked genre came 110 times in
  three days, without one like.
- **A weekly report proposes, and changes nothing** (`scripts/clips-report.py`,
  sent to the household on Sundays from outside the repository): only what 30
  clips on both sides show beyond chance, for all the questions asked together.
- **Not done: clips like the ones somebody liked.** Tried on those 52 watches:
  how alike a clip's words are to the ones watched longest ranked them hardly
  better than chance (rho +0.13, p 0.19), with no like yet among them.
- **A clip's captions are kept as a video's** (`clip-<id>` in the library,
  `mediaroot.ClipFolder`), so translating, narrating and the four voices are the
  video's own code. They and the channel's picture come from the page yt-dlp
  reads for the clip: yt-dlp itself says a TikTok clip has no subtitles. Only
  the language spoken is kept, never TikTok's own translation. These folders
  go with their clip.
- **The sweep takes one clip after every video**, or clips would wait behind a
  queue the caption prefetch never lets end. `speech` makes the first 15 s of
  the next clips' lines, translated ones only, behind whatever is waited for.
- **What TikTok lists goes by the address that asks.** The Vietnamese clips are
  asked for from here. The American, Korean and Japanese ones go through the household's
  proxy with `__cr.us`, `__cr.kr` or `__cr.jp` after the user name, a connection a tab, for one address is often
  refused and the next is not. Only listings go there, never a video, and a
  listing stops where its country's third of 5 MB a day does (`sweeps`): Japan answered all 21 tabs,
  for 2 MB, so eight are asked for. With the
  proxy off there are only the channels named in `cmd/clips`.
- **TikTok names none of its 21 tabs.** `domain.Categories` was read off the
  hashtags under them, and a hashtag that says more wins (`GenreOf`).
- **Files live in the library, in `short/`, under its one limit** (see
  Eviction), saved clips kept for good. The service makes room for nothing
  itself; it says what may go: what somebody has seen, never one saved, seen
  within the hour, fetched within six, or waiting in another profile's queue
  (`offers`, a row a profile: one mark a clip let one person's watching delete
  it under another's thumb); one nobody has seen, after two days. It makes
  `short/` and never the library, so a drive that is away is not replaced by the
  startup disk. A `short/` that is empty is a shelf that is empty: move the
  files with the service stopped.
- **Every clip is brought to -16 LUFS** in two passes, its picture copied. They
  come from -8 to -25, which is a hand on the volume at every other swipe.
- **The cover is the file's own first frame**, so nothing moves when the picture
  takes its place, unless that frame is black: then the frame most like the first
  four seconds (`covered`).

## 4b. Code conventions

- **All source code, identifiers, comments and commit messages MUST be in English.** Chat happens in Vietnamese; the artifacts do not. That rule is unchanged and the reasoning behind it is untouched.
- **In-app copy is a translation key, and the app speaks English and Tiếng Việt** (2026-08-22). This narrows the rule above, which used to include UI copy and so forbade the household reading their own library in their own language. English is still the source: every key's value is authored in it, and `vi.ts` is a translation kept beside it.

### Half-translating is the failure, so it fails the build

The ask was not "translate the app" but "do not leave English lying around", so the guards were built before the translating. **Three layers, because each sees something the others cannot:**

1. **Typed keys** — `CustomTypeOptions` gives `t()` the key union, so `t('nav.acount')` does not compile. Proven by compiling it deliberately. It caught something real on the way: `Item.label` was typed `string`, wide enough to hold a typo that would then render the key itself on screen, in both languages, reported by nothing.
2. **`dictionaries.test.ts`** — catches what the type cannot: an *extra* key left by a one-sided rename, and a value still in English. Its exemption list is four entries and each carries a sentence; two candidates it started with turned out to translate perfectly well.
3. **`untranslated.guard.test.ts`** — a source scan, and **the only layer that can see the fault the request was about.** A string that was never extracted is not a missing key; it is a literal in a component that renders in English while nothing reports it. Proven by putting one back and watching the build fail with `pages/HistoryPage.tsx:15 [jsx-text] Watch history`.
   - Narrow deliberately: JSX text, `aria-label`, `placeholder`, `title`, and quoted literals **starting with a capital** — which is what separates copy from Tailwind class lists, since those have plenty of spaces and no capitals. Measured over the whole app: 170 literal matches, every one real copy, no false positives.
   - **It once missed single words, and that shipped a half-translated app.** The gap was written down as a deliberate trade — "Save" on a button would be caught by review. It was not: most of an interface *is* single words, so the guard went green while the tab bar, the chips, Subscribe, Share, Sort by, and every settings heading were still English, and the person who found out was the one using it. **A guard that passes on the failure it exists to catch is worse than none**, because it is also believed.
   - It now takes **any capitalised quoted string** and enumerates what is *not* copy instead: SCREAMING_CASE, hyphenated header names, identifiers written as strings, and anything being compared or switched on. Naming the exceptions is checkable; guessing at the shape of copy is not.
   - **Template literals are scanned too, and that was the second hole.** The rule read `'` and `"` and not backticks — which is exactly where copy goes the moment it interpolates anything, and interpolating copy is a *sentence* rather than a label. Eleven were live while every check was green: "View more (3)", "Playing from …", "Writable. 235 GB free, 914 videos already there.", and two toasts carrying `job${count !== 1 ? 's' : ''}` — an English plural rule, in a language with none.
   - JSX text is scanned in `.tsx` only — in a `.ts` file `Promise<Response>` has the same shape — and expressions containing an operator are skipped, since `{count > 0 && …}` leaves "0 && count" between two brackets.

### What the translation is, and is not

- **Written, not converted.** Vietnamese drops the subject wherever the context carries it and English cannot, so "they belong to the whole household. This cannot be undone" is "chúng là của cả nhà. Xoá rồi không lấy lại được". Carrying every "they", "this" and "it" across is the surest sign of a machine.
- **The formatters carried the most English and the least visibly** — not labels but return values on every card: "248 views", "3 days ago", "4.1M subscribers". They carried English *grammar* too: `formatRelative` appended an "s", which applied to a language with no plural gives "3 ngàys trước". Language is a parameter, the functions stay pure, and components reach them through `useFormat()`. English marks the past before the unit and Vietnamese after the phrase, so relative time is two shapes rather than one shape with a substituted word. Counts use N/Tr/T; dates go through ICU with `vi-VN` (`22 thg 8, 2026`) rather than a table of month names.
- **Technical terms stay English** — Equalizer, HLS, Remux, Reverb, Preamp, Base URL, API key, Picture in picture. Somebody opening the equaliser already knows the word and "bộ chỉnh âm" teaches nobody anything; the sentences *around* them are translated.
- **The server stopped writing prose.** It sends codes — `media_root_unavailable`, `delete_self`, `delete_last` — and the client maps them. It cannot know what language the viewer reads, and translating on both sides would be two sets of words that agree until one changes.
- **A module constant cannot call a hook**, so the sidebar's items, the phone settings rows and `bare-screens.ts` carry *keys*, resolved where they are drawn. Likewise a pure helper: `describeVideo`, `supply`, `unavailableCopy` and `serverCopy` take the translator as an argument rather than becoming components.
- **`infrastructure/` never translates.** A repository has no business knowing what language anybody reads; it throws, and the screen that catches decides what to say.
- **The choice lives in `localStorage`, per device**, read at module load before the first paint — an effect would show English for a frame and swap. `navigator.language` decides for a machine nobody has set up, falling back to English.
- **`documentElement.lang` follows the choice**, because that is what a screen reader picks a voice from: left at `en`, Vietnamese is read by an English voice, which is unintelligible rather than merely wrong.
- **Each language is named in its own words** in the switcher, always. Somebody who pressed the wrong row is looking at an interface they cannot read, and "English" written in English is the way back out.
- **Tests run in English**, pinned in `test/setup.ts`. The 179 assertions that read visible text describe behaviour, not translations; rewriting them to look up keys would make each require a trip to the dictionary and catch nothing the three layers miss.
- **`logview` and the two probe pages stay English.** logview reads six services' English logs, and translating the frame around them is half a job; the probe pages are instruments, not the app.
- Go: standard layout per service — `cmd/`, `internal/domain`, `internal/usecase`, `internal/adapter`.
- Frontend: feature-sliced. `ui/` never calls `fetch` directly.

## 5. Frontend

**Vite + React + TypeScript + plain Tailwind + TanStack Query.**

- **No shadcn/ui** — components are built against the design tokens in `design-system/local-youtube/MASTER.md`, which were read off YouTube's own desktop while this was built (see §2 on why those screenshots are no longer in the repository).
- Use the `ui-ux-pro-max` skill when designing or building UI.

### Feature-sliced structure

```
src/features/<feature>/
  domain/          # entities and plain types, NO React import
  application/     # use cases: hooks calling repositories, knows no HTTP
  infrastructure/  # repository implementations: call the gateway's REST API
  ui/              # components
```

`ui/` never calls `fetch` directly. That is what makes `/tv` (Phase 3) a rewrite of the `ui/` layer only.

### Checklist: a sideways row reaches the edge

For every new or changed page, sheet or row, before calling it done: scroll each
row to both ends, on a phone's width and a desktop's, and look at its edges. A
card is only ever cut by the screen's edge, the sidebar's or the sheet's. The
page's margin goes **inside** the scroll, and the numbers match the parent's: in
`px-4 min-[700px]:px-6`, the row is `-mx-4 px-4 min-[700px]:-mx-6
min-[700px]:px-6`. A `-mx-3 px-3` there left the film rows 4 px short on a phone
and 12 on a desktop. The app has the same rule for its phone and its television.

### UI principle: RENDER NO DEAD BUTTONS

Every element either does something real or is dropped.

| YouTube's original | Here |
|---|---|
| Create (+) | → "Add video" (ingest entry point) |
| Notifications + badge | → ingest events |
| Downloads | → Storage |
| Explore / chip filter | → driven by real tags and categories in the catalog |
| Watch later | Real. Its own list, per member, and its own page |
| Playlists | Real. Per member, made here or imported |
| Subscribe | Real in P1: adds the channel as a live ingest source |
| Share | → the YouTube link (`video.sourceUrl` or `https://www.youtube.com/watch?v=<id>`) |
| Your videos, YT Music, YT Kids, footer, Shorts, Live | **DROPPED** |

**Watch later and Save are two different intentions and two different controls.** Watch later is a note about what to do next and clears itself once the video has been watched; Save keeps the file on the disk against the eviction sweep and never clears itself. One control could not mean both.

- `catalog.watch_later` and `videoSelect`'s read of it have existed since `0001_init`, so every video has always reported `user_state.in_watch_later` — **nothing could write it**, so it answered false for everybody, forever. The account import read `:ytwatchlater` and stored its videos as ordinary ones, so a list somebody had built deliberately arrived as an anonymous handful of new videos. Nothing here is new but the writing and the page.
- **Not told to the ranker.** Putting something aside is not a statement about taste, and unlike a like it is meant to be undone.

**Watch later is a read-only mirror of the member's YouTube account.** Nothing in this app edits it — no add, no remove, no write route at the gateway — because an edit here would be reverted by the next account scan, which is §5's dead button reached through a control that appears to work for an hour. It sits in the **Account** sidebar group, apart from Saved and History, which are this library's own records and can be changed. That group was called *From YouTube* and meant exactly "read-only mirror"; it now also holds the profile and the YouTube connection, so the promise moved from the heading onto that item — see "The account has one place" below.

~~**Playlists are a read-only mirror too.**~~ **Not any longer** (2026-09-02). The gateway grew the four writes the schema was always built for, and both clients grew the screens for them: a playlist is a row in this household's own table, and one imported by a scan and one made here are the same kind of thing once it exists. Renaming and deleting are offered on the playlists page, taking a video out on the playlist's own page, and putting one in through **Save to playlist** — which is the bookmark's press now, on a card's menu and on the watch page's pill. See "The bookmark asks which collection" below.

- **The mirror removes as well as adds — but only as far as the read actually saw.** The read is bounded (`playlistItemLimit` = 50, `accountFeedLimit` = 50), so a long list comes back truncated, and mirroring a truncated read would delete everything past the cap. `complete` — the caller's answer to "was this the whole list", true when fewer than the cap came back — decides: a complete read replaces the contents *and rewrites the positions* to match upstream, a truncated one only appends. An **empty** answer never removes anything: a list that answers with nothing is far likelier to be a refusal than a list somebody emptied.
- **A playlist deleted upstream is deleted here** (`PruneImportedPlaylists`), and that is not optional: nothing in this app can delete one, so without it a vanished playlist stays for ever. Same guard — an empty answer prunes nothing.
- **A playlist is read whole, not fifty deep.** `playlistItemLimit` began as `accountFeedLimit`, which is right for a feed — read from the top for what is new — and wrong for a finite list somebody assembled: this household's playlists hold **1186, 776 and 139** videos and every one arrived with 50. The cost is a page fetch per hundred entries rather than a request per video (measured: 1186 in 8s, one invocation), so the cap bought nothing. It also broke the mirror in silence — `complete` means "the read saw the whole list", so at 50 every longer playlist was permanently read-in-part and could never have anything removed.
- **A limit above the ceiling gives the ceiling, never the least.** `ListAccountFeed` clamped anything over 200 back to **50**, so raising the caller's depth changed nothing and said nothing; the playlists came back at exactly 50 a second time before it was found.
- **The first fill takes them all; only re-reads are rationed.** Two different costs, and conflating them was a mistake: four a pass exists so this is not thirty credentialed requests *an hour*, but filling the library happens **once** — 28 requests three seconds apart is shorter and slower than an ordinary hour of the anonymous scanner. So never-read playlists are all read in the pass (`firstFillLimit` = 60, a ceiling not a target) and already-read ones are refreshed four a pass. Two queries, so neither can quietly return the other's rows.
- **A playlist upstream lists but will not open is asked once.** Measured: **10 of this household's 27** answer `"YouTube said: The playlist does not exist"` when fetched by URL — reproducibly, minutes apart, with a live session. `playlists.unavailable` records it, matched narrowly on YouTube's own wording so a network error never buries a readable list. Without it each costs a request every pass for ever and sits at the front of the unread queue ahead of playlists that could have been read.
- **The scan runs detached and reports progress from the server.** A first fill takes minutes, so `POST …/scan` answers **202** and the browser polls `GET …/scan` — which is what makes reloading the page mid-pass harmless. The status is in memory on purpose: a pass cannot survive a restart, so neither should the claim that one is running.
- **The button scans whoever pressed it; the hourly timer scans everybody.** It sits on a screen about *your* account, and on a house of five it was quietly spending four other people's request budget.
- **"Not read yet" is said out loud.** Contents are read four playlists per pass, so a freshly imported one is empty for hours; an empty playlist reads as broken rather than pending, and `items_synced` is the difference between the two.
- **Opening a video from either list plays *that list*.** `?list=playlist:<id>` and `?list=watch-later` join the queue kinds the URL already carries (`queue.ts`), so next is the next entry and the rail names what it is playing from. Without it a playlist was only a way of finding something to leave it by — press next and you were in the recommender.
- **Watch later is built to match the playlist page exactly**: same heading and count, same grid, same card variant, same behaviour on opening. They are the same kind of thing, and any difference between them is one the viewer has to learn for no reason.
- **A card in either page is the same `fromYouTube` variant.** Two variants would be two chances for the two pages to drift; the menu offers only what belongs to this library — mark watched, and Save.
- On a phone they live under **From YouTube** at the top of Settings, beside Library. The bottom bar is full at six, and what earns a place there is what you move between while browsing.

**Playlists are per member, and Watch later is not one of them.** A playlist has a name, is created and can be deleted; Watch later has none of those, so as a row in `playlists` it would be a playlist that is not one — and YouTube keeps them apart for the same reason.

- `playlists`/`playlist_items` fall on the per-user side of the schema, next to `watch_progress`, `reactions`, `subscriptions`, `watch_later` and `saved`. Importing one member's YouTube playlists into a shared table would repeat exactly the defect `0014_saved.sql` was written to fix. Sharing later is a column; splitting a shared table apart afterwards is a migration nobody wants to write.
- **`position` is carried, never derived.** Filled from the order an import returned, appended to at the end, and taken from the playlist's own `max(position)` rather than its length — removing the third of five leaves four rows whose positions still run to five, and counting would hand the next addition a position another row already holds. Drag-to-reorder has no column left to add: this is that column.
- **Ownership is part of the lookup, not a check after it.** A playlist belonging to somebody else is indistinguishable from one that does not exist, and a check written separately from the query is one that can be forgotten at the next call site.
- Opening a playlist queues **no downloads**. §2's budget is 300 GiB and there is one worker slot; a 200-video list fetching itself is the fault the live-broadcast rule already exists to prevent.
- **Imported by name every pass, read a few at a time.** The playlist list is one request; each playlist's contents is another, and this household has 30. Reading them all hourly would be thirty named requests an hour against the address §8's risk 6 is about — so `playlistsPerPass` = 4, stalest first (`items_synced_at`, NULL first), which walks the set in under a day. `items_synced_at` is separate from `updated_at` because the latter moves whenever anybody edits the playlist here, and a list somebody added to this morning would look freshly synced.
- **`WL` and `LL` are refused.** YouTube reports Watch Later and Liked videos in that list; both already arrive through their own feeds, and Watch later is not a playlist here at all.
- **A playlist's contents are read *as the member*.** §6b's rule is narrow, not absent: listings carry no credentials except where the listing *is* a member reading their own account — and a private playlist plainly is one. `ListAccountFeed` takes a URL as readily as an alias, so it is the same call the other feeds make.
- **The import appends and never removes**, the same rule as subscriptions. Verified against a live session: 30 playlists listed, 28 imported, 4 read on the first pass (Luke Music 50/50, random 15, sound 10, Home assistant 5).
- Requires `0015_playlists.sql`, `0016_playlist_sync.sql` and `0017_playlist_unavailable.sql`.

**A cookie's stated expiry is worthless, so nothing counts down to it.** Read from a real jar: the session cookies — `SID`, `HSID`, `SSID`, `SAPISID`, `__Secure-1PSID`, `__Secure-3PSID` — all carry expiry **June 2027**, over 400 days out. Both household sessions died the day that was measured. Google invalidates server-side and the file never learns, so a countdown from those timestamps would read "402 days left" on a session that stopped working that morning.

- What works instead is noticing quickly and saying so: two authentication failures retire the account, an expired one hands out no cookie path at all, and `CookieExpiryBanner` says so for the member it belongs to.
- **The banner lives in the settings screens, not app-wide, and it is inside the scroller** (2026-08-21). Both halves were wrong before, and the second one hid the first.
  - It was rendered in the shell's flow *above* `<main>`, on the reasoning that it belongs above everything. The top bar is `absolute inset-x-0 top-0` and moves for nothing, so the banner took **44px at the very top and was then painted over by it** — measured: banner `top=0 h=44`, header `top=0 h=56` over it, `<main>` starting at 44. Every page began 44px low, which is what a viewer sees as a gap under the search bar, on the phone and the desktop alike since it has nothing to do with the safe area. **This household's session expired on 2026-08-16 and nothing said so for five days.** A warning that cannot be seen is worse than none: it costs the room and gives nothing back.
  - This is the **fourth** thing to learn that the top bar's height belongs in exactly one place, and that place is the scroller — after `WatchPage`'s reserve and the chip row twice. Anything in the shell's flow before `<main>` displaces every page, and the bar cannot move aside to make room.
  - **Narrowed to `/settings` by decision, and the cost is real**: a full-width bar on every page spends 44px of every screen repeating one message, and nobody now meets this until they go looking. If that matters, the answer is not to widen it back — it is a mark on the way in, on the avatar or on the Settings row, which costs no layout at all.
- **Anything waiting on the import says so in its own words.** "Not read yet" becomes a lie the moment the session dies — nothing is coming on the next pass, because there will not be one. The playlists and Watch later pages say "Waiting for a YouTube session" instead.
- **Session state stays per member.** One person's is not another's business (`accounts.go`), and the member who can fix it is the one who already sees the banner.
- **Do not exercise a live cookie file by hand — copy it first.** Three times in one day both sessions died within minutes of manual `yt-dlp --cookies data/cookies/*.txt` runs against the jar the service was using; the third time was five minutes after measuring two playlist sizes that way. Three for three is not proof — Google also simply does this — but the cost of being wrong is a dead session for the whole household, and the cost of the precaution is `cp`.

### TikTok on the web (2026-12-29, `web/src/features/clips`)

- **The browser scrolls, three `<video>` elements play.** Scroll snapping turns
  the pages; the elements are made once per page load, stand in the pages near
  the one showing (its number modulo three) and are never made again, because
  Safari grants sound to an element, by a press, and a swipe is no press.
- **What lies over the clips is inside the scroller**, sticky, and first in it: a
  swipe begun on a button turns the clip.
- **The wheel and two fingers are ours** (`WheelTurns`, `useClipGestures`), with
  listeners that are not passive; the browser would turn several pages for one
  roll of a trackpad, and zoom the page.
- **A clip is reported seen as it is turned to, and how long as it is left**, under
  the profile it was watched in, whoever is chosen by the time it is sent.
- **The clip's level is `video.volume`.** Only where that does not stick, an
  iPhone, does a clip go through the audio graph, from its first spoken line and
  only once the graph runs: routed into a sleeping one, the picture stands still.
  Every press wakes the graph (`ClipDeck.unlock`), for an iPhone allows it nowhere
  else.
- **A pause is not always somebody's**: Chrome pauses a clip that will not load,
  after its `error`, and that one is the watchdog's to open again or pass.
- **A window made another size moves the pages, and rests, before the size is
  told** (`scrollend` before `ResizeObserver`): the page is read only at the
  height it was measured for, or a phone turned over turned the clip.
- **A clip stopped from outside says so** (headphones out, a call), or the next
  press only catches up with it. **A key held down turns one clip**, for a clip
  turned to is a clip seen.
- **A finger drawn by a test keeps its own clock** (`e2e/clips.mjs`): moves 50 ms
  apart are a finger that has stopped, and the page swings back.
- **The video player `yields`** while the page is a clip's (`isClipsStage`): paused,
  unseen, no countdown, no keys, no lock screen, and no `play()` of its own. A new
  way of starting it must ask that first.
- **Two switches are the video player's** (`caption-prefs.ts`, `narration-prefs.ts`),
  read again when it is given the screen back. Whether a clip fills a phone, the
  voice its translation is read in and the tab itself are this browser's
  (`clip-prefs.ts`).

### Films on the web (2026-12-16)

- **One Films entry** in the sidebar and the bottom bar, after TikTok, only
  while the gateway's Plex answers (asked once per load, never taken away
  mid-use). `/films` is the phone app's tab: Continue watching and one
  shelf per library (`tabShelves`; genres are not shelves of the tab), no
  hero (2026-12-21). A library's heading opens it as a row per genre
  (`genreRows`, from the cards' `genres`), a genre's heading its grid
  (`/films/shelf/:key?genre=`), both filtered as typed; `/films/:id` opens a
  film as a blurred overlay (`BlurOverlay`, the agent's) over the page it was
  chosen on, backed by its route, so Back closes it and a pasted link opens it.
- **The Films pages keep the top bar** (search, the avatar), on a phone too,
  as Home does (2026-12-21); the tabs stay at a phone's foot, a film's cast
  is a sideways row.
- **Plex's stream goes through hls.js on an iPhone too**, on Apple's
  `ManagedMediaSource`: Safari's own HLS stalled or went black whenever the
  stream began mid-film. The seek bar reads a finger itself: iOS's range
  input does not move to a tap and keeps a drag for itself.
- **A film plays in the one global player** as a `film` tier, so subtitles,
  narration, the keyboard, progress and resume per profile come with it.
  Plex's stream goes through **hls.js on every browser, Safari and iOS
  included**:
  Safari's own HLS refuses HEVC in MPEG-TS. hls.js sends `X-User-Id` with
  a film's playlist, or every profile would share one stream slot.
- **Quality and audio track are the device's, per film**
  (`yt-film-choice-v1`, the app's `FilmChoice`), read before the first load;
  a change reopens the stream at the same second. A film's next is the
  server's up next (an episode's next episode, after a 10 s count), never
  the YouTube videos that fill in for anything else.
- A search shows matching films in a row above everything else; Settings →
  Plex sets the address and token.

### Player behavior

- Two stacked `<video>` elements. The new source is prepared hidden and swapped in at `now + 0.6s`.
- Autoplay: if blocked, stay on the first frame; do not self-mute.
- Controls hide after 3s (mouse) / 5s (finger). Mouse click = play/pause; touch tap = show/hide controls.
- Touch bar trims the volume slider and collapses subtitles/quality/narration/autoplay into a ⚙ button. The ⚙ panel portals to `document.body`.
- Fullscreen/PiP: prefer `webkit*` APIs where they exist.
- Mute preference is written only by the mute button and volume slider, not from `volumechange`.
- Leaving fullscreen on iOS may pause the video; restore playback state on exit.
- A finished/unfinished video state is persisted locally (`last-watched.ts`). Reopening the app offers the miniplayer paused.

### Speech is a URL, and the protocol is OpenAI's (2026-08-22)

**The synthesiser used to be `http://localhost:8002/tts`, written into `tts.go`, speaking a shape of its own.** That is fine for one machine and it is the whole obstacle for anybody else: the service lives in a *different repository* (`robot-esp32/services/vieneu_server.py`, reached through `$HOME`), so somebody cloning this one gets `narration will be silent` and has nothing to point at instead.

- **VieNeu learned the protocol; the app did not learn VieNeu's.** `POST /v1/audio/speech` was added to that server beside the `/tts` it already had, so this app speaks exactly one dialect and the endpoint is a setting. Anyone with an OpenAI key — or any of the many services that copy its shape — types a URL and it works. The reverse (a provider field, one code path per provider) was proposed and rejected: it is two things for a stranger to configure and two paths to keep alive.
- **`emotion: "storytelling"` became `instructions`**, which is OpenAI's own field for how a line should be read. One field, correct at both ends.
- **`response_format` is `wav`, not the mp3 default.** The next thing that happens to these bytes is ffmpeg stretching them into a subtitle slot, so mp3 would mean decoding and re-encoding once for no reason but somebody else's default. VieNeu **refuses** any other format in an OpenAI-shaped error rather than returning wav bytes under an mp3 label — measured: `mp3` → 400 with `invalid_request_error`, `wav` → 200 and 109 KB of audio.
- **The base URL includes `/v1`,** as every provider's documentation gives it, and both conventions are normalised — in the speech field, the translate field and the model listing alike. They used to disagree: translate appended `/v1` itself, so two inputs on one settings screen wanted different things and pasting one into the other gave `/v1/v1/chat/completions` and a 404 that explains nothing. `speechURL`, `providerURL` and `chat_url` each accept a base with `/v1`, without it, or the full endpoint.
- **`thinking: {"type": "disabled"}` is not an OpenAI parameter**, and it is worth keeping: measured on a real 15-cue batch it took the same translation from **5.1s and 649 completion tokens to 2.5s and 345**. Providers that do not know the field answer **400** rather than ignoring it, so the batch is retried once without it — and only on a 400 whose body names the field, because a 400 for any other reason is a real error that a blind retry would hide behind a second identical failure. Verified against a provider that refuses it: two attempts, `thinking` present then absent, translation returned.
- **There is no built-in default, deliberately.** A default that happens to be right on the machine this was written on is how a setting looks configured to everybody who has not configured it, and the first symptom is silence — the hardest fault to trace back to a text field. The cost is real and was accepted: after this change narration is silent here too until the URL is typed in.
- **Unconfigured is not an error.** `errNotConfigured` answers **409**, distinct from the 502 that means "the thing you configured is down": one is fixed on a settings screen and the other by looking at a server. The narration switch is drawn *disabled with a hint naming where to go*, rather than switching on and producing silence — §5's one prohibition, in its worst form, since somebody meeting it checks the volume, the subtitles and the video before an empty text field.
- ~~**The voice is typed, not chosen.** `GET /api/tts/voices` is gone: OpenAI publishes no endpoint listing voices, and every imitator brings its own names, so a menu is right for one provider and wrong the day it adds a voice — the voice exists and the app refuses it.~~ **Reopened on 2026-12-15**: the voice is **chosen from a list, with a typed name kept for what the list lacks.** `GET /api/tts/voices` answers `{default, voices}`, `voices` read from the speech service's own `GET /voice` (VieNeu has one; a service without it answers `[]` and the clients fall back to typing). `GET /api/tts/voices/sample?voice=` is one fixed sentence in that voice, cached on disk per service, model and voice, and every listed voice is sampled ahead of time in the background the first time the list is asked for. It stays a **per-device** preference (the app's `PreferencesRepository`, the web's localStorage); the config's `voice` is the household's default, used when a request names none, and no client edits it.
- **Every voice is its own narration pass.** The registry is keyed by `passKey{video, voice}`: two devices reading one video in two voices run two passes, each stopped and polled only by its own `voice=`. A change of voice mid-video stops the old pass and starts the new one from the playhead. On a speaker, the session carries the caster's voice (`cast` `SetVoice`, `POST /api/cast/sessions/{id}/voice`), and a song narrated in the old voice plays on until the new one's sound is ready (`loaded_voice`). **`services/cast/migrations/0004_voice.sql`, as `cast_svc`, is required before running this code.**
- **Test returns the clip, not a verdict.** An endpoint can answer 200 with perfectly formed silence, or a voice reading English phonetics over Vietnamese; a status code and a duration report both as success. It also tests the *form's* values rather than the saved ones — testing after saving is testing what you have already accepted. `synthesiseWith` is the one body and one set of headers both paths use.
- Measured through the running stack: unconfigured → `{"error":"no base url"}` at 200; configured → 244 KB of wav in **308 ms**.

### Audio graph and the equaliser

Both `<video>` layers are routed through **one shared `AudioContext`** (`application/audio-graph.ts`), which also hosts the 10-band equaliser. Narration keeps its own branch — `masterGain → limiter → destination` — and deliberately does **not** pass through the filters: the EQ shapes music, and a TTS voice read through a bass boost is a fault.

```
video A → gainA ─┐                          ┌→ dry ──────────────┐
                 ├→ eqInput → [10 biquads] ─┤                    ├→ preamp → destination
video B → gainB ─┘                          └→ convolver → wet ──┘
```

- **`createMediaElementSource` is once per element and cannot be undone.** So both layers are attached, always, for everyone — not lazily when the EQ is switched on. Two signal paths for on and off would be two paths that must both be right, and switching mid-playback cuts the sound for a beat on iOS.
- **Attaching is the elements' own ref callbacks, never a mount effect.** The layers sit behind `playable` and are not in the tree on the first render, so an effect with an empty dependency list ran against two nulls and never again. Everything else worked — context built, filters created, every slider writing its value — with no signal passing through any of it. The only symptom was that the equaliser changed nothing, because an unattached element plays perfectly well on its own. Held by `player-equalizer.test.tsx`.
- **A context that is not `running` is now total silence**, not a missing equaliser. Hence three chances at resuming it: the gesture listener is installed unconditionally and **re-arms whenever the state leaves `running`** (iOS suspends after a call or a route change), plus `resumeAudio()` on `play`, on `visibilitychange`, and on the volume slider.
- **Never suspend the context.** Narration's teardown used to, on the reasoning that nothing else was using it. That stopped being true when the video started going through it.
- **Volume, mute and narration ducking are gain nodes**, not `el.volume`. `levelsFor` (`narration-levels.ts`) is unchanged and still decides the number; only where it lands moved. Whether an element's own `volume` still attenuates a signal already routed into Web Audio is not answered the same way by every browser, and that is not a thing to discover on a television.
- **`volumechange` follows `muted` only.** The element's `volume` now sits at 1 for the life of the page, so following it would have set the player to full volume the first time anything fired the event.
- **No Web Audio at all → attach nothing and fall back to `el.volume`.** `isAttached` is what the player asks. Without the fallback an older TV browser gets a volume slider that does nothing and a video stuck at full.
- EQ and reverb live in `localStorage` (`yt-equalizer-v1`), **per device** — an equaliser corrects for the speakers, so the phone and the TV want different curves. Unlike the feed mix, this is not one setting for the household. The key keeps the equaliser's name after reverb was added, and `audio-prefs.ts` reads both shapes: renaming it would have been tidier and would have thrown away every curve already saved.
- Bands are `lowshelf` 32 Hz, `peaking` 64 Hz–8 kHz at `Q = √2`, `highshelf` 16 kHz. Peaking at the extremes would leave the floor and ceiling unmoved. Preamp only ever **cuts** (−12…0 dB): it is the headroom the boosts are paid for, and every preset ships with its own.
- "Off" is every filter at 0 dB, **not** a disconnected chain — a biquad at unity is transparent, so on and off cannot fail differently.
- **On iOS, native fullscreen bypasses Web Audio entirely** and the EQ silently stops applying. The panel says "EQ off in fullscreen" while `webkitPresentationMode === 'fullscreen'` — a state-driven label, because this is a question that only occurs to someone at the moment the sound stops changing.
- **On iOS, HLS never reaches Web Audio either — by any road** (2026-08-21). Measured on the household's iPhone (iOS 18.7) with one page, one graph, one `AnalyserNode`, changing only what the element was playing:

  | source | signal in the graph |
  |---|---|
  | ordinary MP4 from disk | **0.0806** |
  | HLS played natively | **0.0000** |
  | HLS played through hls.js | **0.0000** |

  - **The third reading is the one that settles it**, and it was nearly missed. A silent fall back to native playback would look identical, so the element was asked what it was actually reading: `blob (MSE)`. hls.js really was the source. So this is not a native-HLS limitation that a library routes around — it is HLS on this platform, and **nothing can fix it**. Desktop Chrome through hls.js reads 0.1378 on the same page, so the equaliser must not be switched off on the strength of another platform's fault.
  - **`createMediaElementSource` still succeeds.** Nothing throws, `isAttached` says yes, and the gain node is wired to nothing — which is why the fallback that already existed for browsers without Web Audio never fired.
  - **The consequence is wider than the equaliser**: every node in the graph is inert for that stretch, so the room, the master gain and narration's ducking are too. Volume moved off `element.volume` into a gain node deliberately, and on a phone mid-download that made the volume slider a dead control — unnoticed only because a phone has buttons of its own. `bypassesWebAudio(url)` is now asked per layer alongside `isAttached`, and volume falls back to `element.volume` when the graph carries nothing.
  - **It lasts until the download lands** — a median of thirteen seconds — after which the local file plays and everything works again. The panel says "EQ off while the video is still downloading" meanwhile, for the same reason as the fullscreen label.
  - **hls.js does run on iOS**, contrary to what this file said for a day: iOS has `ManagedMediaSource` and hls.js prefers it (`getMediaSource(preferManagedMediaSource = true)`). It plays, it seeks, it reads the ladder. It simply does not restore Web Audio, so there is no reason to spend 179 kB and the battery on it there.
  - `web/public/hls-eq-check.html` is the page these numbers came from. Kept, because this question returns with every iOS release, and because reading a library's source is not the same as playing a video on the device — which is how the wrong answer was reached three times in one afternoon.
- **Sound has its own button in the control bar, left of the gear** (`SlidersVertical`, `aria-label="Audio"`). The gear holds what belongs to *this video* — rendition, subtitles, reading them aloud; the equaliser and the room belong to the speakers the viewer is sitting in front of. They also outgrew a menu row: ten sliders, a preamp, four rooms and a mix pushed everything else on the gear below the fold on a phone. `SettingsMenu` takes `icon`/`label` and is no longer "the gear"; everything reusable in it is below the button (portal out of `overflow-hidden`, measured anchoring, dropdown-or-sheet, outside-press). The gear keeps its original condition — without it, moving the EQ out would leave it opening on nothing.

#### Environment (reverb)

eqMac's "Environment" is macOS's `AVAudioUnitReverb` with a preset and its `wetDryMix`; the preset names (Small Room, Large Hall v2, Cathedral) are Apple's `AVAudioUnitReverbPreset` enum verbatim. **A browser has no such unit**, so this is an imitation and not a port: `ConvolverNode` fed an impulse response *synthesised* from decaying stereo noise (`reverb-presets.ts`), never a recording.

- **Four rooms — Room · Plate · Hall · Cathedral — not Apple's dozen.** From synthesised noise, "Large Room" and "Large Room v2" would be two labels over one sound. A control that cannot do what its name says is the dead button §5 forbids, heard rather than seen.
- Impulse responses are **capped at 2.5s** and built **lazily, once per preset, then cached**. Convolution scales with the tail, this is headed for a TV browser, and each build is a loop over hundreds of thousands of samples. No auto-disable on weak hardware: that would be guessing about a device nobody has plugged in yet.
- **The convolver holds no buffer until a room is chosen** — a loaded convolver convolves even at zero wet gain, which is the one avoidable cost in this graph.
- **The room splits off after the EQ and before the preamp.** After, so it answers the sound the viewer chose; before, because reverb *adds* energy, and the preamp is the trim that pays for clipping.
- Dry/wet is a plain crossfade summing to 1, ramped over 60 ms rather than the EQ's 20 ms — a filter moving fast is inaudible, a reverb tail appearing fast is a swell. Default **off**; switching it on starts at **25% wet**.
- **Environment has its own on/off row, the same shape as the equaliser's**, and the rooms and mix appear only when it is on. Pressing the lit room used to be the way off — the only one available with no switch — which made "off" mean pressing whichever room happened to be selected.
- The two halves are pushed by **separate effects** keyed on each: moving an EQ slider has nothing to say to an impulse response.
- **"Spatial Audio" is a different eqMac feature** (stereo widening / HRTF), not reverb. Deliberately not built.

### Mobile navigation

- On phones, the watch screen is a layer over the previous tab; pulling it down reveals the tab underneath.
- Scroll lives on `<main>`, not `window`, to keep browser chrome stable.
- Tab bar: Home · Subscriptions · History · Settings. Storage and Activity live at the top of Settings.
- `/subscriptions` lists channels; tapping one opens `/channel/:id`.
- Settings panels have their own screens on mobile (`/settings/feed`, `/settings/narration`, `/settings/translation`).

### Search & ingest behavior

- **Search** always asks YouTube alongside the library. Results split into "In your library" / "On YouTube". Autocomplete from local data only.
- **Pasted links** are fetched, not searched. The catalog is asked first by id; a hit needs no upstream call.
- Subtitles are fetched before the media file. The subtitle pass runs on play, never on prefetch.
- `/activity` shows the download queue and scan history.
- The scanner runs every three hours in `dev.sh` (`SCAN_INTERVAL`, one hour in code), and a start waits `SCAN_START_DELAY` (three hours in `dev.sh`, zero in code) before its first pass. **YouTube refuses by address**: on 2026-12-13, at 662 channels hourly plus 656 live every twenty minutes, every video was answered "not a bot", with the newest yt-dlp, a PO token and every player client alike. Raise traffic only with that in view. It uses flat listings; RSS fills in missing `published_at` and `viewCount` gaps without overwriting existing values.
- A **second, fast pass** (`SUBSCRIBED_SCAN_INTERVAL`, default 5 min) reads RSS only, for subscribed channels only, and upserts uploads published within 48h. Metadata only — it queues no downloads and requests no listings, which is what makes it affordable at that rate. It exists because an hour is the whole of how late a followed channel's upload can be. **While most feeds are refused it rests**, doubling up to an hour, and is back at five minutes the first pass most answer (`nextFeedWait`); each pass with a refusal logs one Warn, `feeds unreadable failed=N channels=M`. Measured 2026-11-07: 635 of 660 feeds answered 404/500 — a failure that had been a Debug line per channel and visible nowhere.
- Feed and search use `useInfiniteQuery` with a real "Load more" button.

## 6. Recommendation

**Heuristic, NOT ML.** ~150 videos and 5 users mean collaborative filtering returns nonsense, and embeddings beat tag matching by nothing while being impossible to debug.

### Feed mix

`/settings` → "Home feed" has three adjustable sliders totaling 100, dividing whatever the fixed shares leave (72% by default):

| Slider | Meaning | Default |
|---|---|---|
| Channels you follow | `profile.Subscribed[channel]` | 25% |
| More of what you watch | not subscribed, `combinedAffinity ≥ 0.15` | 60% |
| Something new | not subscribed, below threshold | 15% |

The remaining 28% is fixed: continue watching 10% + rewatch 8% + **new from followed channels 10%**.

### "Did I miss anything" is a list, not a share — `GET /api/feed/missed` (2026-09-02)

The fresh-subscribed slot above is 10% of a mixed page: enough that something new
usually appears, and never a list anybody can read to the end. So a new upload
from a followed channel competed with the whole library and was easy to walk
past. The route answers the question directly, for the phone app's "Missed" chip.

- **Its own RPC (`GetMissed`) and its own route**, not a flag on `/api/feed`.
  That one answers "what should this household see"; this one answers "what is
  new that I have not dealt with", and it is allowed to run out — running out is
  the point of it.
- **Subscribed channels only, published inside the window, watched at most 10%.**
  The threshold is deliberately not `isWatched` (0.95) or `watchedEnoughThreshold`
  (0.85): those ask whether somebody *finished* something, and this asks whether
  they have dealt with it. Showing something already seen costs a row; hiding
  something never seen is the whole failure this was built to prevent.
- **Publication, not ingestion.** A video imported today and published last year
  was never there to miss.
- **The window is `missedWindowHours` in `ranking.json`**, read per request, with
  `?hours=` overriding it. Not in `toProto` — it is not a ranking constant recsys
  applies to the feed, it is one number this route passes down.
- **No impressions, no library expansion.** An impression means "this was offered
  as part of the mix"; recording one here would teach the ranker that a video has
  been shown when the whole point is that it has not been dealt with. And an
  empty answer means nothing was missed, not that the library is short.
- **No snapshot.** The candidate set is a day of uploads from the channels one
  household follows — tens of videos — over a stable score, so freezing an
  ordering would be machinery guarding against nothing.

#### One channel at a time, and a different one each pull

Measured against the running library before it existed: **100 results held 6
channels, and 3 of them took 97 of the 100 rows.** A single upload from a channel
the household follows for one thing sat below forty news clips — the exact
failure the list was written to prevent. Scoring cannot fix that, because the
channels drowning the page are the ones genuinely watched most; what is wrong is
that any channel is allowed a run.

So channels keep the order their best video earned and each gives up one video
per round. Measured after: **100 results, 100 channels.**

Then the second half of it, asked for directly: a refresh answered with the
identical list, which is correct and useless as a gesture. **The rotation moves
which channel opens the list, and nothing else.**

- **Not a shuffle.** That throws away the ordering that decides what is worth
  seeing first, *and* breaks paging — the page token is an offset into this
  ordering, so reshuffling between page one and page two repeats some videos and
  skips others.
- **Minted on the first page of a pull and carried in the token.** Choosing it
  per request would reorder the list underneath somebody who is scrolling.
  `time.Now().UnixNano()` is the source: nothing here needs unpredictability, it
  needs a different number than last time.
- Measured: three refreshes led with three different channels, and two pages of
  one pull overlapped by nothing.

The last of those (`slotFreshSubscribed`: subscribed channel, published within `freshnessWindow`) is fixed for the same reason as the other two — it is not a taste. It is also the one slot exempt from the per-channel cap, because a channel that posted twice this morning is not the thing that cap was written to stop.

- `feedSlot` is separate from `Reason`.
- **Zero means gone — dropped from Home, not moved to the end.** They used to be appended after everything else so nothing became unreachable by scrolling. That is right for a bucket that ran out and wrong for one somebody switched off: on a household member following 19 channels against a library of 8,000, the subscribed pool is exhausted a page and a half in — sooner, because `applyChannelDiversity` appends what it holds back and so lands it *behind* that tail — and the rest of Home was the discovery share set to 0%. Nothing is lost; search and the channel page still reach them, exactly as they reach a disliked video.
- A feed that runs out says so, and names the setting that decides it (`/settings/feed`). Dropping the tail makes an empty Home an ordinary outcome rather than a fault, and a page that simply stops reads as broken.
- Buckets are ordered by **softmax sampling on the score** (`exp(score/T)`, Gumbel top-k, `softmaxTemperature = 0.6`), never uniformly shuffled. A uniform shuffle makes `freshnessBoost` and `penaltyImpression` inert and the score decorative.
- Sampling is confined to the best `samplePoolSize = 5 × quotaWindow` of each bucket. Gumbel noise grows like `log N`, so over the whole bucket a library of a few thousand always floats something worthless to the front — measured as 8 of the first 24 scoring below zero. Capping the pool makes the behaviour independent of library size; lowering the temperature alone does not.
- The mix must match the shape of the library, not just taste. Here nearly everything comes from subscribed channels, so the `affinity` slot holds ~25 videos against 3,400 subscribed — a 60% affinity share spent half the page scraping that bucket's floor. Check bucket sizes with `/api/feed/explain` before tuning the sliders.
- Stored at the gateway (`data/feed-mix.json`), sent in `GetFeedRequest.mix`. Recsys holds no config.
- Default mix is **60/20/20**. It was 25/60/15 — the split the fixed quota it replaced produced — which on this library gave 60% of the page to a bucket holding 25 videos. A default that leads somewhere bad is worse than none, because it is where the reset button sends you.
- The fixed shares are **sent to the browser**, never hard-coded there. The page carried its own copy once and spent a release quoting 82% after the fresh-subscribed share took ten of it.
- One mix for the household.
- Saving drops the `['feed']` cache.

### Scoring signals

| Signal | How computed | Weight |
|---|---|---|
| Continue watching | `0.02 < fraction <= 0.95` | +3.0 |
| Never opened | absent from `WatchedFraction` | +1.5 |
| Opened and abandoned | `fraction <= 0.02` | −2.5 |
| Subscribed channel | | +1.2 |
| Recently added | `exp(-days/14)` | ×1.0 |
| Channel affinity (watching) | Σ fraction per channel, normalised | ×1.0 |
| Topic affinity (watching) | Σ fraction per topic, normalised | ×1.0 |
| Affinity from likes | topic 1.0 / channel 0.8 / hashtag 0.5 | ×2.0 |
| Affinity from dislikes | same axes, decaying 90-day half-life | ×−0.7 |
| Global retention | `avg(max(fraction) per viewer)` | ×1.5 |
| Shown in last 24h | | −2.0 |
| Session intent | affinity over the last ≤3 videos watched in 2h | blended 50/50 into `combinedAffinity` |
| Never shown to anyone | `exp(-shown_count/3)`, **discovery slot only** | ×1.5 |

Key rules:
- `BOUNCED` is its own Reason.
- Affinity is read from watch history, not likes alone.
- A 3-hour `RecentlyWatched` window with a large penalty breaks the two-video loop.
- `applyChannelDiversity`: at most 3 videos per channel in each window of 24, **and at least `window/perChannel` = 8 slots apart**. The count alone could not tell a mixed page from a channel's page — measured on the real feed, one channel at positions 6, 7 and 9 of the first window, another at 3 and 4, a third at 13 and 14. It also reset at each window, so a channel could take slot 23 and slot 24. The gap is derived from the cap rather than chosen separately, so the two can never disagree.
- New uploads from followed channels keep their exemption from the *cap* but get a small gap of 3. The full gap would push a channel's sixth upload of the day past the first window, which is what the exemption exists to prevent; nothing about the exemption required them to be adjacent.
- Held-back videos are retried **before every slot**, not only at window boundaries. A video held by the count cannot move until the window resets, so waiting cost nothing; one held by the gap becomes placeable a few slots later, and waiting sent six uploads that should have shared a page onto the next one.
- Retention is computed in recsys, not catalog.

### Likes / dislikes

- Likes add affinity on topic 1.0 / channel 0.8 / hashtag 0.5, accumulated.
- Dislikes remove the video from feed and up-next; it remains reachable through search and channel pages.
- Dislike affinity mirrors likes at −0.7 vs +2.0, with a 90-day half-life.
- Channel suppression needs ≥3 disliked videos **and** ≥30% of that channel's videos, with a ceiling of ≥20. Subscribed channels are immune.
- The ceiling was 8, and 8 is an ordinary rate of "not this one" on a channel with forty videos. It took Igor Presnyakov and Drumeo (both 8 of ~42), Tinh te and Vox Weather (9) out of the library altogether — 143 of the 402 videos in Music between them, which is most of why that feed held 27 videos. Twenty still catches NoCopyrightSounds at 26, the case the ceiling exists for.

### Channel rotation, and signals that age

Measured on this library before any of it existed: three channels held **38 of the first 120 slots**, only **36 distinct channels** appeared in those 120, and **55 of 85 subscribed channels had no video before position 240**. Almost nothing was excluded — 2 channels, for age. The rest was simply outranked for ever.

The cause was not the buckets, which are broad (the affinity bucket holds 174 videos across 106 channels). Sampling only sees the best `samplePoolSize` of a bucket, and the same channels sat at the top of that pool on every request, because **nothing in the score knew that time passes**.

- **Reaction scores are bounded at the scoring site** (`squashReaction`, `x/(1+x)`), not in the builders. Like/dislike totals grow by one per reaction with no ceiling — measured at **+17.6 / −12.4** on one video against `weightSubscribed`'s 2.5 — so two terms an order of magnitude above everything else were deciding the feed alone. Normalising the *maps* was tried and is wrong: it erases both the 1.0/0.8/0.5 axis ordering and the difference between two likes and one. The accumulation is real information; letting it reach the score unbounded was not.
- **Watch affinity ages** — 60-day half-life, against 90 for a dislike. What somebody enjoyed fades faster than what they turned down.
- **Watch affinity counts time, not just fraction** (`watchTimeWeight`, `log1p(seconds)/log1p(180)`). Half of a 60-minute video and half of a 2-minute one were the same evidence.
- **`channelHeat` — half-life 7 days.** How recently a channel was watched *or shown*; being shown counts at 0.25 of being watched, or a channel offered on every page and never opened stays cold for ever and keeps being offered. Subtracted as `channel_fatigue` (`weightChannelHeat = 2.0`, comparable to subscribing) so a hot channel leaves the top of the pool without being buried.
- **`channel_revival`** lifts a channel the viewer once watched and has not returned to, saturating over **21 days** and capped at half of subscribing. Deliberately slower than heat decays: falling quiet should be quick and returning gradual, or the rut becomes a rotation just as predictable. **Never for a channel never watched** — that is the discovery share's job.
- **`ignored_penalty`** — a video shown more than 3 times and never opened loses 0.5 per further showing, capped at 3.0. Nothing here has ever seen a thumbnail; this is as close as it gets to reading one. Watched videos are exempt outright.
- **`ignored_channel`** — a channel offered at least 10 times in 60 days with under 5% of that watched loses up to 3.0 (`standing.go`). `ignored_penalty` reads one video at a time, and a channel that posts all day never offers the same one often enough to be caught. It is still followed, and watching a few of its videos lifts it again.
- **One channel holds at most 5 of the places sampled for one share, 8 if it has been watched half way more than once** (`limitChannelsInPool`). The limit on the page alone was not enough: one channel held 65 of the 120 places, so the others were never in the draw. Over the limit goes behind, never away; what is part way through is not counted.
- **`channelBalance: false` in `ranking.json` ranks without both**, read per request. By hand only: it is the way back, not a taste.
- All three are **additive and applied last**, never multipliers: resting a channel must not scale how good its videos are.

After: **49** distinct channels in the first 120 (was 36), top-3 hold **35** (was 38), **38** subscribed channels in the first 240 (was 28).

### Uninvited videos, and the language they are in

Measured: the feed was offering Hindi, Malayalam, Indonesian and Nepali to a household whose entire watch history is **406 English, 200 unknown, 27 Vietnamese, 18 en-US** and not one view in any of the four. Vietnamese was **11 of the first 1000 slots against Hindi's 21**.

Not a ranking fault. Those videos sit in the `affinity` and `discovery` buckets, which are *defined* as channels the viewer has not subscribed to, and the `subscribed`/`fresh_subscribed` slots measured 100% subscribed. The fault is the pool those buckets draw from: **621 of the library's 708 channels arrived through `ExpandLibrary`** reaching InnerTube search, and a search by topic name returns whatever YouTube returns. A third of Home comes from channels nobody asked for.

- **The rule is about provenance, not language as such.** A subscription is a deliberate choice and is honoured in any language; only *uninvited* videos — non-subscribed channels — must be in a language the household demonstrably watches.
- **Learned, never configured** (`buildWatchedLanguages`). It corrects itself: start watching a language and it stops being filtered. The `?lang=` query parameter still exists as a per-request override and nothing in the web app has ever sent it.
- **A language needs ≥3 watched videos** to count. The `language` column is filled from the title on flat listings, so one row is as likely to be a mis-tagged title as a real viewing.
- **Off entirely below 20 watched videos.** A fresh library cannot know what anybody reads, and guessing would leave a new installation showing almost nothing.
- **Unknown language always passes.** 1961 of 8310 videos carry none and 200 of those have been watched; excluding them to catch a handful of Bollywood would be the worst trade in the ranker.
- `en-US` and `en` are one language: primary subtag only.

Result: 54 videos excluded, and hi/ne/ml gone from the feed. **Vietnamese stays scarce for a reason ranking cannot fix** — the library holds 125 Vietnamese videos out of 8310. The feed cannot show what was never ingested; that is a `topics.yaml` and subscriptions question.

### Up-next

**Up next is YouTube's own panel, since 2026-12-10** (`up_next.go`; ingest's
`RelatedVideos`). The ranker below answered a drama's first episode with
whatever the household had half watched; YouTube's watch-next panel, read
signed out with `gl=VN`, put the second episode first three times out of three
and the rest in the same genre. So:

- **The page is the panel, in its order**, through `GET /api/videos/{id}/up-next`:
  videos only (no Mix, Short or broadcast), the video itself removed, a page
  kept six hours. A row the catalogue holds is sent as the catalogue's, with the
  profile's state; the rest as suggestions, `inLibrary: false` with their
  address, written into the catalogue only when played. Pages go on with
  YouTube's continuation (`pageToken` prefixed `yt.`).
- **The next episode first**: same channel, the title before "Tập/Episode/Part/
  Phần" read alike, numbered one more; watched episodes stepped over, a missing
  one never skipped past (`nextEpisodeFirst`). **Watched through (90%) goes
  last**; a dislike is left out.
- **The ranker stays for `?channel=`** ("from this channel") and when YouTube
  fails or has nothing; a later page that fails ends the list.
- **A speaker's queue of suggestions is written first**, metadata only, from
  what the panel served (`AddRelatedVideos`): the cast service plays what the
  catalogue holds, and an `EnsureVideo` per row is seconds each.
- The panel reader had been empty since YouTube moved it to `lockupViewModel`,
  which also silenced `ExpandLibrary`'s related step; both read the new shape.

The ranker, as it still answers a channel's own list:

Reversed 2026-07-29: subject leads, channel is one way of sharing the subject. `weightSameChannel = weightSharedTags = 2.5` per matching tag, with a hard cap of 3 videos per channel in the rail.

In up-next, everything not a relationship to the video playing (channel affinity, topic affinity, retention, continue-watching) is multiplied by `upNextTasteDamping = 0.35`. Relatedness leads; taste only breaks ties.

### Feed mechanics

- `GetFeedPage` freezes ranking into a per-session snapshot (TTL 30 minutes) so pages do not repeat. The TTL runs from creation, **not** from last read — a sliding window meant a viewer who kept scrolling never re-ranked.
- A request with no page token **reuses the viewer's live snapshot** rather than minting a new one, and the offset is **never rewound**. An infinite query refetches every page it holds — page one with no token, page two with the token it already had — so building a fresh ordering per tokenless request spliced two orderings together and repeated whatever they shared.
- **A snapshot is known by its mix, languages and tuning too**, not by viewer and topic alone: the watch page's Popular row shares `GetFeedPage` with Home, and each served the other's ordering. Every ranking request carries the household's mix and tuning.
- A WATCH signal above the bounce threshold invalidates that viewer's snapshots, so the next Home load reflects what they just watched. Appending would not do: new material goes to the tail by design.
- `GET /api/feed/explain[?video=<id>]` returns every video's score component by component, its slot, its position, and for excluded videos which rule dropped it. Debug only, no UI. Tune with it rather than by eye.
- `GET /api/settings/feed-mix/buckets` counts how many videos each share can draw on. The sliders divide a page; a share can only be filled from a bucket that has videos in it, and that was invisible until it was measured.

### Advanced settings

`/settings/advanced` exposes seven ranking constants: `sessionBlend`, `freshSubscribedPercent`, `freshnessWindowHours`, `maxPublishedAgeDays`, `recencyHalfLifeDays`, `softmaxTemperature`, `samplePoolSize`.

- Stored at the gateway (`data/ranking.json`, hand-editable), sent in `GetFeedRequest.tuning` / `ExplainFeedRequest.tuning`. Recsys still holds no config.
- **Saving the page keeps what it does not draw** (`channelBalance`, `missedWindowHours`); an absent number it does draw means reset.
- Every field is **optional with explicit presence**, all the way from proto to JSON. Zero is a real setting for several — a session blend of zero means "ignore this sitting" — and an absent field means "use the built-in value". Flattening them would make an older gateway look like one asking for a zero maximum age, which is an empty feed.
- Recsys **clamps** out-of-range values rather than refusing them, and publishes the ranges via `TuningBounds()` so the sliders cannot disagree with the clamp.
- **Up-next is deliberately not tuned.** It answers a different question, and a number moved on a settings screen must not silently reorder the rail beside a playing video.
- The two dozen `weight*`/`penalty*` constants are **not** exposed. §6's value is that every score can be explained; twenty knobs nobody remembers setting is how that is lost.
- When a snapshot falls below 48 videos, `ExpandLibrary` runs: deepen `topics.yaml` sources → InnerTube related, seeded by videos already in the library. Only one expansion at a time.
- **The search-by-topic-name layer is gone.** It fired with the topic chip the viewer was looking at, so a thinly-stocked topic sent its own *name* to YouTube search and stored whatever came back, unfiltered — and `store` skips videos already present, so asking again imported the *next* forty uploads from the same channels. Measured: **708 channels against 87 subscribed and 6 curated sources**, one uninvited channel at 60 videos, another 31, another 25, and **a third of Home** from channels nobody chose. `topics.yaml` opens by calling itself the only content source in the system; that layer is what made the line false.
- **At most `maxExpandPerChannel` = 3 videos from one channel per pass.** Expansion may widen the library; it may not adopt a channel.
- **Provenance is recorded** (`catalog.videos.discovered_via`: `SOURCE` / `RELATED` / `SEARCH` / NULL). There was no way to tell where a video came from, and the obvious proxy was wrong: expansion stored videos unfiled, so "no topic" looked like "arrived uninvited" — until the metadata backfill fills YouTube's category in for everything. 4543 topicless videos here belong to *subscribed* channels. First writer wins; NULL means "before the column existed" and is **never** guessed at.
- **`RELATED` videos may be `discovery`, never `affinity`.** The affinity slot means "more of what you watch", and a channel the viewer never chose cannot be more of anything. Uninvited material was taking a fifth of the page under a name saying the viewer asked for it.
- Related is kept because it is anchored — it starts from videos the library already has, so its worst case is a neighbour of something chosen rather than an arbitrary search result.
- Videos older than 365 days (PublishedAt, or AddedAt fallback) are filtered from Home — **but only when no topic chip is picked**. Choosing a chip is a stated intent, and the answer to "show me music" is not "music from this year": 170 of the library's music videos are over a year old against 148 under it, where an ordinary topic loses 7%.
- **`EVICTED` videos are offered.** They were excluded for as long as "no local copy" meant "pressing this does nothing"; the instant tier plays an undownloaded video straight away while the copy is fetched behind it. Excluding them cost 359 videos across the library and 104 of the 402 in Music.

## 6b. Household members and their YouTube accounts

**There is no `identity` service.** §3 lists one; it was never built. `gateway.userID` reads `X-User-Id` and falls back to `DEV_USER_ID`, and until this the web app never sent the header — so every browser in the house was one person, and `recsys.signals` held 39,583 rows under a single id.

- **The account has one place, and the avatar is the way in** (2026-08-22). Profile and YouTube account were filed apart — under Preferences on a phone, nowhere at all on the desktop rail — while Watch later and Playlists sat in a group of their own. All four are the same subject, so all four are in one **Account** group, in the same order on the rail and in phone Settings. The avatar in the top bar opens a menu of the household's profiles, with *Manage profiles* and *YouTube account* beneath a divider.
  - **That avatar was a dead button** — `<Avatar hue={210} name="Luc" />` with no handler, so every member of the house saw Luc's initial and pressing it did nothing. It reads `hueFromId` like every other avatar now.
  - **`/profile` and `/account`**, out of `/settings`, with redirects from the old paths. `CookieExpiryBanner`'s condition had to widen with them: it was narrowed to `/settings` the day before, and following the old path would have taken the expiry warning off the one page it is most about.
- **A profile can be deleted, and it takes only what is keyed to it.** `subscriptions`, `watch_progress`, `reactions`, `saved`, `watch_later`, `playlists` (their items cascade), `comments`, and recsys's `signals` and `impressions`. Then the cookie file, the `accounts.json` entry, and the entry in `profiles.json`.
  - **Videos and channels stay, and this is not a preference.** They carry no `user_id` — the library is the household's — and `videos.channel_id → channels ON DELETE CASCADE` means deleting one channel deletes every video of it, taking every *other* member's history, reactions and playlists with it and orphaning the files on disk where the sweep can no longer see them. 621 of 708 channels arrived through `ExpandLibrary` rather than anyone's subscription, so "nobody is subscribed" is not "nobody wants it".
  - **`pinned` is recomputed in the same transaction.** It is derived from `saved` (below), so a video kept only because the deleted member saved it must become evictable again — otherwise it is pinned for ever against a 300 GiB budget with nobody holding it.
  - **The entry in `profiles.json` goes last.** Four places, no transaction across them; while the entry is still there the profile is still listed and still deletable, and every step is idempotent, so pressing the button again finishes what a failed run started. The other ordering is what left `u_test_empty` in `recsys.impressions` with no entry anywhere else.
  - **The confirmation shows real counts** from the same query that then deletes, run with `dry_run` — two queries would be two definitions of "what belongs to this profile", agreeing until one of them changed. Measured on `u_tunkhanh` before removal: 8 subscriptions, 4 watched, 41 reactions, 6 in Watch later, 72 signals, 342 impressions; after, all zero, with `videos` at 32,304 and `channels` at 1,691 unchanged.
  - **Not the profile asking, and not the last one.** The first would leave a browser holding the id of somebody who no longer exists; the second empties a list whose fallback, `DEV_USER_ID`, is where every pre-picker browser's history lives.
  - **A device holding a deleted id repairs itself.** `ProfileGate` compared nothing but "has a choice been made", so a stale id was sent in `X-User-Id` for ever. It now checks the id against the list and falls through to the picker.
- **A profile picker, not a login.** §2 is 2–5 people with no public sign-up and §3 leaves media URLs unprotected; a password here would be a stricter trust model guarding metadata about films anyone on the LAN can already fetch. The separation is **convenience, not security** — anything on the LAN can claim to be anyone by setting a header. The cookie files are the one place that bites, and they are protected by file mode on the server, never by who claims to be whom.
- The header is **omitted, never sent empty**, when nobody has chosen: absence is what triggers the gateway's fallback, and that fallback is what keeps a pre-existing install working with its history intact. For the same reason `data/profiles.json` falls back to `DEV_USER_ID` under a readable name rather than to an empty picker.
- **The picker appears only once a second person exists.** A household of one has no question to answer.
- Switching profile **clears the whole query cache** — nearly everything is answered per user, and a leftover key shows one person's shelf under another's name.
- `shared/api/http.ts` is the only thing that calls `fetch` for the gateway. "Every request must say who is asking" does not survive being remembered at forty call sites.

**Cookies (`accountfile`)** — files, mode 0600 in a directory 0700, never the database: a cookies.txt is a live Google session, and in Postgres it would be in every backup, every `SELECT *` and the query log. **Write-only across the API**: no route returns cookie content, so there is no read path to leak and none to log. The paste endpoint **refuses plaintext HTTP** (426), except from this machine itself — loopback, or a connection from one of the Mac's own addresses (`fromThisMachine`, decided by `RemoteAddr`, never by `Host`: the Mac opening its own LAN URL was refused although nothing crossed the network).

- **`purposeAccount` carries a session; `purposeListing` still carries none.** The old rule said cookies never touch listings because the scanner walks 93 sources an hour; reading one person's own subscription feed is a listing too, so the rule is made *narrower*, not dropped. There is a test saying so that should not be deleted — verified by removing the guard and watching it fail.
- **Two authentication failures in a row expire an account**, and an expired account is skipped entirely. One is ordinary — the same URL here has answered 206, then 403, then 206 within an hour — and a 403 is deliberately **not** read as a dead session. Replaying a dead cookie hourly is how a blocked address (§8 risk 6) becomes a banned account. A good pass clears the count; re-pasting revives it.
- **Who somebody follows comes from the subscription list, never inferred from the uploads feed.** `:ytsubs` is the *uploads* of everything a member follows, read 50 deep — measured, those 50 videos came from **19 channels for a member who follows 152**, and a channel gone quiet for a fortnight could not be imported at all. `https://www.youtube.com/feed/channels` returns one entry per channel in a single request (verified: 152). Not a yt-dlp alias — there is none — so it is the URL. **Uncapped**, unlike the video feeds: a page of a subscription list is not "the newest few" but an arbitrary subset of who somebody follows.
- **The import only ever adds.** A channel missing from the answer stays subscribed. Reconciling would let a short answer, an unfinished page or a refusal unsubscribe a member from everything in one pass — and ranking reads that record, so a bad minute upstream would empty a Home feed with no trace of why. Unsubscribing stays something done in this app.
- **The fast RSS pass follows every member's channels, deduplicated** (`ListSubscriptionsRequest.all_members`). It asked as one user id, so channels only the other members follow were never scanned. An explicit flag rather than an empty `user_id`, which stays refused — that guard is what stops a browser being handed the whole household's subscriptions by omission.
- Imported per member into tables that already exist: `:ytsubs` → `catalog.subscriptions`, `:ytfav` → `catalog.reactions`. **`:ythis` (watch history) is not imported** — the catalogue already keeps its own from actual playback.
- **`:ytrec` is tagged `YOUTUBE_REC` and fenced to the discovery bucket**, like `RELATED`. §6's value is that every score can be explained, and YouTube's ordering cannot be; it is allowed to be material, not a fifth of the page.
- `ACCOUNT_SCAN_INTERVAL` (1h), on its own schedule apart from the anonymous scanner — this is the only traffic carrying a name, and it must be stoppable without stopping the library being scanned at all.
- The settings screen names **Get cookies.txt LOCALLY** and warns against **"Get cookies.txt"** without LOCALLY, which was pulled from the Chrome Web Store as malware. A reader is about to hand an extension their Google session; naming the wrong one is the worst thing that page can cause.

**Save is a personal shelf; pinning is a fact about the disk.** They were one boolean — `videos.pinned` — so one member pressing Save put the video on everybody's Saved page. It was the only per-viewer state in catalog not keyed by `user_id`, next to `watch_progress`, `reactions`, `subscriptions` and `watch_later`, which all are.

- They cannot be separated by adding `user_id` to `pinned`, because they are two facts. Whose shelf a video is on is personal; whether the sweep may delete its bytes is a question about one disk and one 300 GiB budget, and the answer must be "no" while **anybody** has it saved.
- So `catalog.saved (user_id, video_id)` is the shelf and `videos.pinned` is **derived** from it — recomputed as `EXISTS(SELECT 1 FROM saved …)` inside the same transaction as the save, never set from the direction of the call. Eviction and its partial index go on reading the column untouched.
- **`Video.pinned` on the wire means "this viewer saved it"**, resolved through `videoSelect`'s join like every other per-viewer field. Nothing outside catalog wants the household-wide flag; every card on the page wants this one to label its own button.
- Pre-picker saves go to `DEV_USER_ID`, the same answer §6b already gives for signals. The literal is in the migration, because a migration must produce the same database twice.
- Storage shows a **Kept** count — household-wide, deliberately. That page is where somebody asks why the disk is full, and "people are keeping things" is the answer. The button itself stays personal.

Applying `0012_discovered_via.sql`, `0013_discovered_via_youtube_rec.sql` and `0014_saved.sql` is required.

## 7. Scope

### Phase 1 — the core loop

Has: ingest one URL → watchable · Home (3-column grid) · Watch (player + info + Next sidebar) · login with 2 seeded accounts · full-text search

Does not have: comments · transcript panel · history/likes/watch-later · dynamic chip filters · ABR/hls.js · playlist/channel import · "Ask"

### Phase 2

Nested comments · click-to-seek transcript · history/likes/playlists · mixed recsys · notifications · Storage page + eviction · playlist/channel import · move up to ABR

### Phase 3

Auto-follow channels · ~~`/tv` UI driven by D-pad~~ · mobile app · *(optional)* feed that pulls in outside videos

**Films** (the household's Plex): the app's tab (2026-12-12) and the web's
page (2026-12-16). See §4, "Films come from the household's Plex", and §5,
"Films on the web".

**`/tv` is replaced by the native app's Android TV build (2026-10-24).** The
television at home is a Chromecast with Google TV, so it installs the same APK
the phones do; the app lays out a rail, shelves and a full-screen player for a
remote there, and needs nothing of the gateway the phones did not already use.
A D-pad web UI would have been a second screen-by-screen rewrite of `ui/`, and
the Smart TV browser it was for would still have needed HTTPS (risk 3) to play.

### Cut for good

- **CDN** — meaningless on a LAN
- **"Ask" AI** — prefer full-text search within transcripts over a 5GB model
- **144p / 4K** — nobody watches 144p; 4K kills the disk
- **Flutter Web** — canvas rendering, cannot be pixel-perfect

## 8. Known risks

1. **External SSD drops.** If `/Volumes/Data2` disappears, services write errors into a path that does not exist. There is no test for this case.
2. **Microservices + gRPC learning curve.** P1 is slower than a monolith; accepted. ConnectRPC keeps each service debuggable with curl.
3. ~~**HTTPS on a Smart TV is unproven.**~~ Moot: the television plays through the native Android TV app, over plain HTTP like the phones (2026-10-24).
4. **Background playback on iOS is impossible from the web.** Media Session + PiP are the web limits; a native app is the only path for background iOS playback.
5. **yt-dlp breaks periodically** when YouTube changes something → ingest must handle failures gracefully and allow retry.
6. **YouTube blocks by IP if too many full-metadata fetches are made.** A full metadata fetch is expensive and counted; flat listing is not. Backfill runs one thread, 4s apart, 200 videos/pass, and stops after 15 consecutive failures. A pass is **always** bounded — `limit: 0` means 200, not "all".

### Logs

`logview` on **:8184** serves every service's log as one page — timestamps, level, service, live tail over SSE, and filters for service / level / free text / errors only.

- **Its own process, not an endpoint on the gateway.** Logs are wanted at the moment something has stopped working, and a viewer inside the gateway goes down with the thing it is there to explain. It also needs no Vite, so it is reachable from a phone while the web app is not running.
- **It reads the files in `LOG_DIR`** and no service knows it exists. That is what makes it cover the two Python servers as well as the four Go ones, for nothing.
- **Nothing is ever dropped.** slog's text format and Python `logging` are both parsed; a panic trace, an ffmpeg complaint, a line yt-dlp wrote to stderr are shown raw. A level is read, never guessed — half the interesting lines here mention a 403, and filing those under ERROR would make "errors only" show everything.
- **Filtering is in the browser.** Every line is already being sent for the live view, so a second implementation on the server would only be a predicate that agrees with the first until one is fixed.
- **`dev.sh` appends to logs rather than truncating them**, and writes `--- restart <time> ---` between runs, which logview draws as a divider. Truncating threw away the lines written immediately *before* somebody restarted the stack, which are reliably the ones being looked for. A log past `LOG_CEILING_BYTES` (50 MiB) is trimmed to its most recent half rather than rotated — the older half is the right one to lose, and no second file has to be gone looking in.

### Build status

- 6 services (`catalog` 8181 · `recsys` 8182 · `ingest` 8183 · `cast` 8186 · `clips` 8189) + `gateway` 8180 + `logview` 8184 + web 5173, and `castbridge` 8187 (Python, loopback only).
- Postgres 17, one schema and one role per service.
- `scripts/dev.sh` runs the stack; `scripts/stop.sh` stops by port. `make check` = buf lint + tsc + go build.

### The machine stays on, so the stack starts itself (2026-08-23)

`com.luke.local-mytube`, a **LaunchAgent** — not a daemon. This needs the user's
session: `$HOME` for the cookie jars and the speech server, and the external
volume, which is not mounted for anything starting before login. So it starts on
**login**, not on boot; a machine expected to come back on its own needs
auto-login as well. Installed and removed by `scripts/install-agent.sh`.

- **`scripts/boot.sh` waits before it starts anything.** launchd runs a login
  agent the moment the session exists, which is before Postgres is listening and
  — the one that actually bites — before `/Volumes/Data2` has mounted. A stack
  started against an unmounted media root is §8 risk 1 happening on every
  reboot, quietly. It waits up to five minutes for the volume and two for
  `pg_isready`, then starts anyway rather than holding a login agent for ever.
- **Postgres is its own agent** (`sh.brew.postgresql@17`) with no ordering
  relationship to this one, so the wait is asked rather than declared.
- **A power cut leaves Postgres refusing over its own lock.** macOS reuses the
  same low PIDs at every boot, so the old `postmaster.pid` names a live process
  that is not Postgres, and Postgres only clears a lock whose PID is dead.
  `scripts/pg-stale-lock.sh` (run by `boot.sh`, tested by
  `test_pg_stale_lock.py`) moves that one lock aside and nothing else
  (2026-10-31, CHANGELOG).
- **It is `ProcessType Interactive`.** Without one launchd throttles CPU and
  disk for the whole stack, and a plugin started from a busy Data2 took longer
  than a question can wait (2026-12-26, CHANGELOG).
- **`KeepAlive` means `scripts/stop.sh` is undone in thirty seconds.** Stopping
  for real is `launchctl bootout gui/$(id -u)/com.luke.local-mytube`.

### Vite is a development server, and the household is not developing

`scripts/serve.sh` builds `web/dist` and runs the stack with `SERVE_BUNDLE=1`;
the gateway serves the bundle at `/`, beside `/api` and `/media`, and **nothing
runs on :5173**. This is what the login agent starts. `scripts/dev.sh` on its own
is unchanged.

- **A flag on `dev.sh`, not a second script.** Everything around the last line —
  the Postgres check, the port check, the media root, the yt-dlp pin, the five
  services, the two Python servers — is the same stack either way, and a copy of
  it is a copy that drifts.
- **`WEB_DIST` unset serves nothing and says nothing**; set but missing its
  `index.html` is logged as an error and the API still comes up. A missing
  bundle means somebody has not run the build, and taking the API down over it
  takes the reason down with it.
- **The API is asked first, then the file, then `index.html`.** The other order
  turns a mistyped `/api/` route into a 200 carrying HTML, which the client
  reports as a JSON parse failure naming nothing. `/watch` and `/settings/feed`
  are not files and never will be, so everything else falls through to the app.
- **`/assets/` is immutable for a year; `index.html` is `no-store`.** Vite
  fingerprints the former, and the latter is what names the current build — a
  cached one asks for asset files the next build has already replaced.
- **Caddy is still §3's answer and is still not installed.** This does not
  replace it: TLS for the television is the half Caddy is really for, and the
  day it arrives it takes `/` over exactly as it takes `/media` over. What was
  in the way was serving the household's library through a dev server.
- `serve.sh` rebuilds when `web/src` is newer than the bundle. Without it the
  agent restarts, serves January's bundle, and nothing says so.
- `dev.sh` refuses to start on a held port and prints `up`/`DOWN` per service.
- `topics.yaml` is the feed's primary source; the scanner runs hourly.
- ~8,000 videos in catalog. RSS backfills missing `published_at` for recent uploads; older gaps are filled by the metadata backfill.
- **The backfill runs on a timer** (`BACKFILL_INTERVAL`, default 6h, after `BACKFILL_START_DELAY` of 10 min; zero disables it). It handled a missing `published_at` from the day it was written and then waited for a button nobody pressed: 1127 of 8056 videos reached the catalogue undated, and the feed excludes an undated video outright. A pass that only runs when someone remembers it does not run.

## 9. Open questions

- ~~What make is the TV at home?~~ A Chromecast with Google TV (Android 14, 1920×1080). It runs the native app's TV build, so certificates no longer come into it.
- ~~Is there an external SSD?~~ Yes — `/Volumes/Data2/Youtube`, 437 GiB. See §2.

### The narration pass moved to the server (2026-08-29)

`POST /api/videos/{id}/narration` starts a pass; `GET` reports how far it has
got and returns the clips ready so far; `DELETE` cancels one. Measured on the
running stack, one 8-minute video: **242 cues, 238 clips, 176 seconds**, with the
first clip playable after about a second and `1.6077s` of audio fitted into a
`1.60s` slot.

**Why it moved.** Narration lives in the browser — about three thousand lines
under `web/src/features/watch/application/` — and that is not being replaced; it
works there. What it cannot do is run on a phone with the screen off, and §8's
risk 4 is exactly that: a thousand text-to-speech requests from a backgrounded
app is the work an operating system suspends. A manifest and some audio files is
ordinary playback.

- **The VTT parser was ported, not rewritten** (`narration_vtt.go`), together
  with the browser suite's own cases. The one thing the port had to get right
  that TypeScript got for free is that **offsets are runes**: the original counts
  UTF-16 code units and slices the joined text by them, and counting bytes would
  put every clause cut in the wrong place the moment a line contains a
  Vietnamese vowel. There is a test that fails on the byte version.
- **It reuses the browser's own translation cache**, under the same partition key
  (`omniroute:<model>` for the draft, `style:<id>` for a chosen voice). So a
  video already narrated in the browser is already translated for the app, and
  the reverse — and a restarted pass is cheap.
- **A video is read in a voice chosen for it** (`translation_style.go`, 0.1.20):
  the draft (the cold sweep's local model) or the configured model as chuan,
  lay or bua, recorded per video in `translation-style.json`, never a setting.
  Voices are kept side by side and the draft is read under any line the chosen
  voice lacks. Every writer of the `.vi-mt.vtt` track lays the chosen voice over
  the draft, the sweep included, or it would put the draft back. Cached lines
  live under two keys (the server's raw text, the browser's SHA-1); every
  reader takes both (`seedTranslations`). It
  reuses `synthesise`, `atempo`, `tempoFor` and the TTS cache too, which is why a
  clip fitted here is byte-for-byte the file the browser would have fetched, at
  the same path.
- **The pass is detached from the request that starts it.** `POST` answers 202
  and returns; a request held open for minutes dies to a phone locking its
  screen and takes the pass with it. So the context is `Background()`, not the
  request's — tying it to the request would cancel the pass the instant the
  handler returned.
- **Progressive, not all-or-nothing.** Waiting for a whole video is minutes of
  silence; the clips already fitted are playable now, and the client polls for
  the rest exactly as it polls for a stream.
- **Registry in memory, work on disk.** A pass cannot survive a restart, so
  neither should the claim that one is running — but everything expensive is on
  disk, so a restarted pass is fast rather than repeated.
- **No translation model configured is a refusal, not an attempt.** Translating
  into a partition named after nothing is worse than a cold cache: the answers
  land where they will later be read back as another model's work.
- **A line that cannot be said in its slot is dropped**, the same rule
  `serveFitted` already follows: squeezing to the maximum costs two lines to keep
  one — unintelligible at that tempo, and it overruns into the next cue. Four of
  the 242 went that way.
- **The slot is the gap to the next cue's start, not the cue's own length.** A
  line may be written short and still have the silence after it to be said in;
  fitting to the shorter of the two speeds up lines that had time to spare.
- **`durationSeconds` in the manifest is the slot, not the audio's length.** It
  is what the client ducks by, and ducking has to end when the line's time is up
  rather than when its file happens to stop.
- **The clips are served by `/media`**, so the bytes never pass through the
  handler. Their WAV headers carry `0xFFFFFFFF` sizes — ffmpeg writes atempo
  output as a stream — which `ffprobe` and both platforms' players read
  correctly, and Python's `wave` module does not. Recorded because it looks like
  a corrupt file to anything that trusts the header.

### The repositories moved to the external volume (2026-08-30)

`~/Documents/git` is now `/Volumes/Data2/git` — all nine repositories, 17 GB,
210,784 files. The internal disk went from **504 MB free to 35 GiB**, which is
why this happened: the iOS simulator runtime (§ below) is an OS-managed asset in
`/System/Library/AssetsV2` that cannot be relocated, and there was no other 8 GB
to give it.

- **`rsync` was the wrong tool and failed quietly.** macOS ships openrsync
  (`rsync version 2.6.9 compatible`), which does not accept `-X`; given it, the
  command printed its usage and **exited 0**, having copied nothing. With `-E`
  instead it aborted partway on a file carrying extended attributes —
  `Permission denied` on a `-r--r--r--@` git object, then `unexpected end of
  file` — and again exited 0, having copied 58 of 210,784 files. Both failures
  are indistinguishable from success at the shell. `ditto` is the macOS-native
  tool for this and copied everything, verified directory by directory.
- **Twenty-one LaunchAgents pointed at the old path**, this stack's among them.
  They were booted out first, rewritten, and bootstrapped back — 20 loaded;
  `com.luke.meeting-llm` failed, and had also failed to *boot out* beforehand,
  so it was already not running and this move is not what broke it.
- **Eight Python venvs carry the absolute path in every `bin/` shebang.** The
  first pass found five by guessing at names and missed three; `find . -name
  pyvenv.cfg` found all eight, and the three missed ones held 160 scripts
  between them. A venv whose shebang points at a path that no longer exists is
  an interpreter that cannot start, so this had to be exhaustive rather than
  representative.
- **A git worktree keeps its link in two files, both absolute.**
  `VieNeu-TTS-v305/.git` names the worktree's admin directory and
  `VieNeu-TTS/.git/worktrees/*/gitdir` names the checkout. Rewriting one leaves
  a worktree git will not open.
- **`dev.sh` wrote `$HOME/Documents/git`, not the absolute path**, so the pass
  that rewrote `/Users/lucnguyen/Documents/git` skipped it in silence and the
  speech server would have been unreachable — the failure §5 records as the
  worst kind, since narration going silent points at everything except a path.
- **`Owners: Disabled` on this volume does not lose file modes.** Checked
  deliberately before trusting it with the cookie jars: `data/cookies` is still
  `0700` and every jar `0600`, and the SSH key still `0600`. §6b's protection is
  file mode, so a volume that dropped it would have published the household's
  Google sessions to anything running as any user.
- **The source was deleted only after counting files per directory** — nine
  directories, all equal — and after confirming the venvs start, every
  repository resolves its HEAD, the worktree opens, and all eight ports answer.

**§8 risk 1 now reaches the build and the boot.** The volume dropping already
meant losing the library; it now also means no repository, no toolchain, and a
login agent whose `boot.sh` is *itself* on the missing volume. That last part
degrades correctly rather than silently: launchd cannot find the script, the
agent fails, and `KeepAlive` with `ThrottleInterval 30` retries every thirty
seconds until the volume mounts. `boot.sh`'s own five-minute wait for
`/Volumes/Data2` is now a second line of defence rather than the first.

## Playlists and Missed reach the web (2026-09-02)

Both were built on the phone first and both are the server's work as much as the
client's, so the web was a release behind on two features the household uses
daily. It is not now, and the logic is the phone's rather than a second reading
of it.

### Playlists

The four routes (`POST /api/playlists`, `PATCH`, `DELETE`, `POST /{id}/items`,
`DELETE /{id}/items/{videoId}`) were already there; the web called none of them
and its pages said, at length, that a write would be undone by the next account
scan. That was true when the only playlists were an account mirror and it is the
comment that had to change first — a stale reason is worse than none, because it
argues against fixing the thing it describes.

- **`GET /api/playlists?videoId=` is what makes the dialog one request.** Every
  row comes back with `containsVideo`, so a screen that cannot draw the lists
  without the ticks, or the ticks without the lists, asks once.
- **The first row is the saved shelf**, which is the pinned set and not a row in
  `playlists`. That is *why* it cannot be renamed or deleted, rather than a rule
  invented for the dialog.
- **Save applies the difference, one request per change** — not one call carrying
  the final state, which is the shape that empties a playlist the day a client is
  wrong about what was in it.
- **A new playlist is created *and* filled in one press.** Leaving the add to a
  later press of Save would make a named-but-empty list the outcome of
  cancelling.
- **The card menu says "Save to playlist" whatever the answer is.** It used to
  write one bit and say "Saved"; a video already on the shelf can still be wanted
  in a collection, and a label that follows the bit says the question has been
  answered when it has not been asked.
- **A playlist row is its own card variant.** It was `fromYouTube`, which is
  right for Watch later and wrong here now: one of them can be edited and the
  other cannot, and one variant for both is one chance for that to be forgotten.

### Missed

`GET /api/feed/missed`, as a chip beside All and Live, and every rule the phone
settled holds here: the request runs on every visit to Home because whether the
chip exists is decided by whether it comes back empty; the answer that draws the
chip is the page it shows; and paging asks the same route rather than the feed.

**Its identity is `__missed`, not `Missed`.** `All` and `Live` are short enough
to pass the untranslated guard and a third English word here fails it — rightly,
since the guard cannot tell an identity from a label by looking. The phone's chip
key is the same string for the same reason.

## The feed was ranking the whole library on every request (2026-09-06)

Reported from the phone: pulling Home down waited about three seconds on a
skeleton, and opening a video waited longer and sometimes never arrived — "lâu
lâu xuất hiện", over a LAN to the Mac mini. Measured against the running stack
before a line was read, and the network was the first thing ruled out: the feed's
JSON is 24 KB.

| | before | after |
|---|---|---|
| `GET /api/feed` | p50 **724ms**, max 2.2s | p50 **6ms** |
| the same after 30s idle | **1.99s** | **16ms** |
| `master.m3u8`, cold | 2.9s–5.3s | unchanged |
| resolves for one cold open | **3** | **1** |
| `master.m3u8` after `/stream` warmed it | — | **6.9ms** |

**The cost was in Go, not in Postgres.** `VideoRetention` and
`ImpressionCoverage` are unbounded aggregates and read as the obvious suspects;
measured with `EXPLAIN (ANALYZE)` they are 20ms and 4ms. What decided it was a
differential rather than a profile — `pageSize=1` cost 0.73s and `pageSize=100`
cost 0.66s, so the work scaled with the library and not with the page.

- **An ordering that is already being served does not need ranking again.**
  `GetFeedPage` called `rankAll` unconditionally — every video in the library
  scored, sorted, quota'd and diversified — and then read the snapshot, whose
  whole purpose is that the ordering is *frozen* while it lives. The only thing a
  fresh ranking could contribute was material that arrived after the ordering was
  built, and it was paid for on page two, page three and every pull-to-refresh
  alike.
- **So the library is fingerprinted, and the rank is skipped when it has not
  moved.** Over the ids rather than the count: an ingest that adds one video and
  drops another leaves the count where it was, and the ordering would go on
  believing it had seen material it never had. FNV-1a over 43,079 ids is well
  under a millisecond, against the ~700ms it decides whether to spend.
- **The feed still reacts.** Nothing about *when* an ordering is rebuilt changed:
  `InvalidateUser` still drops it the moment somebody watches something, and the
  TTL still expires it. What is gone is re-ranking to produce an answer that was
  then discarded.
- **The projection refreshes behind the caller.** The catalog projection is held
  for 30s, and the refresh ran in front of whoever found it stale — so one
  request in every thirty paid a second and a half extra, which is exactly the
  "lâu lâu" in the report. It is served stale and refreshed in a goroutine now,
  on a context of its own; the first caller after a restart still waits, having
  nothing stale to be served. The `inFlight` field the struct already carried was
  written for this and never used.

### One video, three resolves

Opening a video asks for the master playlist and both media playlists at once,
and on a video nobody has opened for ninety minutes all three miss the cache
together. Each called `ResolveTracks` on its own: three yt-dlp processes and
three requests to YouTube for one press of a thumbnail, measured at 3.01s, 3.05s
and 3.50s.

`singleflight` on the key collapses them. The caller's wall time is unchanged —
the two that lose now wait on the one that wins — and what changes is what
YouTube is asked, which is the counted, rate-limited thing.

- **The shared call runs on a context of its own.** A player that gives up on the
  master playlist would otherwise cancel the resolve the other two are waiting
  on, and throw away an answer that was seconds away. Bounded, because nothing
  can then cancel it.
- **The "hls tracks resolved" line moved inside the shared call.** Left where it
  was, the losers logged it too — three "resolved" lines for one run of yt-dlp,
  which is the very thing the sharing exists to stop, now merely invisible.
  Measured: it said three, and the three timestamps were the same millisecond.
- **The re-resolve after a refused segment is untouched.** That path has its own
  cooldown and its own reason, and sharing it would be sharing a retry.

### The ladder is resolved when the player asks how to play, not what to play

`/api/videos/{id}/stream` is what the app reads before fetching a playlist, so
the resolve starts there — fire and forget, and it collapses into the player's
own request through the singleflight above, so the worst case is unchanged.
Measured: a video warmed by `/stream` alone answered `master.m3u8` in 6.9ms.

- **Not on a prefetch.** That boundary is about requests upstream — hovering a
  card downloads nothing and asks YouTube nothing — and a resolve is exactly
  such a request.
- **Once a minute per video**, through the same `askedRecently` the download
  submit uses. The player polls `/stream` every five seconds while a download is
  pending, and a warm on each would be twelve crossings a minute to be handed a
  playlist ingest has held for the last ninety minutes.

## The narration voice was a stranger's, and nothing failed (2026-09-24)

Reported as a macOS upgrade having lost the household's cloned voice. The
upgrade had lost nothing; what it did was reboot the machine, and this has been
one race away from happening since `dev.sh` learned to start the speech server.

The speech service lives in another repository and keeps a venv beside itself.
`dev.sh` started it with bare `python3`, which on this machine resolves to
anaconda — where `vieneu` is **3.0.5**, a version whose v3turbo engine has no
`add_voice`. So the cloned voice could not be enrolled, and its own log said so
in three lines nobody was reading:

```
ERROR   - không nhân bản được 'Lê Yến': 'V3TurboVieNeuTTS' object has no attribute 'add_voice'
WARNING - giọng 'Lê Yến' KHÔNG có, thử fallback 'Thục Đoan'
WARNING - fallback 'Thục Đoan' cũng KHÔNG có -> dùng default gói
```

- **Nothing failed, and that is the fault.** The server started, bound the port,
  answered 200, and read every line of narration in a voice nobody chose. A
  silence would have been traced in minutes; a wrong voice was blamed on the
  operating system for a day. **The `no_tier` lesson in a new place** — the worst
  answer is not an error, it is a plausible one.
- **A second symptom was sitting beside it and nobody joined them up.** That
  build is also the slow one: 8–32s per line in the log against ~3s now. Two
  complaints, one process.
- **Winning a race for a port is worse than losing it.** `:8002` belongs to a
  launchd agent (`com.user.robot-vieneu`) that starts at boot with the right
  interpreter. `dev.sh` asked `lsof` once, found the port free because the agent
  was still loading a model, and took it — after which the agent crash-looped on
  `address already in use` **4,806 times**, each iteration loading the model
  again. Asking a port once is asking about a moment; the script waits ten
  seconds for an owner now.
- **A service from another repository is started with that repository's
  interpreter.** `$(dirname "$TTS_SERVER")/.venv/bin/python`, falling back to
  `python3` only when there is no venv there. Which Python is on `PATH` is a
  fact about the shell that happened to launch this, and it decided which voice
  the house heard.

### The upgrade that came with it, and what it measured

`vieneu` went 3.6.0 → **3.8.3** in the service's own venv. Benchmarked through
the endpoint this gateway actually calls (`POST /v1/audio/speech`,
`storytelling`, the cloned voice), five runs a case, median:

| | 3.6.0 | 3.8.3 | audio | RTF |
|---|---|---|---|---|
| 65 chars | 0.60s | 0.57s | 3.3s | 0.17 |
| 256 chars | 3.08s | 3.01s | 13.8s | 0.22 |
| 778 chars | 9.04s | 8.53s | 43.6s | 0.20 |

**Flat, and that is the honest answer.** 3.7.0's headline is `nhanh 6×` and it
is CUDA graphs; this Mac runs the torch-free ONNX path, where the only relevant
change in nine releases is 3.6.5's `cut CPU load on the voice-cloning path`.

- **The first measurement said 2.9× and was warmup.** The 3.6.0 short-text
  median came off a server that had been up for seconds. Rolling back and
  re-measuring — rather than keeping the flattering number — is what produced
  the table above. **A version is part of the measurement**, and so is how long
  the process has been running.
- **What the numbers cannot answer is whether it still sounds like her.** 3.8.0
  re-enrolled the preset `Trúc Ly` from a new clip and stopped the encoder
  appending 455 audible padding frames to a reference — and this household's
  clone borrows its codes from exactly that preset. A question for ears, with
  `pip install vieneu==3.6.0` as the way back.

## The pass paid to translate Vietnamese into Vietnamese (2026-09-25)

Reported from the phone, and it is a bill rather than a symptom: *"có vẻ như ở
mobile, nó tự dịch tiếng anh sang tiếng Việt dù có sub việt sẵn."* True, and the
app was innocent — it asks `POST /api/videos/{id}/narration` and nothing else.
Both halves of the fault are here, and they are one sentence: **nothing in the
pass ever asked what language it had picked up.**

- `narrationCues` took whichever `.vtt` `os.ReadDir` handed over first, which is
  alphabetical — so `…en.vtt` beat `…vi.vtt` **every time** a video carried
  both.
- And `runNarration` then sent it to the model whatever it was. A video whose
  only track is Vietnamese was translated from Vietnamese into Vietnamese.

Measured across the library before a line was changed, by reading the pass's own
cache (`narration.vi.json`, partition `omniroute:sub_translation`) against the
`.vtt` files beside it:

| | |
|---|---|
| Vietnamese track only, translated anyway | **40 videos, 6,806 lines** |
| Vietnamese *and* English present, translated from English | **4 videos, 311 lines** |
| `BwiK3MiwYfc`, 22 Sep | one cue in, one cue out — *"Đến giờ ăn cơm rồi gọi ba xuống"* → the same sentence with commas added |

That last row is the whole entry in one line: money spent on punctuation.

- **The web app has had the rule since before this endpoint existed**, and this
  is it moved rather than invented: `hasHumanVietnamese` there prefers any `vi*`
  track that is not our own `vi-x-mt`, and `loadViSubtitles(viSub.url, 'vi')`
  then reads it as it is — `vietnameseFor` returns the source text unchanged
  when `_sourceLang !== 'en'`. Two clients, one library, and only one of them
  was spending.
- **`narrationSource` is a named function**, for the reason `wholeSeconds` and
  `channelToken` are: nothing in the type system catches a pass that opened the
  wrong file. It translates, it speaks, it reports `done` — and the only place
  the mistake shows is an invoice.
- **A seeded map, not a flag.** `translations[cue.Text] = cue.Text` for a
  Vietnamese source, and `translateInto` then asks for nothing because it only
  ever asks for what is missing — the same mechanism that makes a restarted pass
  cheap. A boolean beside it would be a second answer to one question.
- **The translation model is consulted only when there is something to
  translate.** It used to be demanded first, so a Vietnamese video on a machine
  with no model configured failed with *"no translation model configured"* —
  a video that needs nothing but a voice, refused for want of a translator.
- **Our own output is still skipped.** Reading `…vi-mt.vtt` back would narrate
  Vietnamese into Vietnamese, which is this fault wearing the pass's own clothes,
  and the comment that said so was the one correct language check in the file.

Measured after, against the running library on `0c7tCywpHpI` — a Vietnamese
video carrying YouTube's English auto-translation beside its own captions, which
is exactly the shape that was reported. A second gateway on `:8199` from the
same environment, so the household's own was never interrupted:

| | |
|---|---|
| the clips | `Mọi người vẫn thường hay nghĩ là…` — the `.vi.vtt` lines, verbatim |
| 20 seconds in | 36 of 202 spoken |
| `narration.vi.json` | **not written** |
| `translate.log` | **not touched** — last line 40 minutes before the pass |

The tests are at both seams: `narrationSource` for the choice, including the
folder order that caused it, and one through `runNarration` asserting a
Vietnamese video narrates on a machine with **no translation model and no
synthesiser configured at all** — a test that reached either would be a test
that spends money to pass. Red before the fix on the reported case, with the
English line named in the failure.

## A broadcast on air for fourteen hours was offered a file's tiers (2026-09-26)

Reported from the phone about one video: *"sao video này ko play đc trên mobile:
VsQWkHo_E4o"*. The app was innocent — it reads `/stream` and plays whatever tier
it is handed — and so was desktop, which had not been tried and would have failed
in exactly the same way.

`VsQWkHo_E4o` is a 24/7 station and it was **live at the moment it was reported**:
yt-dlp answers `is_live=True`, `duration=None`, 35 concurrent viewers, and all 14
of its formats are `m3u8_native`. The gateway offered `hls` and `remux`, and both
answered 502:

```
WARN resolve hls tracks   error="no directly playable format available
      (saw 8 formats: 0 without a url, 8 behind a manifest; video-only 0; audio-only 0)"
WARN resolve remux urls   error="every resolved url was refused: probe: upstream answered 200"
```

Which is the thing §4's live branch already says in a comment written from a
measurement: *"all seven of a live video's formats are m3u8_native and not one is
a plain https file."* The branch was right; its **guard** was wrong.

### A freshness window cannot be the last word when nothing refreshes it

`is_live_now` is computed in SQL so that no reader invents a second definition of
"on air", and that is still the right instinct:

```sql
live_status = 'is_live' AND live_checked_at > now() - interval '30 minutes'
```

The row for this video:

| | |
|---|---|
| `live_status` | `is_live` |
| `live_checked_at` | 2026-09-25 22:39:35+07 |
| age | **13h 55m** |

So `is_live_now` was false, the route fell past its live branch, and the file
path could not work. Meanwhile `/api/live/VsQWkHo_E4o/master.m3u8` served a full
144p–1080p ladder the whole time — the video was never unplayable, it was only
ever described wrongly.

**Why the row went stale is the part worth keeping.** `ScanLive` runs every ten
minutes over 417 channels and finds around twenty, and it reads each subscribed
channel's `/streams` tab. This channel is subscribed, and its `/streams` tab
lists **nothing at all** — measured, `entries 0`. No pass was ever going to
correct that row. A window that expires is only honest if something is
guaranteed to wind it; here nothing was.

### The route asks upstream, and only when the row cannot vouch for itself

`decideLive` is a pure function with three answers, and the third is the entry:

| | |
|---|---|
| `is_live_now` true | `liveYes` — believed on its own |
| `live_status = 'is_live'`, stale | `liveAsk` — resolve once and let upstream say |
| anything else | `liveNo` — the file path, untouched |

- **`liveAsk` is kept apart from `liveYes` rather than folded into it**, because
  the two want opposite answers when the resolve fails: a fresh row is believed
  and its video plays, a stale one is not and falls through. There are **589**
  `is_live` rows in this library and **21** of them fresh; most of the rest are
  broadcasts that ended, and serving a live tier for those would be this fault in
  the other direction.
- **`ResolveLive` already answers this exact question** — `is_live` false for a
  finished broadcast, and its own comment says *"Not an error: the caller asked
  whether this is live, and it is not."* Nothing new had to be built.
- **The resolve is not new cost.** A stale row already ran yt-dlp twice on this
  path — the ladder warm-up and the master playlist — and both runs failed. This
  replaces two failures with one answer, and `resolveLive`'s one-minute cache
  means the playlist request behind it reuses it.
- **Reading `live_status` directly was refused**, though it is one line and it is
  what the `is_upcoming` branch does. That branch can afford it because being
  wrong there costs one scan interval of "starting soon"; being wrong here costs
  a live tier over 568 finished broadcasts.
- **A named function, not a condition in the handler**, for the reason
  `wholeSeconds` and `channelToken` are: nothing in the type system catches a
  liveness guard that is wrong, because both answers are a valid `bool` and both
  requests return 200.
- **No write-back to `live_checked_at`.** It was costed: it needs a
  `SetLiveStatus` RPC through proto, catalog and postgres, and what it buys is a
  saved resolve on the second open and a red dot in the feed. Recorded as a
  follow-up rather than done here, because the row being stale is no longer what
  decides whether the video plays.

### Measured, on a second gateway at `:8190` so the household's own was never interrupted

| video | state | old | new |
|---|---|---|---|
| `VsQWkHo_E4o` | stale `is_live`, **on air** | `hls`,`remux` → **502** | `live` → **200, 6 variants** |
| `pejctw3lecM` | stale `is_live`, finished | `hls`,`remux` | `hls`,`remux` — *"stale live row has finished"* |
| `lkbsgMXODFg` | fresh `is_live` | `live` | `live` |
| `06zfrpIbZI8` | `was_live` | `hls`,`remux` | `hls`,`remux` |
| `nYDI_ywrq8s` | `is_upcoming` | `upcoming` | `upcoming` |
| `VREskKM-hkk` | no live status | `hls`,`remux` | `hls`,`remux` |

The loop is one command that asks `/stream` and then **plays whatever tier the
app would have picked**, in the app's own order — so it is red on the reported
symptom rather than on a server error somebody has to interpret. 1.6s, and it was
green on a control video throughout.

### And one thing the app should read and does not

`StreamDto` in the app declares `live`, `hls` and `local`, and the gateway sends
`hls` and `remux` **always together** — so `remux` being unread has never cost a
playable video, and it did not cost this one either, since both 502'd. It is
still the fourth tier declared on this path and the app's own charter has paid
for that shape three times. Worth reading the day HLS fails where remux would
not.

## Nothing ever wound the clock the Live chip reads (2026-09-26)

Asked as the obvious follow-up to the entry above — *"ủa mà tại sao cái video đó
nó ko nằm trên live?"* — and it is the same frozen number, one list over. The
playback fix stopped depending on it; this is the half that still did.

Measured, with the broadcast on air and 34 concurrent viewers:

| | |
|---|---|
| `/api/live` as `u_luc` | **18 videos, and not this one** |
| the channel's `/streams` tab | **0 entries** |
| the channel's `/live` | `ERROR: The channel is not currently live` |
| the channel's `/videos`, top 40 | not listed, and `live_status` on **0 of 40** |
| `u_luc` follows the channel | yes — so the subscription join was never the problem |

So YouTube does not surface this broadcast on the channel at all, and `ScanLive`
reads the channel. That pass was never going to find it.

### What had written `is_live`, once

The gateway's own log from the night before, on a row nobody had touched since:

```
22:39:34  stream offered  video=VsQWkHo_E4o  tier=hls+remux   ← the 502
22:39:35  live_checked_at written
22:40:30  stream offered  video=VsQWkHo_E4o  tier=live        ← it worked
22:42:49  stream offered  video=VsQWkHo_E4o  tier=live
```

**The app opening the video is what did it.** `fillDescription` posts to
`/api/videos/{id}/metadata`, that runs a full `Preview`, and `UpsertVideo` writes
`live_status` and `live_checked_at` as a side effect. For thirty minutes the video
played and sat on the Live chip.

**And it can never happen again**, because that endpoint refuses once a
description exists — which is the right rule, written to stop a second full
metadata request per video. Measured just now:

```
POST /api/videos/VsQWkHo_E4o/metadata → {"updated":false,"skipped":true}
live_checked_at → 2026-09-25 22:39:35   (unmoved)
```

A freshness window is only honest if something is guaranteed to wind it. Nothing
was.

### The other half: 568 rows that never heard the broadcast end

| | |
|---|---|
| rows saying `is_live` | **589** |
| of those, fresh enough for the chip | **21** |
| stale | **568**, oldest last checked **22 August** |
| stale, of a followed channel | **480** |

Nothing ever wrote `was_live` for a broadcast that finished, and that is not only
a missing chip entry: `ListVideoFeatures` exempts an `is_live` row from the
ranker's 365-day age filter, so 480 finished broadcasts keep an exemption they
are not entitled to.

### `ListStaleLive`, and a pass that drains rather than rotates

`GET` the oldest claims, ask YouTube one at a time, write back the word it gives.
The set then **shrinks**: a finished broadcast settles into `was_live` and is gone
from it for good, and one still running has its clock wound and goes to the back.

- **The newest claim goes first, and the first version had it backwards.** A row
  confirmed on air leaves this set for thirty minutes — that is what the cut
  means — so the newest end of it is exactly "the broadcasts something confirmed
  recently, whose confirmation has just expired", and the oldest end is almost
  entirely broadcasts that ended weeks ago. It still drains from either end,
  because a settled row is gone for good and every pass therefore shortens the
  set by its whole quota; the direction only decides which rows are asked
  **first**. See the measurement below — oldest-first put the reported video 544
  rows back.
- **The quota is chosen against the set it drains *to***, not the backlog it
  starts with: around twenty broadcasts are on air across this household's
  channels at any time, so the whole live set fits in one pass and the
  thirty-minute cut never drops one. It does not have to cover the backlog,
  because the ordering puts the rows that might be live at the front.
- **The pacing is the metadata backfill's, unchanged**: serial, four seconds
  apart, and a cutoff after five consecutive failures. Its own comment is why —
  an earlier version of that pass running eight at once had YouTube answering
  every full metadata request on this address with *"Sign in to confirm you're not
  a bot"*, which took stream resolution down with it. This is the expensive kind
  of request, and 568 of them impatiently is exactly §8 risk 6.
- **A row that can never be settled would wedge a queue ordered oldest-first.**
  A members-only or deleted video answers nothing, so its word never changes and
  it is handed back at the head for ever — measured on the eight oldest rows, one
  was members-only. Failures are remembered **in the process**, not written down:
  `live_status` is yt-dlp's own word and inventing one it did not say is how a
  column stops meaning anything, so the row is left alone and simply not asked
  again this run. A restart asks once more, which is the right frequency for "has
  this become describable again".
- **Silence is not an answer, and the upsert already knew it**: a video carrying
  no `live_status` leaves both columns exactly as they were. So a preview that
  names none is not written and not asked again — writing it would cost a request
  and leave the row in the set for ever.
- **After the channel walk, never instead of it.** The walk is the cheap half and
  finds broadcasts this library has never heard of; this is the expensive half and
  only ever confirms rows it already holds. A failing walk must not skip it — the
  rows needing confirmation are precisely the ones the walk cannot see.
- **The cut is written out three times, not shared.** `ListLive`,
  `ListVideoFeatures` and `ListStaleLive` all say
  `live_status = 'is_live' AND live_checked_at > now() - interval '30 minutes'`,
  and the three want opposite sides of it. What matters is that they agree: a row
  this pass does not collect is a row `ListLive` is already hiding, and the day
  they differ is the day a broadcast is neither listed nor rechecked.
- **Household-wide, unlike `ListLive`.** Whether a broadcast is running is a fact
  about the broadcast; who is shown it is a question for the read.

### Every test proven to fail

Six, and each was run against a deliberate break of the thing it guards:

| break | goes red |
|---|---|
| never write back | the two that assert `is_live` refreshed and `was_live` settled |
| do not remember a failure | the undescribable-video test, which asks twice |
| treat silence as an answer | the no-status test |
| remove the quota and the cutoff | both pacing tests |

The one that matters most is the first: `live_checked_at` moves only when an
upsert carries a `live_status`, so a pass that probed and wrote nothing would
leave the row exactly as stale as it found it, at the cost of every request.

### The ordering was measured, and it was wrong the first time

The first version ordered by oldest claim, on the reasoning written into its own
comment: *"oldest first, which makes this a draining backlog rather than a
rota."* True about the backlog, and it misses the point of the pass.

Deployed and measured on the first real run:

```
13:29:53  live recheck  probed=20  still_live=0  settled=18  remaining=50
          is_live 589 → 576, was_live 131
```

Working — and `still_live=0`, because every row it reached had ended in August.
The video that was reported sat **544 rows back**: its claim was 15 hours old
against a backlog going back five weeks, so at a quota a pass it would not have
been asked about for **seven hours**. The pass drained beautifully and did not fix
the bug.

The confusion was between *oldest claim* and *most in need of asking*. What
decides the second is which rows might still be on air, and the cut itself says
where those are: **a row confirmed live leaves this set for thirty minutes**, so
the newest end of the set is the recently-confirmed ones whose confirmation has
just lapsed. Reading from that end asks about a broadcast somebody may be
watching on the first pass, whether there are fifty forgotten rows behind it or
five hundred — and settles those five hundred at exactly the same rate, from the
other end.

**A pass that is measurably doing work is not the same as a pass that fixes the
thing it was written for**, and one log line said both.

### Nothing can trigger the live scan, which is how the ordering shipped wrong

The topic scan, the account scan, expansion and the metadata backfill each have
an RPC. The live scan has only its ticker, and the recheck hangs off that ticker —
so there is no way to ask for a pass, and the loop for this work was "restart the
stack and wait fourteen minutes". That is how a wrong ordering got as far as a
deploy: the cost of checking it was a quarter of an hour, so it was reasoned about
instead of measured.

Forcing one needed a throwaway in-package test calling `recheckKnownLive` against
the real catalog and the real yt-dlp — written, measured, deleted. Recorded rather
than fixed, because an RPC for it is worth having for its own reasons and not as a
side effect of this entry.

The forced run is also where the failure path was seen for real rather than in a
fake: `orOBmSB1cHY: Private video` → `preview failed` → skipped for the run, and
the rows behind it reached.

### Measured, on the household's own stack

| | |
|---|---|
| the pass | `live recheck probed=20 still_live=1 settled=18 remaining=50` |
| the row | `is_live`, `live_checked_at` now, from fourteen hours stale |
| `/api/live` as `u_luc` | **20 videos, VsQWkHo_E4o first** — it was 18 without it |
| `is_live` rows | 589 → 552, `was_live` 131 → 155, and draining a quota a pass |

## Scrubbing had no picture, and yt-dlp was never the problem (2026-09-27)

Reported as: dragging a video's bar shows no image of the moment being aimed
at, with the suspicion that something was wrong in yt-dlp. It was not.

**Measured before a line was written.** `yt-dlp -F` on any video lists the whole
storyboard ladder, and `-j` carries everything needed to draw from it:

| rung | tile | grid | sheets, 10-minute video |
|---|---|---|---|
| `sb0` | 320x180 | 3x3 | 15, ~750 KiB, 135 stills |
| `sb1` | **160x90** | 5x5 | **6, ~282 KiB, 150 stills** |
| `sb2` | 80x45 | 10x10 | 2 |
| `sb3` | 48x27 | 10x10 | 1 |

So the ladder was always there and nothing ever read it. `ResolveTracks` drops
every rung twice over — `protocol` is `mhtml`, which fails the http check, and
`vcodec`/`acodec` are both `none`, which matches no branch of the `switch`
below it. Neither was wrong: that function resolves *playable* tracks.

- **The 180-tall rung is copied, and which rung that is was decided twice.**
  `sb1` went in first, on the measurement above: fewer sheets, a third of the
  bytes, and *more* stills than `sb0`. That was a true trade and the wrong one,
  and it was the phone that showed why — see the app charter. Its preview covers
  the whole player, so a 160-pixel tile is enlarged **6.75x** on a 1080-pixel
  picture, which is not a soft preview but a blocky one. 320 makes it 3.4x.
  - **The finer grid was not lost.** 180's sheets hold 9 stills against 25, so
    there are more of them and the *interval* comes out the same: measured on
    one video, 1.9583s per still at both rungs. What is paid is disk.
  - **Rungs are named by height, whatever the video's shape.** A portrait upload
    answers 101x180 where a landscape one answers 320x180, so the picker reads
    height and nothing else.
- **The sheets are copied, not linked.** Measured: the same URL without its
  `sqp`+`sigh` answers **403**, and there is no `expire=` to read a lifetime
  from. A URL stored in the catalogue is therefore a preview that works until an
  unknown day. Copying them is `narration-tts`'s pattern, and it means both
  clients load a still the way they load every other image in the library.
- **The disk is the store and the catalogue knows nothing.** A row earns its
  place when something *queries* by it, and nothing does: no ranking, no feed
  and no listing has an opinion about storyboards, and the only reader is one
  watch screen asking about one video. `spec.json` sits beside the sheets it
  describes, where the two cannot disagree — a row saying "9 sheets" over a
  directory holding 4 is a fault this arrangement cannot have.
- **A sheet is named after its bytes, not its URL.** YouTube serves these from a
  path ending `.jpg` and answers `image/webp`. `/media` is an `http.FileServer`,
  which types a response from its extension, so named `.jpg` every sheet would
  be declared `image/jpeg` to both clients.
- **All or nothing.** A missing sheet in the middle is a hole in the middle of
  the bar: every still past it still has somewhere to be drawn from, so the
  preview would be quietly wrong for the rest of the video rather than absent.
  The directory is removed on any failure, and `spec.json` is written last, so
  its presence is the promise that everything it names is there.
- **`GET`, though the first call copies files.** What a client asks is "what can
  I draw at this moment", and the answer is the same every time; the copying is
  how that is answered the first time. Guarded like `refreshMetadata`, so a
  client may ask on every open — measured, **2.9ms** for a video already copied.
- **404 for a video with no ladder**, which is most of a library of Shorts and
  flat-listed rows. That is a fact about the video rather than a failure, and
  both clients keep the clock they already drew.
- **The geometry crosses, not a picture.** A route that cropped server-side and
  answered one still per request is a request per frame under a moving finger.
  Six numbers and a list of paths is one request per video and arithmetic on the
  client — the same sum in Kotlin and in TypeScript.

Measured end to end: `GET /api/videos/gEWF0LL4IPA/storyboard` → `tileWidth 101,
tileHeight 180, 3x3, interval 1.9583, eight sheets`; the sheets on disk as
`0.webp`..`7.webp`; `/media/…/0.webp` → 200, `image/webp`.

**The interval is a sheet's own duration over its slots, never the video's
length over every slot.** The last sheet is usually only partly filled — six
sheets of 25 hold 150 slots for a video with 128 stills — so the second form
stretches every still's share by however much of that sheet is blank, and the
preview drifts further the longer somebody scrubs. Both clients' tests assert
against the mistake by name.

## Cast: the household's speakers play the library (2026-10-31)

The R1 and the Google Nest speakers (a Nest Audio, two Nest Minis, and any
group made in Google Home) play a video's sound from the library. A session is
the server's, not a phone's: every client sees it, any of them drives it, and
closing all of them changes nothing on the speaker. Plan and decisions:
`docs/superpowers/plans/2026-10-31-cast-to-speakers.md`.

- **`cast` is a service, not gateway code**, because a session has to survive a
  restart and the gateway has no database (§3, rule 1). Schema `cast`, role
  `cast_svc`, one table. A unique index allows one session per speaker that has
  not ended; a new one ends the old as `replaced` in the same transaction.
- **One loop, a second a tick, every session** (`usecase.Engine`), and every
  command takes the same per-speaker lock, so a tick can never load the next
  song over a session a command has just replaced. What a tick decides is
  `domain.Reconcile` — pure, and the whole of the rules below is its table test.
- **A speaker is handed one song at a time**, and the next only when this one
  has ended. Running out of queue stops; nothing related is added.
- **How an end is told from a stop.** A Nest says (`idle_reason` FINISHED vs
  CANCELLED, measured on the Nest Audio and a Mini). The R1 says nothing, and is
  judged by where it was last seen: within 5s of the end is finished. Its
  position is not the device's: xiaozhi-server pushes it every 3s from
  `_wait_song`, so the last report is at most 3s short.
- **Just after a load the R1 still reports `stopped`**, and the previous song of
  ours can still be sounding. A loading session therefore ignores idle until the
  speaker has shown the song it was handed (`load_acked`), and ignores the
  previous key; idle *after* showing it is a song the R1 could not fetch, and is
  skipped rather than called a stop.
- **Another source on the speaker ends the session as `taken_over`** and nothing
  is sent to the speaker. On the R1 that is a different `video_id` (somebody
  asked it for a song by voice); on a Nest, any app but the Default Media
  Receiver (`CC1AD845`).
- **The R1's position stands still while it answers a question** by voice and
  says `playing` throughout. That is copied as it is, never read as a stop.
- **Sound for a speaker is `GET /api/videos/{id}/audio`.** On disk: the AAC track
  copied out once into `<id>/audio.m4a` (`ffmpeg -c:a copy`, one ffmpeg per
  video however many ask), served with ranges. Not on disk: ingest's
  `GET /audio/{id}`, the same AAC track the HLS ladder resolves, in pieces of at
  most 1 MiB — the audio track refuses ≥2 MiB (§4) and a speaker asks for the
  whole file. Pressing cast schedules the download as pressing play does.
- **Narration on a speaker is a stream, `narrated.wav`**, mixed as it is
  fetched: the song decoded by ffmpeg, turned down under each line's slot and
  the line added in Go; a block waits only for the lines that start in it. A
  speaker cannot play a second voice over a URL. `POST /audio/narrated` starts
  the narration pass from where the speaker is and says when the stream can be
  offered (a line spoken); the session plays the song as it is until then and
  reloads from where it is (only while playing; the queue's version is kept).
  The R1 gets it as `<id>~narrated`, so a switch between the two sounds is told
  from a takeover. The R1 streams it since 2026-12-07, when xiaozhi-server
  stopped downloading a song whole and began reading it through ffmpeg as it
  plays (a 2-hour song sounded about a second after the play reached xiaozhi
  and a seek to one hour took 0.3 s; the whole download took 42 s). The
  `narrated-<key>.m4a` file every speaker once waited a whole pass for is gone,
  with `StreamsNarration` (2026-12-07).
- **A song that speaks Vietnamese is not narrated unless asked for on that
  song** (`domain.NarratesSong`): its narration would read its Vietnamese
  captions over its own voice. The language spoken is catalog's
  `spoken_language`, the language of YouTube's automatic (`asr`) captions —
  not `language`, which said "en" for 13,736 Vietnamese titles. Ingest records
  it from the listing every caption fetch makes anyway (`OnListed`); a video
  never listed is asked once at play (`GET /api/videos/{id}/spoken-language`,
  then ingest's `SpokenLanguage`, then Vietnamese letters in the title, which
  are not recorded). No answer rests the video 10 minutes in ingest. Switching
  narration on while a Vietnamese song plays narrates that song
  (`narration_forced_for`). **Applying `services/catalog/migrations/0020_spoken_language.sql`
  and, as `cast_svc`, `services/cast/migrations/0003_narration_forced.sql` is
  required before running the new code**: catalog's video query and the cast
  service's session columns read them.
- **`audio.m4a` is ~3 MB per cast video and is not counted in `size_bytes`.**
  Eviction removes it with the media file (`usecase.CastAudioName`); captions
  beside them stay.
- **A speaker is sent to the address `en0` has as each song is loaded**
  (`adapter/lan`), never one read at the start: it is DHCP's. 169.254.x.x,
  which macOS gives itself before DHCP answers, is no address, and with none
  the load fails at once. `CAST_MEDIA_BASE_URL` overrides. On a speaker,
  localhost is the speaker.
- **The R1s are written down** in `data/cast-devices.json` (`[{id, name, url}]`,
  gitignored): the R1 announces nothing. Online is `/api/media/state` answering
  within 1s. The Nests are found by `castbridge` (pychromecast 14.1.0, mDNS),
  which leaves out a `cast_type` of `cast` — the television.
- **pychromecast's `play_media` defaults to `stream_type="LIVE"`.** A file is
  `BUFFERED`, or a speaker treats it as a stream with no position to seek to.
  And `CastBrowser` browses mDNS only when handed a `Zeroconf`; without one it
  finds nothing and says nothing.

Measured on the real speakers, volume set to 0 first (it was night):

| | |
|---|---|
| Nest Mini, plain `http://` on the LAN | plays — no TLS needed |
| Nest, press to PLAYING (file already cut) | 0.28s spike, ≤1.4s through the whole stack |
| Nest, seek to 60s | 0.14s |
| Nest, end of song to the next one loading / playing | ~1s / ~2s |
| `audio.m4a` cut and served, 185s video | 0.078s, 2.98 MB, AAC only |
| xiaozhi-server fetch + mp3, same video | 0.97s |
| R1, press to playing (song cut, fetched, made mp3) | 5.4s |
| R1, end of song to the next one playing | ~2–3s |
| R1, seek to 60s | ≤4s (the R1 reports position every 3s) |

**A LaunchAgent's own binaries cannot reach the LAN until macOS allows them**
(2026-11-01). Local Network privacy blocks outbound connections to LAN hosts —
and mDNS — from a self-built binary or a Homebrew Python started by launchd:
`connect: no route to host`, measured with one Go binary that reached the R1
from a shell and was refused under `launchctl submit`. Apple's own `curl`
passes; Apple's `python3` does not. Nothing before cast needed it: every other
service talks to localhost or the internet, and speakers fetching *from* the
gateway is inbound. **The fix is one Allow** for `cast` and `Python` in System
Settings → Privacy & Security → Local Network. Until then, `cast` and
`castbridge` started from a terminal work; launchd's copies list no speakers.

## YouTube's music charts — `GET /api/charts/{chart}?region=` (2026-12-10)

The phone app's Charts page (and its TV shelves and the web's `/charts`) asked
for YouTube's music charts. The gateway answers them; nothing below it changed.

- **Read from playlists, not charts.youtube.com.** That site's API
  (`youtubei/v1/browse`, client `WEB_MUSIC_ANALYTICS`) answered 403 with the
  page's own client version. The "YouTube Music Global Charts" channel
  (`UCrKZcyOJVWnJ60zM1XWllNw`) publishes every chart as a playlist and keeps it
  current, and `ListPlaylistVideos` already reads playlists. One page holds all
  hundred rows.
- **Three charts, three regions, one table** (`chartPlaylists` in `charts.go`):
  `top-videos` (weekly music videos), `daily-videos`, `top-songs` (weekly), each
  `vn`, `global` or `us`. The United States was added because the global charts
  read as mostly India's, YouTube's largest audience; the channel publishes
  all three for 68 countries, so another is three lines. Anything else is a 404 without asking upstream. Top artists
  has no playlist and is not offered; nor are the "Top Songs on Shorts" lists.
- **Kept on disk** under `CONFIG_DIR/charts/<chart>-<region>.json`, refreshed when
  older than six hours and only when somebody asks, one upstream request per
  chart however many ask at once (singleflight). A failed refresh serves the
  kept copy with its real `checkedAt`; only a chart never fetched fails.
- **An empty playlist is a failure (502), never a chart**: the playlist reader
  degrades to an empty list when YouTube's answer stops parsing.
- **Movement is against the previous *different* order**, kept beside the
  current one. Against the last fetch it would read "no change" on every row
  for six days of seven. `hasPrevious` is false the first time a chart is seen,
  and the client then draws no movement rather than calling every row new.
- **`inLibrary` is as of the fetch.** A stale `false` costs the client one
  `POST /api/videos/external` that answers at once; a stale `true` cannot
  happen, because eviction keeps the catalogue row.
- Every test was proven to fail against a seeded fault first. Measured on a
  second gateway at `:8190`: all six charts 200, a cold read about 2 s, a kept
  one 10 ms.

### The web's `/charts`

- **Laid out as the phone's page**: the three charts as tabs, the country as one
  button on their row opening a menu of the others, rows ranked with how far each moved (`rankMove` in
  `features/catalog/domain/chart.ts`, the phone's rule). Reached from the
  sidebar, and on a phone from the Settings menu beside Saved.
- **The country is remembered per browser** (`mytube:chart-region`), Vietnam
  first, as the phone remembers it per device.
- **A row opens as a chart, not alone**: `?list=chart:<chart>:<region>` joins
  the queue kinds in `queue.ts`, so next is the next rank and the rail reads
  "Top songs · Global". A `list` naming a chart or country the gateway lacks is
  no queue at all. The row is written to the catalogue first
  (`useOpenExternal`), whose id for a YouTube video is the video's own, which is
  what lets the queue find it.
