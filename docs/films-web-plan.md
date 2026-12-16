# Films on the web — plan (2026-12-15)

Status: requirements settled with the household. Unit 0 done
(2026-12-15): **A, Plex's transcoder**, wins. Unit 1 done (2026-12-16), then one sidebar entry and shelf pages at the household's word. Unit 2 done (2026-12-16): a poster and the hero's More info open `/films/:id`, which shows the browse page until Unit 4's modal. Unit 3 done (2026-12-16): `quality=original&hevc=`, `POST /api/films/hls/stop`, and a segment per Plex connection (a seek hung over a kept-alive one). Units 4–6 done (2026-12-16): the modal on `/films/:id`; a film plays in the site's one player as a `film` tier (hls.js everywhere, quality and track per film per device, the stream stopped by film), under it the film's own details, beside an episode its season; the next episode after a 10 s count. Unit 7 done (2026-12-16): films first in a search, Settings → Plex. Next is Unit 8, the release.

## Goal

The household watches its Plex library (movies and TV shows) in the browser,
browsed like Netflix's web app, from one "Films" entry in the left sidebar.
Every file the library holds must play, the way VLC plays it: MKV, 4K HEVC
with Dolby Vision, EAC3 / DTS-HD MA audio, many subtitle tracks.

The phone and TV already do this through VLC (app v0.3.x, server v0.1.22+).
The web has no film code at all today (`web/src` has no `/api/films` caller).

## Decisions (asked and answered, 2026-12-15)

| | decision |
|---|---|
| Browsers | Chrome on Mac, Safari on Mac, Chrome / Edge on Windows. Not Firefox. |
| Playing | **Keep the original when the browser can**: the video is copied (remuxed into HLS) when the browser decodes it, audio converted when it cannot; otherwise Plex/ffmpeg converts to H.264. |
| Left menu | **One Films entry, after Home**, like the app's Films tab: a shelf's heading opens that shelf whole (`/films/shelf/:key`). Was a group of three (Films, Movies, TV shows), changed at the household's word on 2026-12-16. Shown only while the server's Plex answers (the app's `phoneTabs` rule). |
| Player | **Netflix-like**: full window, black, large controls that hide, episode panel, next-episode button, one menu for audio + subtitles. |
| A title opened | A **modal over the browse page**, route-backed (`/films/:id`), so a link and Back both work. Seasons and episodes in it. |
| Browse page | **Hero banner** (the first Continue watching item, else the newest addition) + shelves; a card **grows on hover** with Play, Mark watched, open. No trailers (Plex has none). |
| Narration | **Yes, in the first round**, through the web's existing narration path, switched in the audio/subtitles menu. |
| Actions | Mark watched / unwatched (movie, season, episode); Delete from Plex with its file, after a confirm; Save / playlists; **Settings → Plex** (address + token) on the web too. |
| Next episode | Near the end a "Next episode" button, **10 s countdown, then plays**. No Skip intro: Plex has no Plex Pass here, so no intro markers (measured: `Marker` empty on every episode tried). |
| Quality menu | **Original** (default) + **1080p** + **720p**. The choice, audio track, subtitles and narration are remembered **per film on this device** (`localStorage`, the app's `FilmChoice` rule). |
| Search | The site search shows **movies and shows in a row above the YouTube results**, like the app. |
| Narrow screens | **Basic responsive**: shelves scroll sideways, the modal fills the screen. The desktop is the target; phones have the app. |

## What was measured (2026-12-15)

The library (from `/api/films` shelves): 10 movies, 2 shows.

- Video: 5 × HEVC 4K Dolby Vision/HDR10, 4 × H.264 1080p, 1 × H.264 720p.
- Audio tracks: EAC3 ×8, Opus ×9 (the household's own "Thuyết minh (TTS)"
  tracks), AC3 ×1, DTS-HD MA ×1.
- Subtitles: all SRT. No PGS / ASS in the library today, so no burn-in is
  needed yet; the gateway's existing subtitle pipeline (`ensureFilmSubtitles`)
  already serves them.
- Container: every file is MKV. No browser plays MKV directly.

Plex Media Server 1.43.2 on the Mac mini (Apple M4), **no Plex Pass**:
no hardware transcoding in Plex, no intro/credit markers. Whether Plex
tone-maps HDR→SDR without a Pass is **not verified**.

Plex's decision endpoint (`/video/:/transcode/universal/decision`,
`directStream=1`, `X-Plex-Client-Profile-Extra` varied), asked directly:

| file | client declared as | video | audio |
|---|---|---|---|
| 868, H.264 720p | `Chrome`, any profile | **copy** | aac transcode |
| 921, HEVC 4K DoVi | `Chrome` or `Safari`, any profile | h264 transcode | aac transcode |
| 921, HEVC 4K DoVi | `iOS` + `append-transcode-target-codec(...videoCodec=hevc&protocol=hls)` | **copy** | aac transcode |

So Plex *can* copy HEVC, but only when told it is talking to iOS, and it then
packs it in **MPEG-TS**. Chrome needs HEVC in **fMP4** for MSE; whether hls.js
(1.7.1, in `web/package.json`) transmuxes HEVC-in-TS for Chrome is unknown.
EAC3 was never copied even when declared.

The gateway already opens the film file itself (`handleFilmFile`:
`os.Open(part.File)`), already shells out to ffmpeg elsewhere, and the Mac's
ffmpeg has `h264_videotoolbox` / `hevc_videotoolbox` (hardware, free, unlike
Plex's) and a `tonemap` filter (no `zscale` / `libplacebo`).

## The open technical fork, decided by Unit 0 (not by asking)

Who makes the browser's HLS:

- **A. Plex's transcoder**, declared as iOS for HEVC copy. Seeking, session
  cleanup and segmenting are Plex's (already wired for the app's 1080/720).
  Risk: HEVC in TS on Chrome; CPU-only conversion for a browser without HEVC.
- **B. The gateway's own ffmpeg**: `-c:v copy` into fMP4 HLS when the browser
  decodes the codec, `h264_videotoolbox` at 1080/720 otherwise, audio to AAC
  (or kept as EAC3 for Safari). Costs: on-demand segments and seeking are ours
  to write (start a new ffmpeg at the sought segment), plus process cleanup.

**Unit 0 pass criteria**, measured, both candidates where they apply:

1. Movie 921 (4K HEVC DoVi, EAC3) plays in **Chrome on the Mac** with the video
   copied; first frame < 4 s; a seek to 01:30:00 shows a picture < 3 s.
2. The same in **Safari**; note whether Dolby Vision / HDR is shown.
3. With HEVC withheld (the Windows-without-HEVC case), 921 converts to
   1080p H.264 at **≥ 1.5× real time** on the M4, and its colours are not
   washed out (screenshot beside VLC's).
4. Movie 865 (DTS-HD MA) and 868 (AC3) have sound in Chrome.

Pick the candidate that passes; if A passes 1–4 it wins (less code). Record
the numbers in the server changelog.

### Unit 0 result (2026-12-15): A passes 1–4, B was not built

Measured with a throwaway proxy in front of Plex (decision + start.m3u8 as
`handleFilmTranscodeStart` asks them) and hls.js 1.7.1, in Google Chrome
(driven by Playwright, `channel: 'chrome'`, headed) and Safari 27.0.1 on
the Mac mini M4. Time to first frame is from page load to the first
`requestVideoFrameCallback`; a seek is from setting `currentTime` to the
first frame after `seeked`.

| | client declared | video / audio | first frame | seek |
|---|---|---|---|---|
| 1. 921 4K HEVC DoVi 8.1, EAC3, Chrome | `iOS` + HEVC target | **copy** (hvc1.2.4.H150.B0) / AAC | 1.16 s | to 01:30:00, 0.46 s |
| 2. 921, Safari, hls.js | same | same | 0.51 s | to 01:30:00, 0.72 s |
| 2. 921, Safari, native HLS | same | — | `MEDIA_ERR_DECODE` at 0.25 s | — |
| 3. 921, HEVC withheld (Chrome) | `Chrome`, 1080p | H.264 transcode / AAC | — | 0.96 s |
| 4. 865 1080p H.264, DTS-HD MA, Chrome | `iOS` | copy / AAC | 0.57 s | 1.30 s |
| 4. 868 720p H.264, AC3, Chrome | `iOS` | copy / AAC | 0.52 s | 0.43 s |

- **Criterion 3**: Plex converted 921 to 1080p H.264 at 5.3–6.5× real time
  (120 s of film in 22.6 s; Plex's own `speed` 5.7), without Plex Pass,
  in software. It does **not** tone-map: the H.264 is 8-bit and still
  tagged PQ / BT.2020. Chrome on the Mac reads the tags, so the picture
  matches the copied HEVC (same frame at 01:30:00: luma p50 21 and p98
  65 vs 64, mean chroma 16.2 vs 16.4). Chrome on Windows reading those
  tags is **not verified** (no Windows machine).
- **Criterion 4**: sound decoded in both (`webkitAudioDecodedByteCount`
  > 100 KB after 3 s). Plex's AAC is stereo, 48 kHz, ~140 kb/s.
- Plex's segments are 10 s when the video is copied, 1 s when converted.
  hls.js reports a non-fatal `bufferSeekOverHole` (0 → 0.267 s) at the
  start of a copied stream and plays on.
- **Safari must play a film through hls.js**, not natively: Apple's HLS
  takes HEVC only in fMP4, and Plex writes MPEG-TS. The web player
  prefers native HLS on Safari (`canPlayHLSNatively`), so the film
  player overrides that while `MediaSource` exists. Dolby Vision is not
  shown anywhere: the copy is labelled `hvc1`, the HDR10 base layer.
- **A session nobody reads is not throttled.** With a reader, Plex copies
  about 300 MB ahead (a minute of 4K) and then idles (`throttled: true`;
  +0.4 MB/s after). The Safari native attempt asked for the playlist,
  failed, and Plex copied 25% of the 23 GB file in seconds at 103×, into
  `~/Library/Caches/PlexMediaServer/Transcode` on the **internal disk**
  (26 GiB free). Stopping a session empties it. So the player stops its
  session on an error, on close and on leaving (Unit 3/5), and the
  gateway keeps one session per profile (`swapTranscode`, already).
- B (our own ffmpeg) was not built: A passed, and B's on-demand segments
  and seeking would be ours to write.

What Unit 3 takes from this: the start route gains `quality=original`,
declared to Plex as `iOS` with
`append-transcode-target-codec(type=videoProfile&context=streaming&videoCodec=hevc&protocol=hls)`,
`directStream=1`, when the browser says it decodes HEVC
(`MediaSource.isTypeSupported('video/mp4; codecs="hvc1.2.4.H150.B0"')`);
`Chrome` at 1080p otherwise. H.264 files are copied either way.

## Data shapes (web, `features/films/domain`)

Parsed at the API edge, never the gateway's JSON on a screen
(server charter, §5 Frontend conventions):

```ts
type FilmId = string & { readonly brand: 'FilmId' }   // "plex-<key>"
type FilmKind = 'movie' | 'show' | 'season' | 'episode'

interface FilmCard  { id; kind; title; year?; posterUrl; backdropUrl; progress?: Progress; watched: boolean }
interface FilmShelf { key; title; kind: 'continue' | 'library' | 'genre'; cards: FilmCard[]; hasMore: boolean }
interface FilmPage  { card: FilmCard; summary; tagline; genres; cast; ratings; media: MediaSummary;
                      seasons: Season[]; showId? }          // a movie has no seasons
interface Season    { id; index; title; episodes: Episode[]; watched }
interface Episode   { id; index; title; summary; thumbUrl; durationSeconds; progress?: Progress; watched }

// What the player asks for, and what the gateway answers with.
type Quality = 'original' | 1080 | 720
interface BrowserCodecs { video: ('hevc' | 'h264')[]; audio: ('eac3' | 'ac3' | 'opus' | 'aac')[] }  // from MediaSource.isTypeSupported
interface FilmChoice { quality: Quality; audioId: number; subtitle: string | null; narration: boolean }  // per film, per device
```

`BrowserCodecs` is probed once per page load; `FilmChoice` is read before the
first load and written whole on every change (the app's rule).

## Units, in order, each ending in a check

0. **Spike: who makes the HLS** (above). Throwaway code on a branch; the
   result decides Unit 3's server side.
1. **Sidebar + routes + API client.** One Films entry after Home, hidden
   unless `GET /api/films/plex` says connected; routes `/films`,
   `/films/shelf/:key` (a shelf whole, opened from its heading), `/films/:id`; typed client + mappers with tests copied from the running
   gateway. Check: route tests, mapper tests, the group absent with Plex off.
2. **Browse page.** Hero, shelves, hover-grown cards, See all grid,
   skeletons, empty and failed states, vi + en strings. Check: Playwright
   screenshots at 1440 and 390 wide; keyboard reachable.
3. **Playback route on the gateway** (from Unit 0's winner): a start URL that
   takes `quality`, `audio` and the browser's codecs; per-profile progress
   through the existing `/api/videos/{id}` progress calls. Check: Go tests +
   the Unit 0 measurements repeated through the real route.
4. **Title modal.** Route-backed modal over the browse page; Play / Resume,
   Mark watched, Save, Delete (confirm), seasons + episodes with progress.
   Check: Back closes it, a pasted `/films/:id` opens it over Films.
5. **Player.** Full window; controls hide; seek bar; audio / subtitles /
   narration / quality in one menu; resume from this profile's position;
   progress written as it plays; keyboard (space, ←/→ 10 s, f, m);
   `FilmChoice` remembered. Check: Playwright on Chrome + manual Safari;
   two profiles resume at their own seconds (the parked per-profile report).
6. **Next episode** countdown and the episode panel. Check: an episode's
   last minute counts down and opens the next with its own progress.
7. **Search row + Settings → Plex.** Check: a film title found from the
   top bar; Plex set, cleared, and the sidebar group following it after a
   reload.
8. **Release**: server changelog entry, charter §5 Frontend + §7 Scope
   updated, version bump, built web served by the gateway, asked before merge.

## Out of scope for this round

Firefox; trailers; Skip intro / credits (no Plex Pass); PGS/ASS burn-in (none
in the library); casting a film from the web (films never go to a speaker, app
charter §5); downloading.

## Open items carried in

- The **per-profile progress report** for films (phone app, parked
  2026-12-15): server and DB measured per-profile and correct, not
  reproduced. Unit 5's two-profile check covers the web side; ask the
  household which device showed it.
- A probe wrote progress 500 s for `u_thnghim` on `plex-1032` during that
  diagnosis.
