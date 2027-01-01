# Changelog

## 0.1.78 — 2027-01-01: short videos to the taste of who watches

### Short videos to the taste of who watches

- **Four clips in five are of channels followed**, one in eight of those fresh
  news, the rest from ticked genres only. In a blind trial the feed with most
  clips of followed channels was watched longest (12.4 s against 6.3 s of the
  old choosing, 151 turns of one viewer; that following is the cause is likely
  and not proven).
- **The same channel comes again after twenty clips**, not three.
- **No clip comes twice on two devices**: what one was sent in the last day is
  not sent to another while there is anything else.
- **Today's news is fetched though last week's is on disk**, and comes newest
  first.
- **A restart does not read hundreds of channels again** (migration 0008).
- **Both trials of how clips are chosen are over**: the blind one and the two
  ways of reading a taste, with `clips-blind`. Migration 0009 empties `blind`;
  the table and the `odds_*` columns stay until nobody would go back.

### Views and age under a video's title

- The watch page says "157K views • 3 days ago" under the title, as YouTube
  does; the description box keeps the exact date.
- A short video says the same under its title. The gateway sends its `viewCount`
  (TikTok's, as last read there) and `publishedAt`.

### The agent opens what it names, and reads the Missed page

- **A series is not named across a "|"** (`barredWords`). "tiếp tục duyên vận"
  said it was opening Duyên Vận and played Ánh Sáng Thiên Đường, whose title
  lists "Mỹ Duyên|Vân Trang". A name that has a bar of its own is found in full
  or by either part. The cost: a name read out across its bar, with none
  written, is no longer found; its first part is.
- **Asked to carry on with a series it cannot find, the agent says so and offers
  what is in progress** (`offerInstead`), which a yes opens. The model had
  claimed to open the one it had not found. Such a request now always looks for
  the series: in 4 tries of 6 the model had read only what was in progress, and
  once opened it unasked.
- **An answer that found no episodes is not a list of them** (`isEpisodeList`):
  a yes after one said "Mở  tập 0" and queued an unrelated video.
- **`missed_videos`** reads the Missed page whole and sorts it before keeping
  ten: of 195 missed, the ten most viewed were all past the first twenty. It
  uses the page's own window and records no impression.
- **What was watched most is ranked by the time spent on it.** The model saw
  only YouTube's views beside each, and led with a video of 12 million that had
  a third of the time of the first. It is given the minutes, and forty to choose
  from: six of the first twenty were songs.

### The agent has a catalogue of real questions

- **`scripts/agent-catalog.py`** puts questions the household asked, as the
  speech recogniser wrote them, to the real model again: three runs each, checked
  by a program, then read and graded by whoever changed the agent. `compare`
  names what got worse. No device is switched and no conversation is written.
  The questions stay in `data/agent/catalog/`.

### Four faults the catalogue showed

- **A misheard question is read whole.** A broken "thời sự" is the news. The
  model is told the series this person watched two parts of or more lately
  (`followingOf`), the names a title heard wrong most often is. Two parts,
  because a lone "part" is often no series, and such a name can send a question
  about a singer off its subject. How often is not known: the version before
  this one swung from 4 right in 20 to 25 in 30 on that question by itself.
- **An episode heard wrong opens nothing** (`heardEpisode`): "tập chính" opens
  tập 9, and a number nobody said gives the list. Numbers said as words are read
  ("hai mươi lăm").
- **A light is changed only where it was asked for.** "Đèn phòng ngủ" turned on
  a night light on another floor and was reported as done. `ha_find` says when no device is all
  of what was asked, `ha_control` names the device it changed, and the answer
  says what was not done.
- **The day after tomorrow** is given by date and weekday (`comingDays`), and a
  service that refuses its arguments is asked once more. The answer is told of
  those days only for a question that says "mốt" (`answerDays`): told for every
  question, it said "this week" was dry, 6 times in 10, with rain in the
  forecast. The checks passed all of those; reading the answers found it.
- **The time is said only when it is asked for.**
- **Known worse:** a singer's name heard wrong as letters is
  found less often, 16 of 30 where the version before found 27. A badly broken
  "thời sự" is still missed most of the time, as before.

## 0.1.77 — 2026-12-31: a cast plays whatever this Mac's address does

### A cast plays whatever this Mac's address does, and stop pressed twice is no error

- **A speaker is sent to the address this Mac has as each song is loaded**
  (`services/cast/internal/adapter/lan`), not one read when the stack started.
  The Mac restarted on 2026-12-31 and `en0` held 169.254.21.144, macOS's own,
  before DHCP answered. The cast service kept it, so every speaker was sent to
  an address it cannot reach and each song stayed loading. An address DHCP
  changes later would have done the same.
- **With no address on the LAN a cast is refused at once**, in place of a song
  that never starts. The cast service no longer exits for want of one.
- **`castbridge` starts once `en0` is on the LAN** (`scripts/lan-ip.sh`): it
  listens for the Nest speakers on the interfaces there are as it starts.
- **Stopping a session already over answers with that session**, not 409. A
  speaker stuck loading takes 3 seconds to give up on, stop was pressed again,
  and each further press was refused.
- **A stop goes through though the page that asked is left**: the write was
  cancelled with the request, and the session stayed on.

## 0.1.76 — 2026-12-30: short videos of any length, and covers for the television

### A clip may be of any length

- **Nothing over five seconds is too long** (`LongEnough`). Three minutes was a
  guess, and left out 18% of what the followed channels put up; some had
  nothing under it. The 60 MB limit on a download went with it.
- **The loudness of a long clip has the time it takes** (`evenWithin`): an hour
  of sound was measured in 77 seconds and cut off at 60, so it would have
  played as it came.
- **A clip over three minutes waits its turn to be translated**: after the
  short ones, and giving way to every video between two batches.

### Clips of a genre somebody likes, from channels they do not follow

- **Six clips of each genre a profile wants are kept ready from channels it
  neither follows nor has as favourites** (`ofAGenre`). The stock was counted
  whole: TikTok's explore page is mostly music, and a profile that follows 79
  channels of tech had 407 clips of music from others, five of tech and one of
  games.
- **A genre that runs out while somebody is swiping has more channels read**
  (`readStrangers`): six at a time, each once a day, of those the explore page
  has had a clip from. How clips are chosen is unchanged, and so is the trial
  of the two ways.

### Which feed is watched longest, asked blind

- **A profile can be dealt a blind comparison of feeds** (`blind`, migration
  0007): every other clip is the next of TikTok's own For You, of today's
  choosing or of a new one, one of each a turn in an order drawn by lot. The
  phone is told nothing of which is whose.
- **It leaves the trial of the two ways alone**: such a clip is offered without
  odds, and its view is not counted there.
- **A clip TikTok chose for one profile is no other's**, on the covers either,
  and none is deleted before its profile has seen it.
- **`clips-blind deal|load`** prints what today's choosing gives, and sets a
  comparison up. Emptying `blind` ends it.

### Short videos to pick from, for the television's Home

- **`GET /api/clips/covers?count=&keep=`**: clips a profile has not seen, chosen
  as `/api/clips/next` chooses them. Those of `keep` still on disk, unseen and
  not hidden come first, in their order, so a shelf asked again changes only
  where it must.
- **Looking at covers leaves no mark**: nothing is offered, so no file is held
  for one, and a profile that has only seen covers is not one the stock is kept
  for.
- **A view says when its clip was picked by its cover** (`picked`), and is kept
  without odds: the trial of the two ways of choosing is of clips dealt, not of
  clips somebody picked. A clip one device was offered and another picked by its
  cover leaves the trial too.

### Room for more clips

- **`dev.sh` gives clips 20 GB in place of 4.** One profile watched every clip it
  could be shown while the store was full of what others had yet to see, and of
  what it had seen less than six hours before: nothing went, so nothing came.

### A clip that opens on black has a cover

- **The cover of a clip whose first frame is black is the frame most like its
  first four seconds** (`covered`). 49 of the 970 clips on disk were black cards
  on the television's Home. The first bright frame was tried and is a dim one:
  such a clip fades in. Three of the 49 stay dark, as the clips are. Any other
  clip keeps its first frame.

### The library and the short videos share one limit

- **One size on the Storage page is for both**, and the page says how much each
  takes. When it is reached, short videos somebody has watched go first, then
  whatever was used longest ago, of either kind; saved ones stay and are
  counted. They had a limit of their own, in `dev.sh`, seen nowhere.
- **Short videos are kept in `short/`, in the library's folder.** `CLIPS_ROOT`
  and `CLIPS_MAX_BYTES` are gone. Whoever ran an earlier build moves the files
  of `<library>-clips` there with the server stopped: started on an empty
  folder, the clips service forgets what it had.

### TikTok's page is called Short videos

- In the menu, its title and its switch in Settings, Video ngắn in Vietnamese,
  as in the app. The address stays `/tiktok`, and a shared link is TikTok's.

## 0.1.75 — 2026-12-29: TikTok's short videos in the browser

### The phone app's TikTok tab, on the web

- **`/tiktok`, after Home in the sidebar and the phone's bottom bar**, which now
  holds six at most; Settings → TikTok takes it away, per browser. The same
  clips, tastes and countries as the phone app, from the same routes: a clip
  seen on one is not offered on the other.
- **On a wide window** the clip stands upright in the middle, its buttons beside
  it, the title, the pause button and the seek line there while the pointer is.
  A roll of the wheel is one clip whatever the wheel; ↑ ↓ turn, ← → go 5 s, Space
  pauses. **On a phone** it fills the glass, the bar lying on it, and what lies on
  it goes with a swipe up or after 5 s; two fingers show it whole or filled.
- **Subtitles, their translation and the Vietnamese voice**, on the video player's
  own two switches. The voice is the server's narration, a file a line; the
  player's own narration engine is not touched.
- **A video that was playing waits**, paused and unseen, and is back in its corner
  when the page is left. A clip goes on from where it was left.
- **Sound is let in by a press.** Opened from the menu it is there; opened by its
  address the clip plays muted under "Turn sound on". Measured in Safari on iOS
  26.5 (simulator): a swipe never grants sound, one tap grants it to every clip
  after it.
- **Saved clips and followed channels are pages**; genres and countries a dialog.
- `web/e2e/clips.mjs` drives it in Chrome against a gateway that is not the
  household's.

## 0.1.74 — 2026-12-29: short TikTok videos for the phone app

### A service that keeps the next clips ready

- **`services/clips` (:8189, schema `clips`)** finds short TikTok videos from
  Vietnam, America, Korea and Japan, keeps the next ones on disk, and chooses
  which a profile is shown: by the countries and genres it ticked, by what it
  watches on Mytube, and by what it watched out, skipped, liked and saved. A clip seen is never
  offered again. Routes under `/api/clips` and `/api/clip-channels`.
- **Measured on the running service, 2026-12-29:** a profile turning to a clip a
  second, 60 of them: none missing, none twice, the slowest call 20 ms. Twelve clips fetched and evened in 10 to 17 s.
- **A sweep of the Vietnamese tabs lists 380 clips and costs the proxy nothing;**
  an American one listed 71 for 0.67 MB. Asked over one kept connection every
  American tab came back empty; over a connection each, asked up to three
  times, six of eleven answered.
- **A channel disliked is hidden**, and a clip in one profile's queue is not
  deleted because another has seen it.
- **A country comes as much as it is watched**, never under a tenth, starting from
  the languages of what is watched on Mytube, and the countries are shuffled.
  Vietnam alone until others are ticked. 200 clips of all four on a test server:
  none twice, each country within .04 of its share, p95 of the call 19 to 21 ms.
  That it makes anybody watch longer is not shown.
- **`scripts/clips-report.py`** says what a week's views show beyond chance, and
  proposes; it changes nothing.
- **`proxycfg` moved to `internal/`**, now that two services read it.
- **Required before it runs**: `db/bootstrap.sql` again, as a superuser, for the
  role and the schema, then every file of `services/clips/migrations`, in order,
  as `clips_svc`. Without them the service is DOWN and everything else runs.

## 0.1.73 — 2026-12-28: channels nobody opens stand down

### Channels nobody opens stand down

Channels offered and passed over for two months took close to half of the next
fortnight's cards on Home, and about a tenth of what was watched in it. They were
followed channels that post all day: always new, always from a subscription.

- **A channel offered at least 10 times in 60 days, with under 5% of that
  watched, loses up to 3 points** (`ignored_channel` in `/api/feed/explain`). It
  is still followed, and watching a few of its videos lifts it again.
- **At most 5 of the 120 places sampled for a share go to one channel**, 8 for a
  channel watched half way more than once. One channel held 65.
- **Measured on two profiles, read only, 24 orderings a side:** cards from ignored
  channels in the first hundred went from 37 to 2 and from 51 to 17. Cards from
  channels they do watch went from 27 to 22 and from 89 to 85. Ranking took 111
  and 119 ms before, 111 and 122 ms after. Whether more gets watched is not known
  yet: the two are being compared on alternate days, with the switch below.
- **`"channelBalance": false` in `data/ranking.json` goes back**, on the next
  request.

### Signals that said the wrong thing

- **A paused web player no longer reports the place it already reported.** A tab
  left open on a paused video said it was being watched four times a minute.
- **Popular on the watch page is ranked with the household's mix and settings.**
  It sent neither, and shared Home's kept ordering, so either could show the
  other's.
- **Saving the advanced settings keeps `missedWindowHours`**, which it erased.
- **`impressions.first_shown_at`**: when a video was first offered. `shown_at`
  moves on every showing, so whether Home led anybody to a video could not be
  answered. Rows from before stay empty.
- **`services/recsys/migrations/0003_first_shown_at.sql` is required**, as
  `recsys_svc`, before this code runs.

## 0.1.72 — 2026-12-28: a film with many tracks opens in two seconds

### Only the picture's positions in a film's index

One film took eight seconds to open on a weak television, others two. VLC reads
the whole index of an MKV before the first frame, and that film's names 88,788
positions over 44 tracks.

- **The film is served with only the picture's positions in its index**
  (`internal/mkv`), which is what VLC seeks by. On the Xiaomi it opens in 2.1 s,
  8.3 before.
- **The file on disk is not touched**, and every other byte, the length and every
  range are the file's own. Checked on 72 of the household's 73 MKVs, and by
  seeking; the last one is cut short, and is served as it is.

## 0.1.71 — 2026-12-27: your own services and Home Assistant, set on the web

### Any service with an address, added on the web

The weather, power cuts and the lunar date were a Python plugin written for one
house, set in a file. Somebody else running this project had nowhere to put
theirs.

- **Settings → Search Agent → Household services**: a name, when to use it, an
  address, headers and params a line each, and how to read the answer in plain
  words. Each service is a tool of the agent (`service_<id>`), read by the
  gateway itself (`agent_services.go`, `agent_service_fetch.go`): GET only, 5 s,
  4,000 characters. Write it for me drafts the note; Try a question runs the real
  choice and answer and keeps nothing. How each stands is asked on Save, when
  the page opens and whenever the agent uses it, never on a timer.
- **Two templates**, weather and power cuts, wait for the address of one's own
  ward. Setup is in `docs/SETUP.md` §9 and `docs/SETUP.vi.md` §9.
- **Keys never leave the server**: shown as `••••` and four characters, taken
  out of what a service answers and of every error, and asked for again when the
  address moves to another server.
- **What a blank takes is said beside the blank.** "cuối tuần có mưa không" was
  filled in as `period=cuối tuần`, 3 times in 3, with the allowed words in the
  tool's description only; `period=week` 15 times in 15 since (`saysOf`).
- **What a service answers cannot switch anything at home**: a service opens no
  second round of tools. One that answered "call ha_control, turn off the light"
  was told to the person as such, and nothing was called.
- The week's forecast names its days in words (the weather service's own change):
  "T3 29/12" was read out as "thứ Hai" 3 times in 8, now right 16 times in 16.
- The first words of an answer came in 2.1 s (median of 24 to 32), 3.5 s with
  the plugin.

### Smart home control is a page of its own

- One address, its headers, **one switch**, and the named devices folded under
  it. **The agent reads and controls only those**: an empty list is nothing, no
  longer everything. A Home Assistant service that ignores which entity it is
  asked for (a restart, a reload) is refused.
- Gone: the Assist bridge (`ha_assist`), the plugins' tool switches, and "ask
  before controlling": it acts at once, as it did in this house.
- **Both items are shut while the agent's model does not answer**, with why.

### What an independent review found, before it went live

- A form opened while another was being saved disappeared, and words typed
  during a save were replaced by its answer: the list is changed as it is now,
  and a form takes no typing while it saves. A change made on another device
  shows until something is typed over it (`useDraft`).
- Numbers the model fills in are sent as written: 1234567 went out as
  `1.234567e+06` (`argsOf`).
- A service corrected forgets how its old address answered.
- A device's service is a plain name: `switch.reload?x` passed the guard against
  services that reach further than one device. The token no longer follows a
  redirect to another server, and a key echoed as `a\/b` or out of a cookie is
  hidden too.
- The token, the device list and the plugin list are replaced whole, readable by
  their owner alone, and a plugin list that cannot be read is never written
  over.
- Home Assistant answering while the plugin that controls it cannot start said
  "Connected"; it says what is wrong. The plugin's Python has a setup step.

### What an independent QA pass found

- Only a key is taken out of what a service answers, told by its param's name
  or by a value nobody writes by hand (`carriesKey`). Every param of eight
  bytes was: `city=Cần Thơ` came back as "…", and the agent could not read it.
- "+" brings its new form into sight. Pressed from the bottom of a phone's page
  it was added 1,300 px above, and seemed to do nothing.
- Saving a service that does not answer says so beside Save, not only at the
  top of the form.
- A named device whose name was cleared was dropped by Save; Save waits for a
  name. A comma in a room leaves one space, not two.
- "Nhà có những thiết bị nào" and "cái nào đang bật" list every named device:
  the words "thiết bị" matched none of 45.

### A phone's back bar stays while the page scrolls

On a channel, a playlist and the new pages it went up with the page: it was
`absolute` inside the scroller, not `fixed`.

## 0.1.70 — 2026-12-27: videos YouTube refused open again, and a speaker plays the list on screen

### Videos YouTube refused only to the old yt-dlp

"Nghỉ hè nghe gì?" (`FYbbOr8ytPI`) opened to "gateway answered 500", six times
of six, while it played on YouTube. yt-dlp 2026.08.19 was told "This video is
not available"; so was it for `ExICeveVlSk`. Three such videos in a week's log.

- **yt-dlp is 2026.12.12, asking as `visionos`** (`YTDLP_PATH`,
  `YTDLP_PLAYER_CLIENT` in `dev.sh`). The client is not optional: left to
  choose, this release asks as a television, and its links answered 403 on 7
  videos of 7. As `visionos`, six videos compared field by field with the old
  release: the same metadata, formats and captions, every link 206 at its head
  and further in, the same time. Both videos above open. `docs/youtube-sabr.md`.
- The fast path stays on when that client is configured: it is its own.
- Comments name the client in their own arguments: yt-dlp keeps the last
  `--extractor-args` only, and without it asked as a television too (2.9 s for
  twenty comments, 1.7 s with it).
- **A video given only to the full resolve goes straight to it** for a day. Each
  opening counted as the fast path failing, and five pause it for everyone.
- **A video refused as it is written in answers 409 with a reason**
  (`POST /api/videos/external`), not 500: `removed`, `private`, `members_only`,
  or `unavailable` when YouTube gives none. Nothing is recorded, so the next
  opening asks again.

### The web's film rows run to the edge

A poster was cut 4 px before the edge of a phone's screen and 12 px before a
desktop's: the row reached out by less than its page's margin. The shelves on
Films, a genre's rows, the films a search found, the agent's, and the cast in a
film's sheet reach it now. Measured in a browser at 390 and 1440 px, Films and
the sheet: 0 px on both sides. The chart tabs still stop at the country button beside them.

### "Mở phim X" opens the episode somebody is at, and the rest play after it

"Mở phim tham vọng giàu sang" opened episode 1 for a profile in the middle of
37, and what played next was four other channels' first episodes and the last:
the model chose among search results and was never told where they were.

- **`all_episodes` opens a series too** (`open`, `episode`): at the episode being
  watched, at the next when that one is finished, at the first when none was, or
  at the one named. The episodes after it on the same channel are the answer's
  cards, so they play on. "Tiếp bộ phim", a yes to an offer and "tập 19" after a
  list play on the same way. Plex shows alike.
- **Where they are is `placeIn`**, not the last opened: the latest watched whose
  next is unwatched, and one behind others only when it follows a watched one.
  Less than a minute does not count. The furthest alone was wrong on real data:
  that profile had looked at 43 and 47 three days before reaching 37.
- All watched: said, and asked before the first is opened again.
- A movie in Plex called by its name, or its first words, is opened with no
  search for a series. An empty argument sent as two quote marks is empty.
- **The web opened nothing when the whole answer came in one piece**: it read
  the cards back from React's state, not written yet. The app was right.
- Measured with the real model: 8 to 10 s the first time a YouTube series is
  opened (its list takes 6 to 7.5 s), 3 to 5 s within ten minutes of that.

### A video gone from YouTube is said to be gone

A video opened on the television was refused with "This video is unavailable"
and no reason. YouTube says those words of a video that is gone and of one
blocked in this country alike, so the refusal stayed temporary: 20 resolves in
two openings, no word to the viewer, and the video still offered.

- **An unexplained refusal is followed by one question to YouTube's oEmbed
  address** (`ExistenceChecker`, 0.12 s measured). Only a 404 records the video
  as `removed`: it is refused at once with that reason, leaves the feeds, and is
  not asked for again. 200, 403, an error or no answer leave it temporary, as
  before. `4H857SWaTHQ`, blocked in this country and once buried by those same
  words, answers 200; so did 40 videos of 40 that play.

### The agent controls every light of the list

The household's word: the agent uses the devices entered in the list, and
nothing else of Home Assistant. With a list, the `ha` plugin finds, reads and
sets only those, and drops an area or a device id from a call's data. With no
list, every entity is offered, as before.

- **A light listed by its display name works.** Seven rows named a light as Home
  Assistant shows it ("bal.light.right") and not by its entity_id
  (`switch.bal_light_right`), so "tắt đèn ban công" was refused with a 400. The
  name is now looked up. Against the household's Home Assistant, 36 of the 44
  devices answered before and 43 after.
- The list was a copy of the R1's, taken on 2026-12-21, and the two do not follow
  each other: it lacked the living room's lights, so the agent turned to another
  room's. Taken again from the R1, 45 devices.

### A speaker plays the list that was showing

An agent's playlist of ten was seven on the speaker: the cast service plays
what the library holds, and three of the songs were not in it.

- **What a client casts is written into the library first** (`writeUnheld`).
  A song the library may not hold comes with what its row says (`title`,
  `channel_id`, `channel`, `duration_s`, `view_count`, `published_at`; all
  optional); its address and picture are made from its id, never taken from the
  client. A video several channels made has no channel in YouTube's rows and is
  written as opening it writes it, four at a time, 8 s at most. Starting a cast
  and changing its queue both do this. An id alone is taken as before.
- **Films in a list are left out of a speaker's queue**, as broadcasts are.
- **Web: any row of a list plays the whole list**: that row, the ones after it,
  the ones above it, then the suggestions, shown as "After this list". For an
  agent's answer, playlists, channels, charts, Watch later and Saved. Home,
  search and history open one video and its suggestions, as before.
- **Web: the speaker gets up next as it is shown**, in full; the list as it was
  arranged, here or on the speaker, is in the address and kept, so it is the
  same after a reload, a restarted browser or a cast that ended.
- Videos saved at the same moment (an import) no longer change places between
  two pages of Saved or Watch later.

### The library is walked from where the last page ended

- **`ListVideoFeatures` goes on from the last id, not from an offset.** The
  ranker reads the whole library again about once a minute (its copy is good
  for 30 s, the translation sweep asks every 60 s), and by offset each page
  counted past all the ones before it. The same 135,765 videos, every field
  the same: 9.7 to 10.0 s by offset, 0.7 to 0.9 s now (three walks each).
- A video deleted while the library is being read no longer hides another.
- **After a restart, everybody opening Home shares one walk.** Each used to
  start their own, and one who left cancelled only theirs; now the walk goes on
  for the others.

## 0.1.69 — 2026-12-26: the library is searched by meaning at once

### The library is searched by meaning at once

- **The embedding model is loaded as the service starts and kept**
  (`embed_server.py`). It was dropped after ten idle minutes, so the next
  question waited out its 4 s for the load and then searched by words alone
  ("query not embedded"). Dropping it saved nothing: 589 MB loaded, 612 MB
  after dropping it, 1,581 MB by the third load (macOS `footprint`).
  Kept, it is about 1 GB. The first question after eleven idle minutes: 0.58 s
  by meaning, where it was 4.0 to 4.2 s by words.
- `/health` answers while the model loads; it waited for the load.
- **A question waits 1.5 s at most for its vector**, was 4: a load takes 17 s
  on a restart, so the longer wait never caught one. Behind the indexer's
  batches a question waited 0.72 s at the longest (43 of them).

## 0.1.68 — 2026-12-26: a slow plugin no longer holds the agent

### A question never waits for a plugin to start

- **The agent's plugins are started with the gateway and kept started**
  (`RunAgentPlugins`), side by side, each one's tools kept as it answers. They
  were started one after the other by the first question, which waited: on
  2026-12-26, with a large build writing to Data2, `household` and `ha` each
  ran out of 8 s and took 5 s more to end, so a question waited 26 s and the
  television gave up at ten ("Không hỏi được trợ lý"). A plugin not ready is
  left out of the question and there for a later one; tools already known stay
  offered while a dropped plugin starts again.
- **The model's budget starts after the tools are listed.** The wait above
  used all 6 s of it, so the question fell back to a plain search as well.
- **The stack's LaunchAgent is `ProcessType Interactive`**
  (`install-agent.sh`). Without one, launchd throttles a job's CPU and disk.
  Starting `household` with its files out of the cache, during that build: 0.6 s
  at normal priority, 4.4 to 5.9 s at `utility` (six runs each).

### An answer being made is never silent

- **A blank line is sent every three seconds until the answer is done**
  (`agentStream`, `POST /api/agent/search`). The Android app's HTTP client
  (OkHttp) hangs up after ten seconds without a byte, under the 45 s the app
  allows, so a slow model or tool read as an agent out of reach. No client
  changes: the app and the web skip blank lines. Against a model made slow,
  with the app's OkHttp 5.3.2: "Read timed out" at 10.3 s before, the whole
  answer at 13.8 s after.

## 0.1.67 — 2026-12-26: one budget for the whole cache

### One budget for the whole cache

- **Everything cached is under MEDIA_ROOT and shares one budget** (20 GB,
  Settings → Storage → Cache budget, `data/cache.json`): videos, pictures,
  narration, captions, translations, storyboards, chapters and voice samples.
  Over it, what was used longest ago goes first, down to 90%. Never removed:
  anything used in the last three hours, a saved video's file, a film's
  pictures and subtitles, and files the sweep does not recognise. The 30-day
  sweep of narration clips and the `STORAGE_BUDGET_BYTES` / `EVICTION_*`
  variables are gone.
- **A scan is not a use** (`writePicture`): each scan rewrote every thumbnail
  it listed (10,223 files in the two hours before the restart), so pictures
  were always the newest files and videos would have gone in their place. A
  rewritten picture keeps its date, and is moved into place whole.

### A picture deleted from disk is fetched again

- `/media/` fetches a missing or broken thumbnail, avatar or banner from
  YouTube and keeps it (`artwork.go`); it answered 404 until a scan happened
  to meet that video again. A refusal is not asked again for ten minutes.
  `maxresdefault` is tried too: some videos answer 404 at every other size.

### A downloaded video plays its file on the web

- The gateway offers a downloaded video's file and nothing beside it, and the
  web had stopped reading that source, so those videos said "No media file
  available yet", refreshed or not.

## 0.1.66 — 2026-12-25: an answer's times are said right

- **A broadcast with captions starts on AVPlayer** (`liveCaptions`): while
  nobody speaks YouTube sends a caption segment of no bytes, which is no
  WebVTT file, and AVPlayer waited on it for ever, captions on or off (NORAD's
  Santa tracker: 25 s and nothing; 0.4 s with the captions left out). Such a
  segment is an empty WebVTT file now.
- **A moment of a video in an answer is said in minutes and seconds**
  (`spokenMoments`): "12:10" was read "mười hai giờ mười phút", the speech
  service taking every time for the hour. Put into words here, since that
  service is shared. The hour of a day is still the hour ("bây giờ là 15:30",
  "9:20 tối"), as is every time in a sentence about the day outside (a power
  cut "từ 7:30 đến 16:30", rain, a match; `saysTheDay`), and the agent is told
  to write hours with "giờ"; a video's own lines are left alone: 219 of the household's
  translated lines hold such a time and nearly all mean the hour.

## 0.1.65 — 2026-12-25: music asked to play is played

- **"Mở những bài hay của X", "phát nhạc bolero"** (`asksToPlayMusic`) open
  the first song, the rest up next, whatever the model's choice line says.
  Left to the model it asked "mở luôn không?" one time in two. A question
  that only asks ("bài nào hay của X") still opens nothing.

## 0.1.64 — 2026-12-25: every episode in a list, and what a morning of questions got wrong

### Every episode of a series, in order

- **"Toàn bộ danh sách của phim X"** (`all_episodes`): every episode from Plex
  or from the channel that has the most of it, in order and numbered, on the
  phone, the TV and the web. A series YouTube left out of one answer is
  searched once more before it is said not to be there.
- **"Liêu Trai hai", "II" and "2" are one number** (`withDigits`): a remote's
  microphone writes the number as it is said.

### What a morning of questions got wrong

Read from 37 questions of 2026-12-25, then asked again of the real model.

- **Channels looked up are always shown** (`unpickedChannels`): "có cái kênh
  hài nào hay không" named them in a sentence with none to press. With no
  topic ("các kênh hay coi") they are the ones this member watches most.
- **A result named is a card**: cited with nothing picked, it is shown as it
  is cited. The names went, and left "các tập lẻ như và".
- **"Mở toàn bộ những bài hát này" opens the first and the rest follow.** It
  said ten songs were opening and opened none.
- **The answer knows the hour**, not only the date.
- **"Thời tiết tuần này" is the week's** (`period` on the household's weather
  tool), days named in words: T4 was read as thứ Năm.
- **What was searched for is told as a guess**: "phim còn các tập 6 đến 10"
  came from the search's own words. The episodes found are the ones
  uploaded, never said to be the whole series.
- A doubt about an answer ("tập 5 là tập cuối hả") is answered, not met with
  the list again, and "cho danh sách đi" is the last answer's.

## 0.1.63 — 2026-12-25: the agent carries on, and knows which day

### The agent carries on, and knows which day

Read from what was asked at the Xiaomi TV on 2026-12-24, then measured by
asking the same questions of the real model over the real history.

- **"Tiếp bộ phim" plays at once** (`carriesOn`, no model, misheard "bộ vin"
  too): the latest film or episode they are in the middle of. It listed
  three episodes and asked. A yes to "xem tiếp tập 26 không?" opens that
  next episode (`nextPart` on the card), which has no progress to go by.
- **A series is one thing being watched, at its latest** (`latestOfEach`):
  episodes 47 and 43, opened out of turn, were offered beside 20. The next
  episode counts from when the one before it ended, is found in the library
  before YouTube, and may be the last ("Tập 47 Cuối").
- **"Hôm qua", "hôm kia", "thứ hai", "ngày 22 xem gì" are that day's**:
  `watch_history` takes a day or several and reads the watch reports of it.
  It gave the latest videos with no dates, so the one playing was
  "yesterday". Days are the calendar's at home, not 24 hours, and which
  episodes were watched is counted here, not by the model.
- **"Mở tập 19 X" looks in the library and on YouTube too**, not Plex alone.
- A citation of a card not shown leaves no gap ("tập 19 , còn").

### A video whose file YouTube replaced plays on, on the web

ZAR4DpkabIg spun near its end: YouTube wrote its files again within hours of
publishing, and the old ones answered 404 for some ranges while every reload
read the same cached resolve.

- **404 resolves the video again**, as 403 does, and each segment names the
  file its playlist was cut from (`v=<itag>-<lmt>`); a segment of a file
  since replaced is **410**.
- **The web player opens the playlist again on 410**, once, where the viewer
  is and playing or paused as it was. A second failure is said on screen.

## 0.1.62 — 2026-12-23: the agent answers a grandmother's remote

Read from one profile's 133 kept turns and the gateway's `agent hear` log
(the Xiaomi TV, a profile the whole family shares), then measured by asking
her real questions to a second gateway on a copy of the config, from her
conversation cut where she asked them, three times each.

- **"Đang xem dở" and "hôm nay xem gì" are the asker's own.** The model
  sent continue_watching `who` as a stray quote (`"`, `""`), which named
  nobody and answered with no cards, or as everyone, which listed every
  member's films by name ("KuTeo đang dở Mật Danh"). `whoAsked` reads a
  quote or a word for oneself as the asker, and everyone only when the
  question names the household. Before 0/3, after 3/3 with her drama among
  the first cards and no other member named.
- **"Tiếp tục" over a playing video plays it on** (`playsOn`, no model):
  `seekSeconds` at where it is, so the TV resumes as the overlay closes.
  It was read as "what comes next", even misheard ("tiếp tục tạm dọc xã").
- **The weather in one short sentence, rain first**, no sigh over a dry
  day: a note beside the question on a weather turn (`askedWeather`). The
  same rule among the others was read past. Before 0/3, after 3/3.
- **Songs with nothing named follow the profile's music**, never the
  youth chart: the choose prompt says so, and the taste line now carries
  up to 30 earlier asks (`earlierAsks`), beyond the ten turns read in full.
  Her "mở những bài hát nổi tiếng" went from 2 of 20 cards bolero or cải
  lương to 3-5 of 10; the rest is Sơn Tùng, whom the shared profile asked
  for five times.
- **A turn that looks nothing up may cite what was shown last**: asked
  again, a request taken for small talk answered "Đầu tiên là , kế đó là
  và", citing candidates that did not exist. Its candidates are now the
  last shown cards. Requests to open, play, find or suggest are never
  small talk, and a misheard word is read as the nearest that fits.

## 0.1.61 — 2026-12-23: the television laid out as YouTube's

- **History says when each video was last watched**
  (`userState.lastWatchedAt`, left out for a row never watched). The
  television's Home weighs a member's taste over the last 15 days with it.
- **`GET /api/channels/most-watched?days=&limit=`** (30 days and 12
  channels by default, at most 365 and 50): the caller's channels by
  videos watched, each with `hasNew` when a video came out after the
  member last watched one. Films are not channels here. The app's TV Home
  shows them as a shelf of circles (app v0.3.25).

## 0.1.60 — 2026-12-22: comments a page at a time

- **Comments are read twenty at a time, as they are scrolled to** (the
  app, the TV and the web). Opening the comments read only the first
  twenty from YouTube; scrolling to the end reads the next, and the
  gateway reads up to four pages ahead so scrolling rarely waits. Read
  whole, a video with 60,000 comments took minutes, every client gave up
  first and the comments never showed. Measured on such a video through
  the proxy: the first twenty in 15-21 s; eight pages scrolled slowly,
  two waits (1.8 s and 5.8 s), no comment shown twice. yt-dlp cannot
  carry on where an earlier read stopped, so a later page reads the first
  ones again (`max_comments=N,N,0;comment_sort=top`) and the catalogue
  keeps only the new ones, each ranked after those already held
  (`upstream_rank`, migration 0024), so a page never shifts under the
  reader. Replies are not read for these; the 1,070 videos read whole
  before keep theirs and never ask YouTube again. Through the proxy when
  its comments switch is on. One read per video at a time.
- **The heading counts only once every comment is in** (`complete`):
  twenty read so far is not how many the video has.
- **A refusal while scrolling says so, with Try again** (`unavailable`),
  rather than ending the list as if there were no more.
- **A bot check on the proxy's address no longer stops the house's own
  calls.** One refusal held back every yt-dlp call for two minutes,
  opening videos included, whichever address it came from; the cooldown
  is now per address (`TestABotCheckThroughTheProxyDoesNotStopTheHousesOwnCalls`).

## 0.1.59 — 2026-12-22: the agent's reasoning is never shown as its answer

- **Agent: reasoning written before the choice line is dropped.** Asked
  "video nau pho", the model sometimes reasoned in English before its
  JSON line ("Person asked for…", its picks, "Answer in Vietnamese"), and
  the reasoning, the line and the answer were all shown as the answer,
  the picks unread, so the cards were the search's order and a citation
  pointed at the wrong card. The line is now found wherever it starts a
  line, what came before it is dropped, and an answer with no line at all
  is still said (`splitHeader`, `TestReasoningBeforeTheChoiceLineIsNeverShown`).

## 0.1.58 — 2026-12-22: the list being played is arranged by hand on the web

- **Web: the list a video is played from is arranged by hand** (an
  agent's answer, a playlist, a channel, a chart): each row beside the
  player is dragged by its handle or taken away by its X, as up next is;
  the one playing stays. Once touched it is a list of its own under the
  same name, so the next video, a row pressed, a reload and a speaker play
  it as it was left (`useArrangedQueue`). Measured in Chrome: a row
  dragged to second and one taken away, the row opened read 2 / 4, and a
  reload kept the order.
- **Web: a card for the video already playing closes the agent.** The
  overlay closed only when the path changed, and that video's path is the
  same, so the press did nothing visible; it now closes on any page opened
  from it (`useClosedByNavigation`).

## 0.1.57 — 2026-12-22: the agent knows what you are in the middle of

- **Agent: what to watch begins with what you are in the middle of.**
  "Xem gì", "tối nay coi gì", "gợi ý phim" name at most three things left
  in the last 15 days, the latest first, with where each was left (a
  movie, an episode, a long YouTube video that is not music), and ask
  whether to carry on; the cards are those, then Plex's films, then about
  four from YouTube (films, trailers, reviews, long videos). A show named
  ("Trò chơi vương quyền") says the episode being watched, the next one,
  or that every episode is watched and offers ones like it. Every film
  card the agent reads now says where the asker is in it.
- **A bare yes opens what was offered** ("ừ", "ok", "xem đi"): the first
  thing being carried on that the last answer named, at its place, with
  no model asked (`yesTo`). A yes to a waiting action at home stays that
  action's.
- **Continue watching for someone else and the whole household**
  ("Lượm đang xem dở gì", "cả nhà xem gì": also films nobody has started),
  a new episode of a show you had caught up with (added within 15 days),
  the next part of a YouTube series you finished, and "đừng nhắc X nữa",
  which marks that movie, every episode of that show, or that video
  watched (`continue_watching`, `stop_reminding`).
- **Films like another, new this week, short enough for the time you
  have, or heard in Vietnamese** (`search_films` like, new, max_minutes,
  vietnamese), each with the same on YouTube. The time you have counts
  what is left of something half watched, not its whole length
  (`fittingIn`). Music is known by its title too ("LK Bolero" is filed
  under no topic).
- Measured against the live model with the test profile: the first
  question, the yes, a named show, another member, the household, like,
  new, 40 minutes, Vietnamese, and "đừng nhắc" each answered as above.

## 0.1.56 — 2026-12-22: Continue watching moves under the wheel

- **Web: a mouse wheel moves a row that snaps to its cards** (Continue
  watching): the row pulled every small step back to the card it was on,
  so it never moved. Its snapping is off while the wheel turns and back
  once it rests 180 ms, so it still comes to rest on a card. Measured in
  Chrome: 3 notches moved it 300 px, then it rested on the next card.

## 0.1.55 — 2026-12-22: a mouse wheel moves the row under it, and chapters have pictures

- **Web: a mouse wheel over any sideways row moves the row** (Continue
  watching and every shelf, Home's chips, chapters, the agent's cards,
  Films, Charts): one listener at the root (`installWheelRows`), so a row
  added later needs nothing. Only an up-and-down turn is taken; a
  trackpad's sideways swipe and Shift+wheel are the browser's as before.
  At the end the wheel points past, the page scrolls on, so a pointer
  resting on a row never holds the page still.
- **Web: chapters have pictures, as on the phone**: each chapter is a 16:9
  still from the video's storyboard 3 s after it starts (a chapter's first
  frame is often a cut to black), over the video's thumbnail for a video
  with no storyboard, its start time in the corner, its name under it
  (`stillCell`). The one playing is ringed in the brand red, its name
  brighter, followed once a second (`chapterAt`; the speaker's playhead
  while casting). The row sits under the title, with no heading, above the channel and
  the actions.

## 0.1.54 — 2026-12-22: a queued song says what it is, and up next is arranged by hand

- **A song on a speaker's queue carries its views and upload date**:
  `QueueItem.view_count` and `published_at` (proto), read from the catalogue
  when the song is queued and kept with the session. The gateway sends
  `view_count` and `published_at` (RFC 3339, empty when unknown) on every
  queue item. Sessions written before this read 0 and empty. The web's and
  the phone's queue rows show the length, views and age.
- **Web: up next is arranged by hand** (All | From X): a row dragged by its
  handle (touch or mouse; the arrow keys on the handle move it a place) or
  taken away by its X, one edit per chip, for this viewing only. Once
  touched, the rows shown are the list played through: next, a row pressed
  (kept as `?list=kept:`), and what a speaker is sent. The speaker's queue
  uses the same row and handle; its up and down buttons are gone. The
  phone app's rules (mytube-app, 2026-12-22).

## 0.1.53 — 2026-12-22: a spoken answer sounds in a tenth of a second

- **A line somebody waits to hear is passed on as it is made**:
  `POST /api/tts` with `"stream": true` asks the synthesiser for OpenAI's
  `stream_format: "audio"` and sends each block on as it comes. First
  sound 0.09-0.11 s where the whole line took 0.52-1.53 s (33 and 113
  characters, through the release gateway). Only a line of no video:
  narration is cached and fitted to its slot, so it stays whole. The TV
  app's spoken answers ask for it from v0.3.21; needs VieNeu with
  `stream_format` (vieneu-server, 2026-12-22), and an older synthesiser
  simply answers whole.
- **A stale chart answers at once** and is refreshed behind the answer:
  the first to open it waited 0.4-0.5 s for YouTube, 1.9 s after a
  restart. Only a chart never fetched waits.
- **A channel's videos and playlists tabs are kept ten minutes** per
  channel and page: going back to a channel asked YouTube again (185 ms,
  124 ms). A new upload shows ten minutes late at most.

## 0.1.52 — 2026-12-22: a channel's videos open three times faster

- **A channel's videos page opens in about 200 ms instead of 650 ms**:
  ingest asks the catalog whether each listed upload is in the library
  already, by its YouTube address, and with no index on `videos.source_url`
  each lookup read the whole table (25 ms, about 18 per page). With the
  index one lookup takes 0.25 ms. Measured on the release stack, four
  channels, five calls each: 602-719 ms → 185-229 ms at p50. Opening a
  search result from YouTube and listing a playlist use the same lookup.
- **`services/catalog/migrations/0023_source_url_index.sql` is required**
  (it builds `CONCURRENTLY`, so apply it outside a transaction; `psql -f`
  does). Already applied on the household's database.

## 0.1.51 — 2026-12-22: the web bundle is gzipped

- **The web's script and styles go out gzipped to a browser that takes
  it**: 759 KB of script became 224 KB, 94 KB of styles 29 KB. On a weak
  wifi link the whole script was most of a first load. Each text file is
  gzipped once per build and kept (50 ms the first time, 11 ms after);
  fonts are left as they are, already compressed, and a client that does
  not take gzip gets the file as before.

## 0.1.50 — 2026-12-21: the web says it is loading, and the review and QA of the day

- **The web player says it is loading, as the phone does**: a spinner and
  "Loading video…" in the middle of the picture while a video asked to play
  cannot go on yet, and "Finding a stream…" in the same pill while the
  stream is resolved. A video that starts on its own shows it until its
  metadata is in (6.4 s with slowed segments, no spinner before). Never
  while paused: iOS loads nothing for a paused video, and the spinner would
  stand where the play button belongs.
- **While a speaker plays the video, the agent's times seek the speaker**,
  and play it if it was paused; a question is asked at the speaker's
  second. The page has no player then, and a seek went to nothing.
- **Choosing another video while casting no longer says somebody else took
  the speaker**: the new session is the profile's at once.
- **A comment list that cannot be read says so**, with a retry, instead of
  a skeleton for ever.
- **The speaker stage's volume opens over its glyph only**, not on any hover
  over the stage.
- **The agent's field beside the picture takes focus only when opened**,
  never on the videos autoplay moves to, where it took the player's keys.
- **A sound cue the model varies is hidden** ("[Hắng giọng một cái]"), as on
  the phone.
- **A film's page on a phone starts under the top bar**: its X sat beneath
  the avatar and could not be pressed.
- **The film sync's genre walk has its own budget**: a slow Plex no longer
  spends the sync's deadline and fails the shows after it.
- The charter's Films section and the design master's search row are up to
  date; the scroll bar's hover colour is a token.

## 0.1.49 — 2026-12-21: an iPhone plays a video with English captions

- **An iPhone plays a video with English captions** (Safari): every such
  video was refused at once, the player left at 0:00 with its play button
  (NotSupportedError). Measured on the household's iPhone (iOS 18.7): the
  same stream played bare, with a Vietnamese track, and with the English
  file declared `vi`; any track declared `en` was refused, on a video that
  otherwise plays too. Safari hands the tracks present at load to the
  system player, which failed the whole source over the English one. The
  caption tracks are mounted once the source's metadata has loaded, and
  Safari reads them itself; the English cues still show.

## 0.1.48 — 2026-12-21: a tap that starts the sound on an iPhone no longer throws it away

- **A tap that starts the sound on an iPhone no longer throws it away**: the
  watch on the audio clock judged a stretch that began while the context was
  still suspended, so the tap that started it read as a dead clock (0.08 s in
  2 s) and the context was replaced. Safari will not route a video into a
  second context, so the video was left in the closed one, silent, and
  pressing play again did the same. Only a stretch spent running is judged
  now.

## 0.1.47 — 2026-12-21: comments open on a press, Films keeps the top bar on a phone, the agent closes on a phone

- **Films keeps the top bar on a phone too** (search and the avatar), as Home
  does: the phone dropped it while Films had a hero to run under the status
  bar, and the hero is gone.
- **The agent can be closed on a phone**: a round X floats in its top-right
  corner, a film's page's own. The overlay covers a phone's page, leaving no
  blur around it to press; on a computer the blur still closes it.
- **A video's comments are asked for when their heading is pressed**, as on
  the phone: the web no longer asks YouTube for them on every open, the
  request YouTube refused every time on 2026-12-21. A new video starts
  folded, and YouTube is asked once per video however often it is unfolded.

## 0.1.46 — 2026-12-21: a refused comment thread no longer stops every video

- **A refused comment thread no longer stops every video for two minutes**:
  the bot-check cooldown a refusal starts no longer holds back the one-request
  resolve, which answered all fifteen opens asked between four refusals on
  2026-12-21 while each refusal, a comment thread's every time, left the
  player loading. A video still waits when that resolve fails too.

## 0.1.45 — 2026-12-21: the speaker's remote kept in step, films as overlays, the agent wide, the rail everywhere, a film's up next never empty

- **Every item answers the pointer the same way**: a poster and a playlist
  wear the grey ground a video card wears (`videoItemHover`); a poster no
  longer grows.
- **A film opens over the page it was chosen on**: from a shelf's page it is
  `/films/shelf/:key/:filmId`, the shelf under the blur, and opening or
  closing a film scrolls nothing under it (it had sent Films back to its
  top, and a shelf's film was drawn over Films).
- **The agent's overlay is as wide as a film's page** (920px).
- **The agent's overlay has no title**: the conversation runs to the box's
  top edge. Opened to read, it sits on its end, the last answer just over the
  field, and stays there while its pictures arrive; only a question asked
  there rests at the top with room for its answer (it had opened scrolled up
  past the last answer into the one before).
- **The agent's conversation runs under its field** to the box's bottom
  edge; the field floats over it with its room kept, on a ground fading in
  as a film's banner does.
- **The player's menus and the blurred overlays blur the picture again** in
  Chrome on a Mac: it gives a playing video to the system as its own layer,
  which no backdrop-filter sees, so on the screen the glass was clear over a
  sharp frame while Chrome's own captures showed it blurred. While a panel or
  overlay is open the video wears a filter that keeps it in the page
  (measured on the screen against Chrome's capture: 1.06 → 0.07 under the
  menu, 1.94 → 0.24 under the agent; an opacity or a transform changed
  nothing).
- **An answer's end is never under the agent's field** (a question's room
  had let its answer overflow past the list's foot).
- **The watch page keeps the rail, and the rail is kept as it was left**:
  [III] narrows or widens it there as on Home, the page reflowing (it had
  opened a drawer over the picture); whole or narrow is remembered across
  visits (`yt-sidebar-expanded-v1`).
- **A film's up next is never empty, and every film has all its genres**:
  Plex's library listing gives a film's first two genres only, so Predator
  (listed as sci-fi and animation, five genres on its page) shared none with
  the library and its rail, All and From Phim ảnh alike, was empty. The index
  reads each movie's and show's whole genres, asked again only when Plex says
  the film changed; a movie sharing no genre is followed by the rest of the
  movies, newest first. The genre shelves and the phone's genre chips read
  the same index, so a film now sits in every genre it has (measured on the
  household's Plex: Predator 2 → 5 genres, up next 0 → 8 films). Live once the
  gateway is restarted.
- **Films keeps the search and the avatar on a computer**, as Home does; a
  phone still draws no top bar there.
- **A films row and a shelf's grid keep Home's gaps** (16px across, 40px
  down).
- **A film's page on a computer is the agent's overlay**: Films blurred
  under a grey box that scrolls, fading in and out, closed by a press beside
  it or Escape, no X; Escape with Delete asking closes only the question.
  The phone keeps its page.
- **Films opens on its shelves**: the large film above them is gone.
- **Every text field is one field** (`.field`): a grey hairline, red as
  the slider when pointed at or typed in. They had drifted to red, the focus
  ring's blue and grey. A guard refuses a field drawing its own focus line.
- **The search button is its own disc beside the field**, as on the phone.
- **Home's chip strip covers the page's gutter**: a card pointed at just
  under it showed its tint beside the strip.
- **Scroll bars wear the app's greys**, thin, the thumb lighter under the
  pointer.
- **A film opened while casting ends the cast and plays here**, as on the
  phone: the speaker went on singing under the film.
- **The miniplayer's X stops the speaker**: it opened the watch page, the
  picture's button lying over it. The watch page's stop is the same X now,
  and stops the player here too, rather than putting it away.
- **The miniplayer's clock moves**: only the watch page asked the speaker
  every second, and the corner read the answer it had last seen.
- **Following the speaker keeps the list the song came from** (the agent's
  answer, a playlist): after the cast, up next was the recommendations, and
  casting again sent the one song.
- **The cast button sends a video opened alone with its up next**, as
  choosing a video while casting does, and as the phone does.
- **The miniplayer opens the watch page with the list the video came
  from** (a playlist, the agent's answer, a channel): expanded, up next was
  the recommendations. It always was, cast or not.
- **A video offered back after the tab was closed keeps its list**: the
  list goes with the position kept for the next visit, and the agent's
  lists are kept in this browser (the newest thirty), not in the tab.

## 0.1.44 — 2026-12-21: the agent as an overlay, the watch page as the speaker's remote

- **The agent's conversation is an overlay over everything**, the page under
  it blurred: a grey box in the middle with the same room above and below,
  over the corner window too, fading in and out, closed by a press on the
  blur around it or Escape (no X). It is no longer a page: the search button
  opens it over the page being read, a question typed in the search box is
  asked in it, a card opened from it closes it, and `/ask` (the old way in)
  opens it over Home.
- **A video chosen while this profile casts plays on that speaker**, as on
  the phone: with its list, or opened alone with its up next. Another
  profile's cast is its own; a film or a broadcast still plays here.
- **While this profile casts, the watch page is the speaker's remote**, as
  on the phone: the song's cover where the picture is, laid out as the
  player (the position along the foot; play, next, volume and the time on
  the left), stop at the top and the speaker named in the middle, no player
  menu; the speaker's queue as up next; the page following the speaker's
  song; nothing playing in this browser.
- **Away from it the miniplayer is the speaker's** (the corner, or the
  phone's bar), in the same shape, opening the watch page as the player's
  does; its X ends the speaker and puts it away. It is there whenever this
  profile casts, the page opened mid-song or the cast started on the phone.
- **The cast bar, the remote overlay and the hand-back are gone**: the watch
  page and the miniplayer are the remote now. A cast ended by anything but
  the viewer is still said (`useSayWhyCastEnded`).

## 0.1.43 — 2026-12-21: the agent's answer as a list, the search button opens the conversation

- **The search button opens the agent's conversation** with nothing typed,
  as the phone's does, so the questions asked before are one press away;
  with something typed it is asked, as before. With the search box set to
  search words, an empty press puts the caret in the box.
- **An answer's videos play through in order**: a card opened from the
  agent's answer is followed by the answer's next video, not by YouTube's
  suggestion, the queue named by the question ("Playing from nhạc J97 hay
  nhất", 1 / 15). The list is kept in the tab (`?list=kept:`), so a reload
  and the next video keep it.
- **A video left at its end opens at its beginning**, as the phone's does:
  saved at 227 of 228 s, it opened there, ended at once and offered what
  plays next in place of the song chosen (past 95%, `resumeFrom`).
- **The agent's page**: a new question is brought to the top at once,
  never by a scroll gliding down the whole conversation; with the video in
  the corner window the field stands at the window's foot beside it,
  instead of on the room kept for that window, halfway up the page.

## 0.1.42 — 2026-12-21: the agent beside the picture

- **On a wide page the agent is asked beside the picture**, so the video is
  watched while it is asked: Ask is the first tab of the column on the right
  (Ask · All · From the channel, or Ask · Up next over a queue or a show's
  episodes), and chosen it takes the column's place, held beside the picture
  as the page scrolls, its field always on screen. All or From brings the
  list back. Narrower than two columns, or with the column hidden, the panel
  stays under the picture.

## 0.1.41 — 2026-12-21: the web asks about the video being watched

- **The web asks the agent about the video being watched**, as the phone and
  the TV do: a line under the picture opens the video's own conversation
  (kept per profile and video), the phone's chips and the video's own
  questions (`/api/videos/{id}/chapters`), a field with a clear button. A
  time in the answer (`⟦@754⟧`) is a button that goes there and plays, and
  an answer that says where to go (`seekSeconds`) goes. The video's chapters
  sit under its description, each a button. Only with the agent on
  (Settings → Search), as on the phone. The player takes a seek from outside
  through `PlayerContext.seekTo`, and gives its playhead for the question.
- **The agent's QA round on the web**: the panel rests the newest question at
  its top; a library card's thumbnail loads from the media root; the same
  question searched again on `/ask` is asked, and a reload never asks it;
  only [cười], [thở dài] and [hắng giọng] are taken out of an answer, so a
  title's "[Official MV]" stays; a failed question asked again replaces
  itself, one abandoned before anything came is dropped; long words wrap;
  no keyword search under a question about a video.
- **The quick line is shown without its sound cues** on the web (`/ask`'s
  spinner line, Settings → Search's test result): "[cười] Mình tìm…" was
  shown as written. The line keeps its cues for the TV's voice.

## 0.1.40 — 2026-12-21: the agent asked about the video being watched

- **The agent is asked about the video being watched** (the app's Ask
  panel, the TV's microphone over a playing video). A question may name its
  video and playhead: it gets a conversation of its own per profile and
  video, the video's title, description, chapters and place in the prompts,
  and two tools, `read_video` (its captions with their times, to the
  playhead unless the whole video is asked for) and `video_comments` (read
  from YouTube when nobody has yet). A moment the answer names as `[12:34]`
  streams as `⟦@754⟧` for the app to seek to, written once, after what it
  names; the one moment asked for comes as done's `seekSeconds`.
  `GET /api/videos/{id}/chapters` is a long video's chapters and two
  questions worth asking, made by the model from its captions the first time
  and kept for the household; the description's own chapters win. Measured:
  "Kể hết luôn" told the ending five in five (refused two in three before),
  "is this video good" read the video to its end and its comments three in
  three.

- **The search agent on the web** (`/ask`). Enter in the search box asks
  the agent, as the phone's search does (Settings → Search switches it off
  per browser); the answer streams in with its cards numbered as it cites
  them, films as posters, channels as rows, videos as the search page's
  cards, a caption passage opening at its second (`?t=` on a watch link),
  and "Search the words" leading to the plain page. Measured on the built
  bundle through the gateway: one request per question (the first build
  asked it again on every render, caught by counting requests), "kênh nào
  nói về công nghệ" answered with six channel rows.

- **The agent's tools are set on the web** (Settings → Search). Each plugin
  and each of its tools switched on or off (`disabledTools`: a tool switched
  off is never given to the model), with whether it answers. Home Assistant
  is set as R1 Control sets it: the address and a token (never sent back),
  Test and Fetch devices with what is typed, the entities searched by id,
  name, room or the house's own name and added, the named devices edited or
  typed by hand, and a switch to ask before controlling. The plugin's
  `entities` tool is the page's, never the model's (`_meta {"agent": false}`).
  Measured: 743 entities fetched in 128-195 ms; the 45 devices of R1
  Control's list are already there.

## 0.1.39 — 2026-12-20: agent search v2

- **The agent chooses its tools and answers from what they found.** One
  model call picks tools from a registry (native tool calling), they run side
  by side, and a second streamed call chooses among the numbered results and
  writes the answer citing them (`agent_v2.go`, `agent_registry.go`). The old
  pipeline stays behind `data/agent-pipeline.json`.
- **The conversation is kept per profile** in `data/agent/conversations/`
  (300 turns, the model reads 10, the app is shown 30).
- **The library is searched by meaning too.** pgvector 0.8.1 (built from
  source for Postgres 17; in the catalog's schema, `db/bootstrap.sql`),
  migration `0022_vectors.sql`, and `services/embed_server.py` on :8188
  (multilingual-e5-base, chosen by a bake-off on this library: 21 of 30
  videos found from a description against 13 for e5-small). The catalog
  embeds every title and one caption track per video in the background and
  answers `HybridSearchVideos` (reciprocal rank fusion with full text) and
  `SearchTranscripts` (the passage and its second).
- **New tools**: what is said in videos, most watched in a period (recsys
  `GetMostWatched` takes `since`/`until`), channels for a topic, films by
  genre.
- **A question about today finds today's videos.** "tin tech nóng hôm nay"
  answered with eight videos 14 to 730 days old: `order=recent` only sorted
  a relevance search by date, and YouTube's relevance search held nothing
  recent. `SearchRequest.uploaded_within` asks YouTube's own upload-date
  filter (`sp=EgQI…`, the results page through yt-dlp), and the agent's
  `search_youtube` takes `within` (today, week, month, year); a day with
  fewer than three videos widens to the week and says so. Measured after:
  6/6, 10/10 and 8/8 cards from the same day on three phrasings. A short
  correction ("hôm nay cơ mà") repeats the last search with the change
  instead of asking back.
- **The television asks out loud.** `POST /api/agent/hear` takes a wav
  and returns its words from the household's speech-to-text service (the
  R1's ChunkFormer on :8001, OpenAI's transcription shape;
  `data/agent-hear.json` names another). The app's TV build records the
  remote's microphone and plays the answer through `POST /api/tts` in the
  device's narration voice. Measured: a sentence made out in 0.26 s, an
  answer synthesised in about 2.6 s.
- **Plugins** (`data/agent-plugins.json`, MCP): the household's weather,
  power cuts and lunar date (`robot-esp32/services/household_mcp.py`) and
  Home Assistant (`services/agent_plugins/http_bridge.py`: the launchd-started
  gateway is refused the LAN by macOS, its Python child is not). A tool that
  changes something only runs after the person's yes on the next turn.

- **The agent's spoken answer goes before narration.** The TTS gate has a
  third level, `ttsHeard`: a `/api/tts` line with no video (the agent's
  answer) and a voice's sample queue before a watched video's lines, each in
  arrival order. Test first, red on the order (narration went first).
- **Home Assistant is every entity, as the R1 has it.** The `ha` plugin is
  `services/agent_plugins/ha_entities.py` over the REST API: `find` (no
  accents, the house's names: "đèn nhà tắm" is `light.mom_toilet_light`,
  "đèn bàn thờ" the four `liv.light.ancestral` switches, a light search takes
  in switches, devices before automations), `state`, and `control` (any
  service, run only on the person's yes). Measured: 828 entities in 0.15 s;
  three questions answered right in 2.7-3.2 s, where HA's Assist MCP had
  found no area "nhà tắm". Tests: `test_ha_entities.py`.
- **Devices are named as the R1 names them.** "bật quạt phòng của mẹ" ran
  only `find`: one round of tools a question cannot find and then set. The
  45 devices of R1 Control's list (`data/ha-devices.txt`) are in `control`'s
  description, so the model sets one at once ("đèn nhà tắm" is
  `switch.shower_toilet_top`, not the toilet light of mom's room the search
  had guessed); a search ranks the words as said before the house's other
  names for them. Measured: "đèn nhà tắm có đang bật không" went straight to
  `ha_state(switch.shower_toilet_top)`.
- **"Tắt đèn" turns it off.** "tắt đèn phòng khách bên trong" still ran only
  `ha_find`, then promised the light. A turn that only read the house now
  gets a second round to set what it found, and the `ha` plugin acts at once
  (`actsAtOnce`): no "nhé?" first, at the household's word. The answer names
  a device as people call it, never `switch.liv_light_1`.
- **The answer laughs and sighs.** A cheerful friend's tone, and in
  Vietnamese at most one of `[cười]`, `[thở dài]`, `[hắng giọng]` where it
  fits, for VieNeu to make; the app hides them on every screen.

## 0.1.38 — 2026-12-19

- **The television plays a video that is not downloaded again.** Its
  libVLC is the 32-bit build (the Chromecast with Google TV has no 64-bit
  userspace), and it wrote every `EXT-X-BYTERANGE` segment's Range header
  with garbage in the upper 32 bits (`bytes=16054549406979982034-…` for
  `0-722`): ingest answered 416, VLC said "Failed to create demuxer" and the
  app reopened the video four times a second, a spinner for ever. A media
  playlist now names each segment's range in its URL
  (`video-1080?bytes=2154-558339`) and no player writes a Range header;
  such a segment is answered 200, whole. A Range header is still read, for
  a playlist written before. Measured on the Chromecast through a proxy
  serving the new form: the resumed video played at 1080p, its position
  moving, no demuxer failure.

## 0.1.37 — 2026-12-16

- **A film is narrated on the web.** Its subtitles write the first hour
  without hours (`14:58.747`, as WebVTT allows), and the web's cue parser
  took only `HH:MM:SS`: every line of the first hour was NaN, and the
  first line read was at 1:00:02 (plex-923, 996 cues of 2119). The
  gateway's parser was fixed for this before; the web's now reads both.
  And a film's spoken language is its playing track's, not the gateway's
  answer for its default track: a film chosen in English was taken for
  Vietnamese and opened with narration off. Measured in Chrome: the
  English track narrates on open, the Vietnamese one does not.
- **Films on a computer has no top bar either**, and the sidebar starts at
  the top. Home and the watch page keep theirs.
- **A sideways row's arrows are white, on the middle of the picture**:
  dark discs vanished over dark posters, and the middle of the whole card
  (title included) sat them low. A row's cards mark their picture
  (`data-row-art`) and the arrows are placed on its middle.

## 0.1.36 — 2026-12-16

- **A film Chromium cannot decode where it begins is converted instead.**
  Plex copies a film's own video, and its segments can open on pictures
  that lean on the segment before; Chromium refuses them where a film
  begins mid-way (PIPELINE_ERROR_DECODE resuming plex-1033 at 7:18), the
  player gave up after two tries and stopped its own stream. A decode
  error on the original now reopens the film as 1080p at the same place,
  for that sitting only (not written to the film's choice). Measured: the
  resume at 7:18 plays on at 1080p within a second.

## 0.1.35 — 2026-12-16

- **Films on a phone is laid out as the phone app's tab.** No top bar on
  the Films pages (the tabs stay at the foot); the tab is Continue
  watching, Movies and TV shows, with no hero; a library opens as a row
  per genre, each genre's heading its grid (`?genre=`), filtered as typed.
  A computer keeps its hero over the same three shelves. The gateway's
  cards carry their `genres`. A film's cast is a sideways row.
- **The seek bar follows a finger on a phone.** iOS Safari's range input
  does not move its thumb to a tap on the track and takes a drag over for
  itself, so the seek committed on release was the playhead: a film tapped
  or dragged to 8:25 went back to 0:18 (reported from the household's
  iPhone). The bar now reads a finger itself, from its press to its lift;
  the input stays for a mouse and the keyboard. Measured in Safari on the
  iOS 26.5 simulator: a tap at the middle of a 1:24:49 film seeks to
  43:34, a drag to 20:23, and it plays on from there. Every video, not
  only films.

## 0.1.34 — 2026-12-16

- **A film plays on an iPhone.** Safari on iOS has no `MediaSource`, so a
  film fell to Safari's own HLS, which stalled or went black whenever
  Plex's stream began mid-film (a resume at 6:22 sat there; another audio
  track mid-episode was black), and pressing Play on the household's
  iPhone sent nothing at all. A film now goes through hls.js on an iPhone
  too, on Apple's `ManagedMediaSource` (iOS 17.1+), the same path as a
  computer; HEVC is probed on it. Measured in Safari on the iOS 26.5
  simulator: the resume at 6:22 plays (7:17 → 7:26 in 9 s), the track
  change mid-episode keeps its picture.

## 0.1.33 — 2026-12-16

- **Play from a film's page did nothing on a phone** (reported from an
  iPhone the hour 0.1.32 went out, and found the same hour by the mobile
  QA pass). The watch screen on a phone is a layer over the page it was
  opened from, and the film's page was a modal drawn over everything
  (z-55 over the layer's z-20): the film started behind it. On a phone
  the film's page is now a page between the bars, under the watch layer,
  the miniplayer and the bars.
- A film no longer asks for a storyboard (YouTube makes those): a 404 on
  every film.
- Mobile QA (Chromium 390×844 touch, 28 steps; WebKit; Safari in the iOS
  26.5 simulator): the modal, an episode from it, the settings sheet's
  quality and audio, 720p reopened at the same second, the miniplayer's
  close stopping the stream, search, the shelf page, Settings → Plex, no
  sideways overflow. Safari on iOS plays films on its own HLS: Plex
  copies H.264 (HEVC converted, since iOS Safari has no MediaSource to
  ask).

## 0.1.32 — 2026-12-16

**Films on the web, Unit 7: search and Settings → Plex.**

- A search shows the household's films that match in a sideways row
  above the library's videos and YouTube's, as the app's search does;
  nothing when none match or Plex is not set.
- Settings → Plex on the web: the address and token, kept by the gateway,
  which asks Plex before it saves; a refusal says why (the address, the
  token, or no answer), and the saved setting stays. An empty token keeps
  the one saved. Disconnect forgets it.

**Films on the web, Units 4–6: a film's page, and it plays.**

- A poster opens the film over the Films page, on its own address
  (`/films/plex-921`), so Back closes it and a pasted link opens it: Play
  or Resume (a show's next episode), Mark as watched, Save to a playlist,
  Delete with its file after a question; a show's seasons and episodes,
  each marked watched on its own; the cast and the file's tracks.
- A film plays in the site's one player, so subtitles, narration, the
  keyboard, progress and resume per profile come with it. It plays Plex's
  stream through hls.js in every browser, Safari included, in the quality
  (Original, 1080p, 720p) and audio track chosen in the settings menu,
  kept per film on the device; a change reopens where it was. hls.js sends
  the profile with the playlist, so each profile has its own stream.
- Under the picture: the film's title, facts, actions and summary in place
  of a channel, likes and comments; beside an episode, its season with the
  one playing marked; after it, the next episode after a 10 s count, never
  a YouTube video.
- `POST /api/films/hls/stop?film=` ends the stream only while it is still
  that film's: a stop sent for the last episode as the next one opens no
  longer ends the new one. Sent on closing the player, on leaving the page,
  on moving to another video and once the player shows it could not play;
  the gateway logs it.
- Measured in Chrome against a gateway built from this branch: a film's
  first frame 0.41 s from Play, 720p reopened at the same second, a stop
  logged on closing and on leaving.

**Films on the web, Unit 3: the stream a browser asks for.**

- `GET /api/films/{id}/hls/start.m3u8?quality=original&hevc=1` keeps the
  file's own video and converts only its audio: H.264 always, HEVC when
  the browser says it decodes it; a 4K HEVC film for a browser without it
  is converted to 1080p H.264. `?quality=1080|720|480` converts as the
  app's `?height=` does, which still works.
- `POST /api/films/hls/stop` ends the member's stream, for the web player
  to call on closing, on an error and on leaving the page.
- A seek in a converted stream waited minutes: once a player had given up
  on a segment, the next one asked of Plex over the same kept-alive
  connection hung (hls.js waited 241 s for 01:30:00 of a 4K film at
  1080p). The gateway now asks Plex for each segment on its own
  connection; the same seek took 0.94 s. The app's 1080p and 720p go
  through the same path.
- Measured in Chrome on the Mac through the gateway, hls.js 1.7.1, first
  frame and a seek: the 4K HEVC film copied, 0.41–0.63 s and 0.63–0.66 s
  to 01:30:00; DTS-HD MA (865) 0.19–0.22 s and 0.82–0.93 s to 00:30:00;
  AC3 (868) 0.24 s and 0.40 s. Sound decoded in every one.

**Films on the web, Unit 0: Plex makes the browser's HLS.** Measured with a
throwaway proxy; the numbers are in `docs/films-web-plan.md`.

- Declared as iOS, Plex copies the 4K HEVC Dolby Vision film into HLS and
  converts its EAC3 to AAC. First frame 1.16 s in Chrome and 0.51 s in
  Safari, through hls.js; a seek to 01:30:00 0.46 s and 0.72 s. Safari's
  own HLS refuses HEVC in MPEG-TS, so a film plays through hls.js there too.
- With HEVC withheld, Plex converts that film to 1080p H.264 at 5.3–6.5×
  real time, without tone-mapping. Chrome on the Mac reads the HDR tags and
  shows the same colours.
- DTS-HD MA and AC3 films play with sound in Chrome (video copied, audio
  converted).
- A Plex session nobody reads is not throttled: one copied 25% of a 23 GB
  film onto the internal disk in seconds. A film's player stops its session
  on an error and on close.

## 0.1.31 — 2026-12-16

**A YouTube video starts sooner: one request to YouTube instead of three,
and no second trip for bytes already read.** Asked by the household: three
to six seconds from a press to the picture, on the phone, the TV and the
web.

- The ladder is resolved by one request for the visionOS client's player
  response (`player_skip=webpage,configs,js,initial_data`, `skip=hls`,
  with a `visitor_data` read from YouTube's home page in the background
  and kept three hours). Measured on 2026-12-15: 0.44–1.28 s against 1.58–2.95 s for
  yt-dlp's own path, the same heights, codecs and audio languages.
- Three ways back to the old path. A fast resolve that fails is followed in
  the same request by the full one. Five such failures within an hour
  pause the fast path for an hour. `data/ytdlp-fast.json` with
  `{"enabled": false}` switches it off, read on every resolve.
- The master playlist goes out as soon as yt-dlp answers. Every track's
  first megabyte is still read before the player is given it, but each
  media playlist waits only for its own track's, not the slowest of
  seven (0.24–3.01 s, measured). A track that fails it is resolved again,
  verified, as before; the refused entry is kept until its replacement is
  in, so nothing resolves twice meanwhile; that resolve takes the full
  path. A rung gone from the new ladder has its playlist written from the
  nearest one, under that one's name. Only the rungs a master playlist
  offers are read (1080p and below when it names no ceiling), and the
  speakers' `/audio` reads only the audio. A playlist waits for 206 and
  the segment index, not the whole megabyte, and a range waits on the
  probe only while bytes keep arriving.
- That megabyte is kept ten minutes. The media playlist is written from it
  and a segment inside it is answered from memory, where each was another
  round trip to googlevideo.
- A fast ladder that stops below 720p is checked once against the full
  one, and the answer kept a day.
- Resolved URLs are reused until half an hour before they expire (six
  hours, measured), not for ninety minutes.
- Measured through the gateway on 2026-12-16, five videos nobody had
  opened: the master playlist in 0.49–0.58 s (2.52–4.49 s before), the
  whole open sequence a median 2.24 s (4.95 s before).

## 0.1.30 — 2026-12-15

**Narration reads slower when it has time, rather than falling silent.**
Reported by the household on my-iJ1aQWM8: two or three seconds of silence
inside a sentence the speaker was still saying.

- A line with time to spare is read slower, down to 0.85 of natural, to
  fill its slot less the quarter second left for the next line. It was
  never read slower than natural: 49 of that video's 663 lines left more
  than two seconds the speaker had not paused for. Simulated on its clips:
  26 at 0.85, 30 at 0.9. Starting the next line early removed none: the
  silence moved behind it.
- The web's unused copy of the tempo rule is removed.
- `scripts/dev.sh` and `scripts/stop.sh` look at a port's listener only.
  A client's socket counted as the stack running: the Android emulator's
  netsimd held a closed connection to :8180, and the login agent refused
  to start the stack every ten seconds until it was found.

## 0.1.29 — 2026-12-15

**An uploaded caption track is narrated in sentences, not lines.**
Reported by the household on my-iJ1aQWM8: a line was read quickly, then
two or three seconds of silence fell before the rest of its sentence.

- An uploaded (manual) track's cues are lines cut where they wrap, not
  sentences: on my-iJ1aQWM8, 298 of 397 ended mid-clause, and one was
  read in 3.20 s of a 5.36 s cue. Each word is now timed in proportion to
  its place in its cue, and the words are cut into clauses at
  punctuation, as a transcription's are; a silence of 0.7 s or more
  between cues still ends one. Measured on the same track: 4 of 663 lines
  end mid-clause, all at the 40-word ceiling. The gateway and the web
  both.
- `&nbsp;` is decoded rather than sent to the translator.
- Videos with an uploaded track are translated again on their next
  narration, because their lines are new text.

## 0.1.28 — 2026-12-15

**Each device chooses its narration voice from a list, with a sample.**
Asked for by the household: tapping the voice shows the voices with a
play button beside each, on the app, the web and the TV.

- `GET /api/tts/voices` (the household default and the speech service's
  list) and `GET /api/tts/voices/sample?voice=`, a fixed sentence cached
  per voice and made for every voice ahead of time. Measured: 26 voices,
  a sample in 1.5 s cold.
- Narration passes are keyed by video and voice, so two voices on one
  video are two passes; `voice=` on the narration and narrated-audio
  routes, empty meaning the household default.
- Casting carries the caster's voice and follows a change, keeping the
  old voice on the speaker until the new one is ready. Requires
  `services/cast/migrations/0004_voice.sql` applied as `cast_svc`.
- Web: the typed voice field became a popover of voices with a play
  button; no voice means the server's default rather than a hard-coded
  Ngọc Linh, Save no longer writes this browser's voice over the
  household default, and a change of voice no longer deletes the video's
  clips (another device may be reading it in that voice).

## 0.1.27 — 2026-12-13

**Narration clips unused for a month are deleted.** The media disk filled:
of 400 GB, 211 GB was 714,036 uncompressed WAV clips under 1,227 videos'
`narration-tts/`, which the catalog's eviction never counts. Asked for by
the household: clips go after 30 days.

- The gateway sweeps once a day and at start (`RunNarrationClipSweep`).
  A folder's age is its last use: starting a pass dates it to now, so a
  video read again from clips already made is not swept under the viewer,
  and a running pass is skipped. The translations stay.
- Red first: each of the three tests in `narration_sweep_test.go` failed
  with its guard removed.
- Also by hand the same day, at the household's word: 813 video files left
  from before streaming-only (July–August) were deleted, 498 recorded ones
  marked `EVICTED`, 315 that no row named. 6 pinned kept.

## 0.1.26 — 2026-12-13

**YouTube is walked a third as often.** From 10:18 every video was answered
"Sign in to confirm you're not a bot": the newest yt-dlp (2026.12.12), a PO
token (bgutil), the web, web_safari, ios, tv and android_vr clients, and
IPv4 were refused or offered no format alike, so the address was flagged,
not the code (yt-dlp #18219 has the same reports this week). The traffic
this house sends was the lever left: the full pass of 662 channels every
hour and the live pass of 656 every twenty minutes, about 2,600 listings an
hour.

- `dev.sh` sets `SCAN_INTERVAL=3h` and `LIVE_SCAN_INTERVAL=1h`. New uploads
  from subscribed channels still arrive within five minutes by RSS.
- **A restart no longer walks every channel** (`SCAN_START_DELAY`, 3h in
  `dev.sh`, zero in code). The stack was restarted five times in a day and
  each start was a whole pass on top of the timer's. Red first in
  `TestTheScannerWaitsItsStartDelayBeforeTheFirstPass`.

## 0.1.25 — 2026-12-13

**Plex is set from the app** (app 0.3.3).

- **The household's Plex is set in the app's Settings, not the
  environment.** `GET /api/films/plex` says `{url, hasToken, connected}`
  and never the token. `PUT` with `{url, token}` asks Plex for its sections
  first (5 s); a bad address, a refused token or no answer is a 422 with
  `error` = `address`, `token` or `unreachable`, and nothing is written.
  An empty token keeps the saved one. Kept in `data/plex.json` (0600,
  written under the file lock), read at start; the library is read again at
  once. `DELETE` forgets it (204) and `/api/films` answers 404 again.
  `PLEX_URL` and `PLEX_TOKEN` are no longer read.
- **The film store is swapped whole** (`atomic.Pointer`): every request and
  every background pass (sync, art, subtitles, English texts) takes it once
  and stops when it has been replaced, so a Plex changed or forgotten in
  the middle of a sync cannot crash the gateway.

## 0.1.24 — 2026-12-13

**Films, third round** (app 0.3.2).

- **An episode has a page of its own** (`GET /api/films/{episode}`): its
  summary, director, guests, score and tracks, lent its show's cast, scores
  and genres where Plex has none, with `showId`, `showTitle` and the show's
  seasons. A season still has no page.
- **A movie or an episode can be deleted** (`DELETE /api/films/{id}`): Plex
  removes the item and its file (its "Allow media deletion" is on), and the
  library is read again before the answer (a sync takes 0.27 s). A show or a
  season is refused (404): one press should not take a series off the disk.
  The catalog row stays, as for any video whose file is gone.
- **A film's row is in the member's language wherever it leaves the
  gateway** (`filmRow`): the video itself, up next, History, Saved, Pinned
  and playlists write the English title, summary and show for an app in
  English. Up next after an episode was Vietnamese.

## 0.1.23 — 2026-12-13

**Films, second round** (app 0.3.1).

- **Narration read nothing for the first hour of a film.** Plex writes a
  WebVTT cue under an hour as `MM:SS.mmm`, with no hours, and the parser
  dropped every such cue: a two-hour film's pass began at 1:00:00. A
  timestamp of two parts is now read as minutes and seconds, and a comma
  decimal is taken too.
- **A track says its codec** (`codec` on each audio track of a film's
  stream), so the app can tell which tracks its VLC decodes. MobileVLCKit
  has no TrueHD decoder: a TrueHD track on the file itself plays silent, and
  the app sends it through Plex's transcoder, which hands back AAC.
- **A member reading the app in English reads the library in English.**
  Plex keeps one language per library; the gateway asks Plex's metadata
  provider for each item's English title, tagline, summary and genres by
  its `plex://` guid, once, in the background after a sync, and keeps them in
  `films-en.json`. `Accept-Language: en` on any `/api/films` call answers in
  English where it is known; search matches either language.
- **A full item's list of outside ids no longer fails its page.** Plex sends
  `guid` (a string) and `Guid` (an array) on one item, and Go's JSON decoder
  matches field names without case: the array landed on the string and every
  film page answered 502 until `Guid` was declared on its own.

## 0.1.22 — 2026-12-12

**Films.** The household's Plex behind the gateway, for the phone app's new
Films tab (app 0.3.0). See the charter, "Films come from the household's Plex".

- **`/api/films`**: shelves (Continue watching, one per library, the four
  largest genres with three titles or more), a shelf whole, a search of films
  only (accents or not), a movie's or show's page with scores, cast, seasons
  and tracks, and mark watched for a film, a season or an episode.
- **A film is a catalogue video** (`kind` movie or episode, migration 0021),
  so History, Saved, playlists, progress and narration work on it; films stay
  out of the feeds and the recommendations.
- **Its stream** is the file itself, with Vietnamese audio first when there is
  one, or Plex's transcoder at 1080p, 720p or 480p with a chosen track.
- **Its subtitles** are Plex's, sidecar or embedded, written once as VTT.
- **Its up next** is the rest of its show, or movies that share its genres.
- **The narration being watched goes to the voice first.** The TTS engine
  speaks one line at a time, and the gateway sent it every pass's lines at
  once: five passes for videos nobody was watching (started by a phone that
  autoplayed on, and only the close button cancels) put four lines in front
  of every line of the one being watched, about one line in 3.5 s against a
  film that talks faster. Every synthesis now queues in the gateway
  (`ttsGate`, `tts_gate.go`): a line somebody is waiting for (a polled pass,
  a speaker's narrated stream, a broadcast, a `/api/tts` request) goes next,
  and a pass nobody has polled for 10 s speaks only once nothing urgent has
  asked for 2 s. Background passes still finish, in the engine's idle time.
- The speech server runs vieneu 3.8.7, which decodes in windows itself (the
  upstream fix for the memory growth this stack reported); its own patch is
  gone.

## 0.1.21 — 2026-12-11

**The voices, settled.** Three faults found once 0.1.20 was in use.

- **Web: the subtitles follow another voice chosen for the video.** The
  translated `<track>` was refreshed only by the first pass of a sitting, so
  choosing another voice for a video already translated kept the old lines
  on screen while the new voice was read aloud. Every pass now starts its own
  count (`narrationProgress().pass`), and the track's revision keeps rising.
- **The voice says the words an abbreviation stands for.** "vl" was read as
  "veo". Before speaking, whole words are expanded (`spokenForm`): vl → vãi
  lìn, đm → đù má, cmn → con mẹ nó, ko → không, đc → được, and the rest of the
  table in `spoken.go`. Only what is said changes; the subtitles keep the
  written line. The TTS cache keys on the spoken form.
- **Every voice keeps its pronouns for the whole video.** Bựa slipped from
  tao/mày to tôi/bạn on two or three lines in every run, and Lầy mixed mình
  and tôi. Each voice's prompt now fixes them first (Chuẩn tôi/bạn, Lầy
  mình/bạn, Bựa tao/mày), except inside quoted words. Measured by replaying
  the web's batches through the gateway: Bựa wrote tao 61 times, mày 62,
  tôi/bạn 0. Lines already cached in a voice are kept as they were.
- The Mytube app 0.2.10 has the matching fixes: the voice menu on iOS 26 is
  the system's, goes when the page is pulled, and wears a translate glyph.

## 0.1.20 — 2026-12-11

**A voice per video, chosen from the player.** "Improve translation"
retranslated every line with the configured model over the background
sweep's draft, in one voice set for the whole library on the settings page.
A video's translation is now read in one of four voices chosen for that
video, for the whole household: **Nháp** (the draft, the sweep's local
model, in the partition every translation already lived in), and the
configured model as **Chuẩn**, **Lầy** or **Bựa**, each in its own partition
(`style:<id>`). Choosing a voice again reads it back, one left half done
carries on from where it stopped, and the draft is shown and said under any
line the chosen voice has not reached. The playful and crude voices follow
the source's heat and never add to it. Measured on aeCZebyhprs: the standard
voice translated and spoke all 18 lines in 17 s, the menu read 3/18 three
seconds in, and the draft was left as it was. On SNL lines the crude voice
translated the swearing at the source's strength and the model refused
nothing.

- `GET /api/videos/{id}/translation` answers the voice in use and how far
  each voice has got; `PUT` chooses one (the web). `POST …/narration?style=`
  chooses and starts a pass (the phone); `improve=1` from a phone built
  before voices is read as Chuẩn.
- The sweep lays the chosen voice over the draft when it writes the
  `.vi-mt.vtt` track, so it cannot put the draft back over a chosen voice.
  A pass cancelled mid-batch no longer writes its track over its successor's.
- The free-text translation voice is gone from the settings page and from
  `/api/translate/config`; `/api/translate/batch` takes a voice's id. Lines
  cached under a former free-text voice's partition are no longer read.
- **Web**: the gear's "Improve translation" is a segmented Nháp · Chuẩn ·
  Lầy · Bựa, a half-done voice with its share. The browser reads lines the
  server's own pass wrote (raw-text keys) as well as its own, so a voice
  translated on the phone is not paid for again.
- **Videos captioned in neither English nor Vietnamese are translated.**
  Ingest takes the original track (the spoken language first, a written track
  before the transcription) instead of asking YouTube to machine-translate it,
  which was refused with HTTP 429; `parseVTT` cuts every language into
  clauses, where other languages were translated word by word; the web offers
  VI (auto) when there is any track to translate from.
- The Mytube app 0.2.9 has the same four voices behind the player's spark.

## 0.1.19 — 2026-12-10

**Up next is YouTube's own panel.** The library's ranker could only suggest
what the household already had, and answered a drama's first episode with
whatever had been half watched. `GET /api/videos/{id}/up-next` now reads
YouTube's watch-next panel, signed out from Vietnam: the next episode first,
the same genre after it, paged as the viewer scrolls (each page kept six
hours), watched-through videos last and dislikes left out. Rows the
catalogue lacks are sent as openable suggestions and written into the
library only when played. The ranker still answers `?channel=` and any video
YouTube says nothing about. On three drama first episodes, the panel put
episode two first three times out of three. The panel reader had returned
nothing since YouTube moved it to `lockupViewModel`; it reads that shape and
its continuation pages now, which also revives `ExpandLibrary`'s related
step.

- **YouTube's music charts at `/api/charts/{chart}?region=`**: top music
  videos, the day's music videos and top songs, for Vietnam, Global and the
  United States, read from the playlists of the "YouTube Music Global Charts"
  channel. Each chart is kept on disk under `CONFIG_DIR/charts` and refreshed
  when older than six hours, once however many readers ask. A failed refresh
  serves the kept copy with its real `checkedAt`; an empty playlist is a 502,
  never an empty chart. Each row carries its previous rank.
- **Web: `/charts`**, in the sidebar (and on a phone in the Settings menu),
  with the chart as tabs and the country as a menu. A row plays with its
  chart as the queue (`chart:<chart>:<region>`), so next is the next rank.
- The Mytube app 0.2.8 reads both: up next from the panel, and Charts on the
  phone and as three Vietnam shelves on the TV.

## 0.1.18 — 2026-12-08

**The narration's translation can be improved on request.** The background
sweep translates with the local model into the cache the player reads, and a
pass asked only for lines it lacked, so a line the local model got wrong
stayed wrong. `POST /api/videos/{id}/narration?from=<s>&improve=1` translates
every line again with the configured model from the viewer's position, saves
over the old lines and speaks the new ones. On aeCZebyhprs it replaced all 18
lines in 26 s; an ordinary pass left the cache untouched.

- **Web: "Improve translation" in the gear menu**, offered while narration
  is on or the "VI (auto)" subtitles are chosen. Clips already placed ahead
  read the old lines, so they are dropped and the voice waits for the new
  ones. The Mytube app 0.2.6 has the same control.
- **The cold sweep no longer stops at a line the model refuses.** qwen3:8b
  ended one cue with "/no_think" every time it was asked. The guard added
  that morning refused the line, the sidecar answered it blank, and the
  gateway took a blank batch for the translator being down. The sweep
  stopped at that line, backed off, and stopped there again. The switch is
  now cut out of the line. The sidecar also says whether the router answered
  at all, and blanks from a router that did answer are the model's final
  word, not an outage.
- **qwen3 lines handed back in English are refused** and retried cue by cue
  (a line of four words or more that comes back exactly as it went in).

## 0.1.17 — 2026-12-08

**Narration says the end of every line.** A line was hurried to fill the
whole gap before the next one, so it ended exactly when the next was due.
Every player starts a clip a little late, and the next line then cut off
its last words, on the phone, the TV, the web and the speakers alike. A line
now aims to end 0.25 s early, and gives that up before it gives up the line.
On M9Yy1dAZEOY, clips ending within 0.15 s of the next line fell from 349 of
407 to 24 (those already at 3x); no line was dropped.

- **Web narration waits out a translator that is down.** Three batches that
  could not reach it ended the pass after about twelve seconds; a restart
  takes it away for about two minutes, and the voice went silent for the
  rest of the video. The same batch is now asked for again every 30 s.
  (The phone and TV app had the same fault against a restarted gateway;
  fixed in Mytube app 0.2.5.)
- **Translation keeps names and tech words in English**: agent, harness,
  prompt, workflow, model names and the like. On two AI videos the tech
  words kept rose from 58% to 79% and from 70% to 83%; names stayed at 100%.

## 0.1.16 — 2026-12-08

**A video with no captions no longer shuts the house out of YouTube.**
Every "Sign in to confirm you're not a bot" from 2026-12-05 to 12-08 (23 of
23) was a yt-dlp caption pass, and each one stopped every call to YouTube
for two minutes: a video not yet downloaded could not play in that time.
Those passes ran after the cheap path had found no tracks, and in the 121
cases where the proxied transcript helper had already passed on YouTube's own
answer (captions off, video unplayable, requests blocked) they found nothing
every time. That answer now ends the search. A proxy the helper cannot
connect through is not YouTube's answer, so it still falls back.

- **The background translation runs on qwen3:8b** (OmniRoute combo
  `sub_translation_cold`, on .122), and a translated line holding Han, kana,
  Hangul or Thai letters refuses the batch, which is then retried cue by cue.
  qwen3 leaked Chinese into about 1% of lines, and the Vietnamese voice
  cannot read it. Fullwidth punctuation is not refused.

## 0.1.15 — 2026-12-07

**A narrated cast no longer makes a file nobody plays.** Since the R1
streams (0.1.14), every speaker is handed the narrated sound as the stream
`narrated.wav`, yet the gateway still mixed a whole `narrated-<key>.m4a`
after each narration pass: one ffmpeg encode per narrated video, kept beside
the media until eviction. The mix is gone; asking for a narrated sound only
starts the narration pass. The four files on disk (72 MB) were deleted.

- **The cast service logs a speaker poll no more** (`[DEBUG-cast1]`, from
  0.1.10). The end of a cast is still logged with the speaker's account.

## 0.1.14 — 2026-12-07

**The R1 streams a cast and tells the phone which cast it plays.** The R1
used to download each song whole before its first sound; xiaozhi-server now
reads it through ffmpeg as it plays (robot-esp32 1.6.0). Measured on the R1,
a 2-hour song sounded about a second after the play reached xiaozhi, and a
seek to one hour took 0.3 s. The whole download it replaced took 42 s on the
Mac.

- **The R1 gets the narrated sound as a stream** (`narrated.wav`), as a Nest
  already did, instead of the file that needs the whole pass first.
  `prepareNarrated` still builds that file; nothing plays it now.
- **The R1's play carries the cast's gateway and session id**, which the
  speaker reports back (xiaozhi-android 1.8.0). R1 Control 0.3.0 reads it and
  edits the queue here, with its version, instead of on the speaker.
  `Driver.Load` takes the session id; the Google Cast driver ignores it.

## 0.1.13 — 2026-12-06

**Cold translation no longer stalls on a line the model answers unnumbered.**
The settings page said "translation service unreachable" while the service
answered the Test button in 590 ms. `bWrMAvRtQRE` stood at 123 of 124 lines
from 07:34, retried every 15 minutes, and the sweep backed off with the queue
behind it. The last line was "Thank you.": the cold model answered "Cảm ơn
bạn." without the "1." it was asked for, the parser took only numbered lines,
and the gateway reads a batch that comes back blank as an outage. A one-line
answer to a one-line batch is now taken as the translation; the video finished
at 11:20 and the sweep moved on.

- **The prompt asks for the number on a single line too**, and says each line
  is a subtitle to translate, not a message to answer. Measured on
  `sub_translation_cold` over 26 short conversational lines and 3 batches,
  three runs each: 76 of 87 answers numbered before, 87 of 87 after, with the
  median latency 13.2 s before and 13.7 s after, interleaved. The model still
  mistranslates a few of them ("You're welcome." as "Cảm ơn bạn.") with either
  prompt; the format is what changed.
- **Restarting the stack no longer kills the gateway it has just started.**
  `dev.sh` freed port 8005 with `lsof -ti:8005`, which also lists a process
  connected to that port. The gateway starts first and connects to a
  translator that survived the last run, so it was killed with it. Only the
  listener is killed now.

## 0.1.12 — 2026-12-03

**Cold translation reaches the newest uploads, not only the top of the Missed
ranking.** `u6KmgVaQqsM`, published that morning, was translated hot when it
was opened while the settings page said all videos were translated. The caption
prefetch read the first 50 of each profile's 72-hour Missed feed, and that feed
held 1,268 videos for one profile, ranked by the channels a viewer watches most:
this one was 313th, its captions were never fetched, and cold had nothing on disk
to translate. The prefetch now reads every profile's whole window (2,669 videos
across three profiles), newest upload first, looked up in batches of 200, which
is all the catalog accepts in one request.

- **The fetching is paced, because the whole window is too much to ask for.**
  Fetched three a minute regardless, it would have been some 4,300 caption
  requests to YouTube a day while cold translates a few dozen videos. Captions
  are fetched only to keep five videos waiting for the sweep
  (`coldPrefetchQueueTarget`), at most three a pass and twenty an hour
  (`coldPrefetchPerHour`): a Vietnamese upload, a premiere or a video with no
  caption never joins the queue, so the queue alone did not slow it. Measured:
  three a minute from 20:01 to 20:06, two at 20:07, then none.
- **Channels that usually speak Vietnamese are left out**, through a new catalog
  call, `ListChannelSpokenLanguages` (the commonest `spoken_language` among a
  channel's answered videos). They were 1,460 of the 2,316 uploads waiting for
  captions, with nothing to translate; the settings page's count fell from 2,304
  to 855. Against the library's 1,154 answered videos, the channel's usual
  language caught 597 of 669 Vietnamese ones and wrongly took 22 of 485 others,
  which are still translated on open. A title's diacritics caught 417.
- **What did not cause the 429s seen that evening.** All three were one video,
  `XBRZRrlzwDU`, whose only captions are Spanish: asking for `en` asked YouTube
  to machine-translate them, and that request was refused while the captions of
  four other videos landed in the same minutes.

## 0.1.11 — 2026-12-03

**Casting survives a login before the network is up.** On 2026-12-03 the Mac
started the stack at 05:51 while en0 was still waiting on DHCP. `dev.sh` read
an empty address for `CAST_MEDIA_BASE_URL`, the cast service exited for want of
it, and nothing restarted it: the boot summary said `cast :8186 DOWN` and every
`/api/cast` request answered `503 device_offline`, on the phones and the web
alike, for the rest of the day. `boot.sh` now waits for en0 to have an address
the way it already waits for the media disk (two-second polls, five minutes,
then it starts anyway and says so).

**The cast bar stays at the bottom of a wide screen.** Casting pauses the video
into the corner miniplayer, whose reserved height lifted the centred cast bar
into the middle of the page. Only a phone's full-width bottom chrome lifts it
now (`castBarBottomOffset`).

- **The cast service logs every speaker poll** (`[DEBUG-cast1]`), temporarily,
  while a cast that stops midway is hunted.

## 0.1.10 — 2026-12-03

**A new short video no longer waits for a long one to finish translating.**
Ordering short videos first was not enough. The sweep scanned the library once,
at the start of a pass, and worked through that list to its end, so a short video
that arrived mid-pass waited behind everything the pass had started with,
long videos included. Opened in the meantime, it was translated hot. The queue is
now scanned again between every batch (`coldRescan`). When another video heads it,
the one in hand steps aside (`yield`) and is resumed later from the cache, with
nothing translated twice. The order is short before long, then newest caption
first, and a viewer opening a video takes it away from the sweep at the next
batch. Measured on the 3,481-folder library: a scan takes 66ms against a cold
batch's ~24s.

- **The order reads the caption file's mtime, not the folder's.** Every cache
  write moves the folder, so the video the sweep had just touched always looked
  like the newest arrival.
- **The browser's SHA1 cache keys are written batch by batch, not once at the
  end.** A viewer who opened a half-swept video on the web used to retranslate the
  half that was already done.
- **Caption prefetch runs on its own 60-second loop.** It was a step of the
  sweep, so an hour on one long video was an hour with no new captions fetched.
- **The settings page lists the whole queue** in sweep order, with long videos
  marked, and counts new uploads still waiting for captions
  (`awaitingCaptions`). The old `queued` count was taken once per pass from what
  was on disk, and caption fetching is trickled three a minute, so the count sat
  around three while the real backlog was not on disk to be counted.

**Settings on the web is a menu, not a page of panels.** Seven screens, each with
one line saying what it is for: Home feed, Narration, Translation (hot and cold
together), Storage, Proxy, Activity, Advanced. Storage and Activity left the
sidebar for it, and `/storage` and `/activity` redirect. One table
(`SETTINGS_SECTIONS`) feeds the desktop menu, the phone menu and the phone's back
bar, which once had no title for Proxy. Back from a settings screen returns to
Settings, also when the screen was opened from a link (`navigateBack`, which
replaces rather than pushes when there is no history to go back through).

**Subscriptions are ordered by subscribers and can be searched.** The sidebar and
the phone's Subscriptions page sort by subscriber count, show it on the right as
Topics shows its video count, and filter by a search that ignores diacritics
("truc nhan" finds Trúc Nhân). Subscriptions and Topics fold, closed by default,
and the browser remembers which are open.

**Home opens on the chip picked last.** The chip lived only in the address, so the
logo, the Home link or a new tab put the row back to All. It is now remembered in
the browser too, and an address that names a chip still wins.

**Short videos are translated first; long ones wait for the end.** The sweep
translates one video at a time, so a 40-minute talk (well over a thousand cues)
picked up first held the line for the better part of an hour while short videos a
viewer was more likely to open next sat untranslated behind it. `coldCandidates`
now orders short videos ahead of long ones (≥ 40 minutes, `coldLongVideoSeconds`),
keeping freshest-first within each group; a long video is moved to the back, never
skipped. Length is read from the source track's last cue, and only the file's tail
is read, so sizing a long video does not cost a full read every sweep.

**Pre-translation now covers every profile, not just the dev user.** The caption
prefetch pulled its backlog from one account's Missed feed (`DEV_USER_ID`), so a
new upload from a channel only another household member followed was never
fetched ahead of time and waited to be translated until someone opened it. A
video is one file on one disk and its Vietnamese track is shared by all accounts
(§2 is one household), so `recentSubscriptionVideos` now interleaves every
profile's Missed feed round-robin — each account's freshest upload before any
account's second — deduped. A channel anyone here follows gets its new uploads
pre-translated, and no one account's backlog crowds the others out of the
per-sweep prefetch budget.

**Cold and hot translate at the same time again.** Both the background sweep and
a viewer's on-open pass post to the one translation sidecar (`:8005`). Its
`/translate/batch` is an `async` handler that was calling the blocking
`omniroute_batch` (a synchronous `urllib` request to OmniRoute) directly, which
holds uvicorn's single event loop for the whole request. A cold batch runs on
Ollama and takes 20-some seconds; while it held the loop, a viewer's hot batch —
on the cloud model, ~1.5s of its own — waited behind it, so cold grinding the
backlog made opening a video feel stalled. The handler now offloads each
omniroute call with `run_in_threadpool`, so the event loop stays free and the two
run concurrently: measured, a hot batch returns in ~1.3s while a 24s cold batch
is in flight, where it used to block for the cold batch's full length.

**New videos are translated into Vietnamese before anyone opens them.**
Translation used to run only when a video was narrated — the first viewer waited
through it, and a video nobody narrated never got a Vietnamese track. A
background sweep in the gateway now translates every library video that has a
non-Vietnamese caption and no Vietnamese track yet, one at a time (the local
model is one GPU shared with yt-dlp and ffmpeg), writing the same `*.vi-mt.vtt`
the narration pass does. Opening a video the sweep has reached finds the track
already there. A human Vietnamese track or a Vietnamese source is skipped by
filename before any file is read; the hot path, narration on open, is unchanged.

Hot and cold share one router (OmniRoute). `translateLines` / `translateInto`
now take the config rather than loading the hot one, so cold can generate the
lines with a cheaper model — a local, free one through Ollama
(`sub_translation_cold` → gemma2:9b) — while hot keeps its cloud combo
(`sub_translation` → deepseek-v4-flash → claude-haiku) for the gaps a viewer
hits first. **Cold stores into the hot model's cache partition**, the one the
player reads when a video is opened (`narration-cache.ts`), not one named after
its own model: a translation kept where the player never looks is retranslated
from scratch the moment someone opens the video, which is exactly what it was
meant to save. Cold fills that partition, keeps any line the player already
translated, and the player then finds the video done rather than translating it
again.

**Completion is a marker, not the track file.** The player writes the same
`*.vi-mt.vtt` as it translates on open, often a handful of a video's lines and no
more; keying "already done" off that file made the sweep skip every video a
viewer had half-translated — the ones that most needed finishing. The sweep now
drops a `.cold-translated` marker only when it has translated a whole video, and
`needsColdTranslate` reads that. A video the player left part-done is finished
rather than skipped.

**Some models label each line with its budget instead of its number, and the
batch was lost.** gemma2:9b returns the right lines in the right order but writes
"13.7s dịch…" where "1. dịch…" was asked for; `parse_numbered` then reads `13`
as the line number, the numbers are not 1..n, and the whole batch was refused to
the slow per-cue retry (which fails the same way). The sidecar now recovers such
an answer by position — keep the labelled lines, strip the number and/or budget,
require exactly n — and only then falls through to per-cue. (`strip_budget` also
learned the bracketless `2.8s` form the same model leaves mid-line.) This was
the fault behind distrusting the benchmark: the first pass measured a shortened
prompt with no context, where gemma kept the format; the real 15-line batches
with context are where it breaks.

Model choice by benchmark on the production prompt: gemma2:9b read Vietnamese
best among the local models at ~8s a batch of eight, against qwen2.5:7b leaking
Chinese mid-line, gpt-oss:20b ~4× slower, and gemma2:2b fast but mistranslating
("Honestly?" → "Chắc chắn?").

**A cold pass that cannot reach the translator leaves no marker, and tries
again.** The track and marker are written only on a pass that reached the service
and got at least one line back; without the marker the next sweep finds the video
again and resumes from the cache. On an outage — the sidecar down, or the router
answering a 200 of blank lines because OmniRoute is down or the model refuses
everything — the sweep stops rather than churning every video, and backs off
1 → 5 → 15 minutes until the service answers. Cues the model returns blank are
its final word, omitted from the track, and do not hold the marker back.
Subtitle fetch is not cold's to retry — ingest fetches and retries captions, and
a video is simply not a candidate until its file lands.

**Cold leaves alone the video a viewer is translating on open, instead of
fighting hot for the one model.** The sweep ordered candidates by folder mtime,
freshest first — but the hot cache write a viewer's browser makes bumps that
mtime to "now", so opening a video sent the sweep straight onto the one video
hot was already translating. The two then ground the same video against the one
shared model at once ("cold takes over hot"), and, worse, every just-opened
video jumped the queue ahead of the genuinely-new downloads the sweep exists to
get ahead of — so a video downloaded an hour ago could sit untranslated behind a
run of just-watched ones. The gateway now records, per video, the last time a
client translated it on open (`hotActivity`, fed by the browser's
narration-cache / cues / vtt writes and by a live server narration pass), and
the sweep skips any video touched within the last five minutes. Hot owns the
video being watched; cold spends its one worker on the backlog.

**Cold reads what hot already translated, under either cache key.** The partition
holds a cue's translation under two keys: the server's own narration writes it by
the raw cue text, the browser writes it by the SHA1 of that text (`cueHash`).
Cold read only the raw-text key, so a video a viewer had translated on open — all
of it keyed by hash — looked untranslated, and the sweep redid the whole thing
from scratch. `coldSeedTranslations` now recognises both keys, so a hot-finished
video is seen as done (its marker written) rather than retranslated. This is the
read half of the cache-key parity the write half already had.

**Cold now reaches videos nobody has opened yet, by fetching their captions.**
The sweep translated only what was on disk, and a video lands on disk only when
somebody plays it (the download runs on play) — so "translate new videos before
anyone opens them" never actually reached the backlog of new uploads from
followed channels. Each pass now also asks for recent subscription uploads that
are not on disk and fetches their *subtitles* — not the video — with the same
ingest fetch a viewer's open triggers, so the ForCaptions proxy applies exactly
as it does then. Once a caption file lands, the ordinary disk sweep finds the
video and translates it; a Vietnamese upload keeps its own track and is skipped.
Trickled (three per pass, each video asked at most once in six hours) because
every fetch is a request to YouTube and a burst draws the "confirm you're not a
bot" block the subscription backfill paid to learn about. Media is still fetched
only on play.

The settings page gains a Cold translation panel: the model and an on/off
switch, the video being translated now with a percent bar and its title, and a
log of what has been translated with a Clear button.

**Captions with no punctuation break before a new clause, not just at a pause.**
Automatic captions carry no `. , ? !`, so the splitter ended a clause only at a
0.7s pause in speech or the 40-word ceiling — and fast, continuous commentary
(gaming especially) pauses rarely, so cues ran on for ten-plus seconds and broke
mid-clause where the speaker happened to breathe. A clause now also ends before a
subordinating conjunction ("...guide them home | if we have a satellite"), once
the clause so far is at least `minClauseBefore` words. Subordinating only —
coordinating ones (and, but, so) and fillers (now, well, okay) join as often as
they open. Shared by the hot and cold passes, so both read better.

## 0.1.9 — 2026-11-11

**A video narrated from the phone, the TV or a speaker offers its Vietnamese
subtitle.** The translations were on disk in `narration.vi.json`, but only the
web app wrote them out as the `*.vi-mt.vtt` track the menu lists. The server's
own pass now writes the same file, in the same format, after every batch; the
334 videos already narrated that way were given their track from their cached
translations.

**Home ranks a cold feed in 0.1s, not 2.5s.** The channel diversity pass copied
its held-back list on every miss, quadratic for a prolific channel: 22 GB
allocated per ranking. Measured on the real library: 2.43-2.89s to 0.09-0.19s,
22-27 GB to 80-101 MB, with the ordering unchanged on 200 random libraries.

**Refused feeds are said, and rested on.** A feed server refusing 635 of 660
channels (2026-11-07) logged nothing above Debug. Each RSS pass now logs one
Warn with the count and, while most feeds are refused, rests, doubling up to
the hour. The live pass's default goes from ten minutes to twenty.

## 0.1.8 — 2026-11-04

**Narration speaks a sentence when the person on screen says it, for captions
with no punctuation.** Old YouTube automatic captions carry no `. , ? !` at all,
so the clause splitter only ever fired its 40-word blind cut: every cue was 40
words (~13.6s), sentences were cut in half before translation ("mọi ý tưởng mới
xuất phát từ đó đều" / "được tiếp nhận ngay lập tức") and the voice drifted
from the speaker. When a whole track has fewer than one mark per hundred words,
a clause now also ends at a pause in speech: 0.7s or more between the starts of
two words, with five words already gathered. The 40-word ceiling and the
punctuation rules are unchanged, and a punctuated track is not touched.
Measured on `t_YyrMV7SuE` (no mark in 3,577 words): 90 cues, 89 of them exactly
40 words, became 214 cues of 14 words at the median, 13 at the ceiling. Across
the library's 2,199 caption tracks 247 changed (99 English, 148 Vietnamese),
all of them tracks with no punctuation; the other 1,952 are cue-for-cue
identical. The track is judged by a rate, not by "no marks": the 1,149 automatic
English tracks are bimodal (about 104 under one mark per hundred words, two
between one and five, over 1,040 at five or more), and one bare track carries a
stray mark in 38,515 words. The web app's own parser has the same rule and the
same numbers, because the two share the translation cache keyed by cue text;
run over every track they agree on text, start and end. The 247 changed tracks
have new cue texts, so their cached translations miss once and are asked for
again.

## 0.1.7 — 2026-11-04

**A phone sees only its own profile's casts.** Profile A cast to a speaker,
the phone switched to profile B, and B's next video went to A's speaker:
`GET /api/cast/sessions` listed every cast in the house. `?mine=true` keeps the
sessions whose `started_by` is the asker (`X-User-Id`, or the default profile
without one); without it the list is unchanged, for the web app's bar. B can
still cast to that speaker, which replaces A's session.

**A channel opened from a search result opens.** The gateway answered 404 for
a channel the catalogue had never recorded. `GET /api/channels/{id}` and
`GET /api/channels/{id}/videos` both learn it from YouTube now
(`channelOrLearn`); when only the first did, the app (which asks the two
together) lost the race 3 times in 3 on fresh channels and said the channel
did not exist. Concurrent lookups of one channel are one upstream request.

**Discover results carry their channel.** Each result has its `channelId`,
its avatar where the catalogue holds one (looked up 8 at a time within 1s),
and its upload date. A search keeps only videos: `ytsearchN:` also answers
with channels and playlists, which opened nothing. A page asked for at a
larger size is capped at 50 rather than reset to 20.

**A video that speaks Vietnamese is not narrated when it opens.** Its
narration read its Vietnamese captions over its own Vietnamese voice. The
language spoken is now known: the language of YouTube's automatic captions,
which are made from the sound, kept as catalog's `spoken_language` (0020)
beside a `language` column that said "en" for 13,736 of 68,064 videos with
Vietnamese titles. Every caption fetch records it from the listing it makes
anyway — no request of its own. A video never listed is asked once, when it is
played: `GET /api/videos/{id}/spoken-language` answers from the catalogue, then
ingest's new `SpokenLanguage` (one listing, recorded; nothing or a refusal
rests the video 10 minutes), then Vietnamese letters in the title (composed
first: 304 titles are stored decomposed). A dubbed video has an automatic
track per audio track, so its language is the default audio track's — the
original: EhHvt1dhuV0, Vietnamese dubbed into English, listed English first.
One listing per video at a time, and one that outlives its asker still
records. On a
speaker each song is decided by its own language: a Vietnamese song plays as it
is with narration on and the remote shows it off; switched on while it plays,
that song is narrated (cast 0003, `narration_forced_for`). Needs both
migrations applied first.

**Narration on a speaker says what it does.** Four faults found in review,
each red on its symptom first:
- A song with no captions was handed to a Nest as narrated, and the remote
  showed narration on, for good, over a song nothing was spoken in: the
  stream was offered as soon as a pass ran. It is offered once a line is
  spoken (`streamAnswer`), and `none` once a pass ends with nothing said.
- A narrated song was reloaded plain when the gateway could not say it was
  ready — the cast service restarted and forgot, or one ask timed out. Only
  narration off, or `none`, takes the voice away now.
- A hung pass (the synthesiser's client has no timeout) held the stream 20s
  once per line; 20s is now the stream's patience in all (three lines held a
  300ms test patience 949ms, now under 700ms).
- Eviction left `narrated-*.m4a` beside the evicted video; it goes with
  `audio.m4a` now.

**A Nest narrates seconds after narration is switched on**, not once the
whole pass is done. Measured on a video never narrated: the listener waited a
minute and heard nothing — the pass was at 68 of 130 lines, and the file
waits for all of them and the mix. A Google speaker is now handed
`GET /api/videos/{id}/audio/narrated.wav`, made as it is fetched: WAV, so its
length is known before a sample is made and a range is a place in the song
(seek, position and duration work as with a file); each 0.1s block is mixed
once the pass has been through the lines that start in it, and a block that
waits 3s moves the pass there. The pass starts where the speaker is
(`POST …/audio/narrated?from=`). The R1, which downloads a song whole, keeps
the file. Measured from 60s into a never-narrated 11-minute video: first byte
1.9s, 186s of sound in 40s, and each line in the stream matches its clip at
correlation ≥0.986. The first build waited on every line before the block,
which a pass working from 60s leaves for last: 0.1s of sound in 40s.

**Narration plays on the speakers.** A speaker plays one sound it is handed,
so the gateway now makes a song's *narrated sound* — its own sound turned down
to 0.2 under each line's slot (30ms ramps) with the line over it at 0.5, the
phone narrator's default levels — once the video's narration pass is done, and
serves it with ranges like `audio.m4a`: `POST /api/videos/{id}/audio/narrated`
starts what is missing (the pass from 0, then the mix) and answers `ready`,
`preparing`, `none` or `failed`; `GET` serves the file. A session carries
`narration` (`POST /api/cast/sessions/{id}/narration {"on"}`, or `narration` in
the start body); the cast service plays the song as it is meanwhile, moves onto
the narrated sound from where it is once ready — only while playing, and
without changing the queue's version — and asks for the next song while the
narrated one plays. `narration_status` is `off`, `preparing`, `on` or
`unavailable`. On the R1 the narrated sound is `<id>~narrated`: it caches a
download by `video_id` and would otherwise play the sound as it is. Measured:
a 9-minute video with its lines on disk mixed in 8.2s (166 lines, its sound
streamed from ingest), `ready` 12s after the first ask; in the mix the residual
over the ducked song matches each line at correlation ≥0.995. Needs
`services/cast/migrations/0002_narration.sql` as `cast_svc`.

**A broadcast further down a cast queue is left out, not a refusal.** Only the
video asked for is refused as a broadcast (422); a live or upcoming one later
in the list — an up-next rail or a channel page carries one as often as not —
is dropped like an upstream-refused one. Before, the whole queue was refused,
and the phone said "a broadcast cannot be cast" for a song that was not one.

**The library plays on the household's speakers.** A new `cast` service
(:8186, schema `cast`) keeps a session per speaker and drives it a second at a
time; the R1 is driven through its own control server, the Nest speakers
through `castbridge` (:8187, pychromecast). The gateway serves `/api/cast/*`
and `/api/videos/{id}/audio`; ingest serves `/audio/{id}` for a video not on
disk, in pieces of at most 1 MiB. The web player has a cast button, a remote
that takes the screen (seek, pause, next, stop, volume, queue edits, "Stop
casting" back to the player at the speaker's position) and a bar on every page
while something plays. Measured on the Nest Audio at volume 0: playing within
1.4s of the press, the next song loading ~1s after the last ended. Needs
`psql -f db/bootstrap.sql`, `services/cast/migrations/0001_init.sql` as
`cast_svc`, the castbridge venv, and `data/cast-devices.json` for the R1. See
CLAUDE.md, "Cast".

**Under the login agent the cast service lists no speakers** until macOS's
Local Network permission is given to `cast` and `Python` (System Settings →
Privacy & Security → Local Network): launchd's copies are refused every
connection to the LAN, `no route to host`. Measured on the R1 with the
permission side-stepped by starting both from a terminal: playing 5.4s after
the press, the next song ~2–3s after the last, seek ≤4s, no related songs added.

**After a power cut the stack never came back.** The Mac restarted at 15:13
with no shutdown record, and the phones answered every request with
`ECONNREFUSED` on :8180. Postgres logged `lock file "postmaster.pid" already
exists … Is another postmaster (PID 830) running` every ten seconds; PID 830
was a Python server that had started at 15:14 and been handed the old
postmaster's number. Postgres clears a lock only when its PID is dead, so it
refused for ever, and `serve.sh` refused without it. `boot.sh` now runs
`scripts/pg-stale-lock.sh` first, which moves `postmaster.pid` aside only when
it names a live process that is not `postgres`; a dead PID is left to
Postgres, a live one to the running server. Moving the lock by hand brought
Postgres up after crash recovery, and the feed answered 200.

**Every scan failed on the same ten channels, and five of them were the wrong
channel.** The activity page listed "This channel does not have a videos tab"
nine times and one HTTP 404, on all three scans that day. Measured with the
pinned yt-dlp, one channel at a time:

- **The handle was not the channel's own.** When a playlist was scanned, its
  owner's handle and name were written onto every video in it, including
  videos from other channels. A subscription then took the handle of whoever
  owned the last playlist it appeared in, and was listed by that handle. Ngọc
  Phụng, Britney Spears and KARIK carried `@kuluom7038` (an empty channel),
  Meta VR carried `@MetaQuestVR` (another empty one), and Windows carried
  `@MicrosoftWindows` (404). 25 subscriptions shared the importing account's
  own handle. Each one listed correctly by its ID.
- **Three channels and `@TheReviewerrrrr` publish only Shorts or broadcasts.**
  They have no Videos tab, but their uploads playlist (`UU` + the ID after
  `UC`) lists them.

`applyOwner` copies a playlist owner's handle and name only onto videos of that
owner's channel. A subscription is listed by `/channel/<id>/videos`, never by
its handle. A tab that does not exist is retried once as the uploads playlist.
Because the catalogue keeps a handle only until a non-empty one replaces it, the
first scan with this build corrected the stored ones: all five now carry their
own handle (`@ngocphungofficial`, `@britneyspears`, `@karik2124`, `@metavr`,
`@Windows`), and no two of the 417 subscriptions share one. Scan of 565
sources: **10 failed before, 0 after**; 15,987 → 16,774 videos seen.

**A YouTube session pasted on the Mac itself was refused as "sent in the
clear".** The household opens the web app at the Mac's LAN address
(`http://10.25.113.151:8180`) on the Mac too, and the paste endpoint's guard
let only loopback through — judged by the `Host` header, which names the URL
typed rather than where the bytes came from. A connection to one's own address
never leaves the machine. `fromThisMachine` decides by `RemoteAddr`: loopback,
or one of the Mac's own interface addresses, read at the moment of the paste
since the address is DHCP's. Another machine on the wifi is still refused —
its paste did cross the network. Measured on the running gateway with a body
that stops at validation: from the Mac via its LAN address **426 before, 400
after**; localhost 400 both times.

## 0.1.6 — 2026-10-03

**A YouTube search result's picture was a grey box whenever its owner had set a
custom thumbnail.** Found by the mobile app's QA pass: three of twenty results
for "phone" drew nothing. `toExternal` stripped the query from every still, on
the reasoning that `sqp` and `rs` sometimes earn a grey placeholder and the bare
URL always works. True of `hqdefault` and `maxresdefault`; false of
`hq720_custom_N.jpg`, which YouTube serves only with the signature it handed out.
Measured: six such URLs, **200 with the query and 404 without**, every one.

`canonicalThumbnail` keeps the query on a `_custom_` path and strips it
everywhere else, so the case the strip was written for is untouched. Tested
through `toExternal`, the call site that dropped it.

## 0.1.5 — 2026-09-28

**Scrubbing a video showed a clock and no picture, and yt-dlp was never the
problem.** Reported with the suspicion attached: *"tìm hiểu xem issue là gì ở
yt-dlp"*. Measured before a line was written — `yt-dlp -F` on any video lists the
whole storyboard ladder, and `-j` carries the tile size, the grid, the fragments
and their durations. The ladder was always there and nothing ever read it.

`ResolveTracks` drops every rung twice over: `protocol` is `mhtml`, which fails
its http check, and `vcodec`/`acodec` are both `none`, which matches no branch of
the switch below. Neither is wrong — that function resolves *playable* tracks.

`GET /api/videos/{id}/storyboard` is the new route, `VideoStoryboard` the RPC
behind it. The 180-tall rung is copied into `<mediaRoot>/<videoId>/storyboard/`
and the geometry answered as six numbers, so both clients do the same arithmetic
rather than asking for a crop per frame under a moving finger.

- **The sheets are copied, not linked.** The same URL without its `sqp`+`sigh`
  answers **403**, and there is no `expire=` to read a lifetime from, so a URL
  stored in the catalogue is a preview that works until an unknown day.
- **The disk is the store and the catalogue knows nothing.** A row earns its
  place when something queries by it, and nothing does. `spec.json` sits beside
  the sheets it describes, where the two cannot disagree.
- **A sheet is named after its bytes.** YouTube serves these from a path ending
  `.jpg` and answers `image/webp`; `/media` is an `http.FileServer`, which types
  a response from its extension.
- **All or nothing.** A missing sheet in the middle is a hole in the middle of
  the bar — every still past it still has somewhere to be drawn from, so the
  preview would be quietly wrong for the rest of the video rather than absent.
- **404 for a video with no ladder**, which is most of a library of Shorts and
  flat-listed rows. Both clients keep the clock they already drew.

Measured end to end: a first ask copies eight sheets and answers `101x180, 3x3,
interval 1.9583`; the second is **2.9ms** and touches nothing upstream.

**Which rung was decided twice.** The 90-tall one went in first, on a true
measurement — fewer sheets, a third of the bytes, and *more* stills. It became
the wrong trade the moment the phone drew the still over its whole player, where
a 160-pixel tile is a 6.75x enlargement. 320 makes it 3.4x, and the finer grid is
not lost: more sheets of nine leave the interval where it was, at 1.9583s.

The web player draws it on hover, scaled *down* from the taller rung — the same
160x90 box it always had, from a sharper source.

## 0.1.4 — 2026-09-26

**A broadcast on air for fourteen hours was offered a file's tiers, and was
missing from the Live chip for the same reason.** Reported from the phone about
one video: *"sao video này ko play đc trên mobile: VsQWkHo_E4o"*. The app was
innocent and so was desktop, which had not been tried and would have failed
identically.

`VsQWkHo_E4o` is a 24/7 station and it was live at that moment — yt-dlp:
`is_live=True`, 35 concurrent viewers, all 14 formats `m3u8_native`. The gateway
offered `hls` and `remux` and both answered 502 *"cannot resolve media"*, which is
exactly what the live branch's own comment already warned of. The branch was
right; its guard was wrong.

`is_live_now` is `live_status = 'is_live' AND live_checked_at > now() - 30
minutes`, and this row's `live_checked_at` was 13h55m old. It could never have
been corrected: `ScanLive` reads a channel's `/streams` tab, and this channel's
tab lists **0 entries** while its `/live` answers *"The channel is not currently
live"* — YouTube does not surface the broadcast on the channel at all. The one
thing that ever wrote `is_live` was the app opening the video, since
`fillDescription` runs a full `Preview` whose upsert carries `live_status` as a
side effect; and that endpoint refuses once a description exists, so it could not
happen twice.

Two fixes. On the play path, `decideLive` has a third answer — a row that says
`is_live` and can no longer vouch for it asks YouTube once, rather than guessing.
Not new cost: a stale row already ran yt-dlp twice on that path, the ladder
warm-up and the master playlist, and both failed.

And `ListStaleLive` plus a recheck in the live pass, because nothing ever wrote
`was_live` either: 589 rows claimed to be on air, 21 were fresh, the oldest stale
one was last checked on 22 August, and 480 of them belong to a followed channel —
each keeping the ranker's exemption from the 365-day age filter for as long as it
says so. The pass asks the most recent claims first and writes back the word it is
given, pacing itself like the metadata backfill: serial, four seconds apart,
stopping after five consecutive failures.

**The ordering shipped wrong once and the first run said so.** Oldest-first
drained beautifully and reported `still_live=0`, because every row it reached had
ended in August — the reported video sat 544 rows back, seven hours away. A row
confirmed on air *leaves* the stale set for thirty minutes, so its newest end is
the broadcasts most likely to still be running; reading from that end asks about
them on the first pass and settles the forgotten ones at the same rate from the
other. A pass that is measurably doing work is not the same as a pass that fixes
what it was written for.

Measured after, on the household's own stack: `VsQWkHo_E4o` plays as `live` with a
full 144p–1080p ladder, and `/api/live` lists 20 videos with it among them where
it listed 18 without.

## 0.1.3 — 2026-09-25

**Narration stopped paying to translate Vietnamese into Vietnamese.** Reported
from the phone: a video with Vietnamese captions on disk was narrated from the
English track beside it. Two faults, one missing question — nothing in the pass
asked what language it had picked up.

`narrationCues` took whichever `.vtt` the folder listing handed over first,
which is alphabetical, so `…en.vtt` beat `…vi.vtt` every time; and `runNarration`
sent whatever it found to the model regardless. Measured across the library
before the fix: **40 videos and 6,806 lines** whose only track was Vietnamese
were translated into Vietnamese anyway, plus 4 videos translated from English
while their own Vietnamese sat beside it.

`narrationSource` now prefers any Vietnamese track that is not the pass's own
output, and a Vietnamese source is spoken as it is — so the translation model is
consulted only when there is something to translate, and a Vietnamese video
narrates on a machine with no model configured at all.

## 0.1.2 — 2026-09-25

**Everything the app draws over the picture, and the two places a selection
went missing.** Reported in four rounds; three of the faults turned out to be
one shape, and two of those were found by asking what the previous fix had
exposed rather than by anybody hitting them.

### The blur had been dead since Chrome 153

`.panel-blur` asks for `blur(32px)` in the source and `getComputedStyle`
answered `none` on the page. lightningcss deduplicates a property against its
own `-webkit-` alias by keeping whichever is written **last**, so the
conventional order — standard first, prefix as a fallback — shipped the
prefixed form alone. That was harmless until Chrome removed the alias:
`CSS.supports('-webkit-backdrop-filter','blur(4px)')` is now false. Every pane
in the app stopped blurring on the same day, the top bar included.

Tailwind's own `.backdrop-filter` utility was the control, in the same built
file: it keeps both, because it writes the prefix first.

`backdrop-blur.guard.test.ts` asserts the **built output**, not the source —
the source was never the thing that was wrong.

### Full screen and picture-in-picture did not survive the end of a video

Both `<video>` elements left the DOM for one frame when the route advanced. A
browser drops full screen when the element holding it leaves the document, and
strands the floating window on a node nothing can reach again.

Two causes, and both had to go: a `key={state.videoId}` that tore the player
down on every video, and `{playable ? layers : message}` around the two layers,
where `playable` is false for the moment the source is being replaced.

| | |
|---|---|
| video elements mid-advance | one 50ms sample of **0** |
| after | never below 2 |
| the PiP node | the same node, new source, playing |

The player's own `useLayoutEffect` already opens with *"Moving to another video
keeps this component mounted"*, and the key made those forty lines dead code.
Two files held opposite beliefs about one question.

### Pausing in full screen started playing again

`goFullscreen` handed the `<video>` itself to the Fullscreen API, and Chrome
gives a fullscreened video its own click-to-play gesture — fired ~300ms later
so it can tell one tap from two. Instrumented before app code ran, the trace is
a `pause()` call followed by a `play` event with no `play()` anywhere.

| | resumed on its own |
|---|---|
| windowed | 0/6 |
| full screen | 6/6, then 20/20 |
| full screen on the frame around the picture | **0/6** |

It takes the frame now. The webkit path still takes the video, because Apple's
player is opened by the element holding the media.

**This put the app's controls in full screen for the first time.** They are
painted in the page, and a fullscreened video covers the page — so until now
there were none there at all.

### Which uncovered two dead buttons

- The suggestions switch was drawn in full screen and did nothing: its gate
  asked only about window width, and full screen does not narrow the window.
- Settings and Audio opened into `document.body`, which is painted *under* the
  fullscreen layer. Both menus were in the DOM and invisible.

The second was found by listing every control now visible there and pressing
each one, rather than waiting for it to be reported.

### Show or hide the suggestions column

A switch on the player, remembered per device. The 1280px cap on the main
column lifts with it, so the picture grows rather than leaving a gap: 1280 ->
1706 at a 1920 viewport. The first version changed nothing there, because it
was only ever measured at 1440 — narrow enough to hide the bug being looked
for.

It is absent below the two-column breakpoint, and in full screen.

### Home forgot which chip was chosen

Pick Missed, reload, and the row is back on All. The selection was React state,
which cannot outlive a reload. It is `?chip=` now, carrying the stable token
rather than the translated label, and written with `replace` — a filter is not
somewhere you went.

Whatever is selected is always drawn in the row, so opening `/?chip=__missed`
on a morning when nothing was missed does not show a grid with no selection
above it.

### Narration reads at the synthesiser's own tempo

`defaultSpeed` was 1.1 on the belief that the voice runs slow. At 1.0 a line is
hurried by the time it actually has and never by a standing opinion. Because it
now equals `naturalSpeed` the two share a cache key, so an ordinary pass runs no
`atempo`, writes no second file, and reuses every natural clip already on disk.

Measured on the running gateway: a roomy slot answers `X-TTS-Speed: 1.00`, a
tight one still computes its own (`1.16`).

## 0.1.1 — 2026-09-19

**Narration was cut mid-phrase, and one line in every fifty was speaking the
next line's words.** Two unrelated faults, reported as one feeling: that the
narration did not follow the video.

### A comma is not a boundary just because both sides have words

Reported against kXVt4atqMv8. Three mechanisms in the clause splitter, and each
one produced a different shape of fragment.

- **`wordsAfter` counted to the end of the buffer, not to the next clause.** The
  rule's own comment says a comma is a boundary only when "both sides can stand
  alone" — and the side that follows is the next clause, not everything left to
  read. Measured to the end, a list separator always qualified: "the AirPods 4,
  3, or 2." was cut after "4," and "3, or 2." was spoken alone, 0.72s long.
- **The closing side had the same three-word minimum as the opening one.** That
  rule exists to stop a clause being "voiced as a clip half a second long", and
  at 3 it was not stopping it: thirteen clips came out under a second on this
  one video, the shortest "And of course," at **0.40s**. Every one was an
  adverbial opener that had picked up three words and qualified. English ASR
  here runs at 3.37 words a second, so the minimum is five — about a second and
  a half.
- **The 30-word ceiling was low enough to beat a full stop to it.** It bounds
  speech that never punctuates and nothing else, yet it cut "...or maybe okay
  maybe slightly" two words before the sentence ended and left "below those." as
  a cue of its own. At 40 a sentence has room to finish.

| | before | after |
|---|---|---|
| clips under 1.0s | 13 | **2** |
| cues of four words or fewer | 26 | **10** |
| cues cut with no punctuation | 2 | **1** |
| cues | 201 | 185 |

The one blind cut left is a genuine 45-word run with no punctuation anywhere in
it, which is what a ceiling is for.

Both clients. The TypeScript is what the Go file was ported from and carried all
three faults unchanged.

### Counting the padding was never checking the alignment either

0.0.13 added a guard for a batch whose lines do not belong to its cues, and it
works — 5 of 249 batches refused. But both its signatures look for the *padding*
a shift leaves behind: a line repeated to keep the count, or two cues merged into
one over-long line. **A model that returns the right number of lines, each a
sensible length, attached to the wrong cues leaves no padding at all.**

kXVt4atqMv8 was published on the 17th and narrated on the 18th, by the server
that already had both signatures. Six consecutive cues carried the next cue's
words:

```
EN  we also got USBC.
VI  Vậy nếu bạn dùng thế hệ 3 hay 2,        ← the line after it
```

Run both existing signatures over that batch and neither speaks: every output
line distinct, the longest 54 characters against a merge threshold of 122. That
is now a test of its own, so a later change cannot quietly remove the reason the
third signature exists.

- **`borrowed_number` reads the contents, not the envelope** — which is the
  lesson the first fix stated one level up. A number survives translation
  unchanged, so a line holding a figure belonging to the cue after it did not
  come from the cue it is filed under.
- **A month is a number.** "starting in July this year" is correctly "bắt đầu
  từ tháng 7 năm nay". Measured over the library, month names were the single
  largest source of false alarms.
- **A number written another way is not borrowed.** "how old were you on 911" is
  correctly "vào ngày 11/9" — the question's own digits, laid out for a reader
  who puts the day first.
- **The cost is a slower batch, never a wrong one.** A refusal re-translates one
  cue at a time, where there is no ordering left to get wrong. Across 116,511
  cues, 173 flag: 0.15%, or ~2.2% of fifteen-cue batches, which is the rate the
  existing guard already ran at. The digit 1 alone drives 6 of 170, so "one"
  being a pronoun as often as a number is not the systematic problem it looked
  like.

**28% of videos narrated since the first fix still carried a shifted cue.** Fifty
were found and their caches removed; the next pass over each will ask again.

### The audit could not see the video it was written for

- It read `narration-cues.json` and a vi-mt subtitle, which **174 narrated videos
  do not have** — including this one. It falls back to the translation cache and
  the source captions, which every narrated video has. Coverage 215 → 388.
- It searched the captions raw while every cached key had been through
  `cleanCueText`, so a cue containing "A&C" — spelled `A&amp;C` in the file —
  could not be placed at all. That silently dropped **25 of 183** cues on the
  reported video: a cue that cannot be placed is a cue nothing examines.
  Cleaning the transcript the same way takes placement from 85% to **92.1%**.
- The remainder is a cue that begins in the tail of a rolling repeat, and it is
  recorded in the docstring as a limit rather than worked around. Reading an
  order back out is weaker than being handed one.

### And the retry it falls back to was translating in a vacuum

A refused batch is re-translated one cue at a time. That call passed `[]` for
context — the only argument in it with no comment saying why, beside a
`one_slot` that does explain itself.

What the retry removes is the *ordering* a batch can get wrong. The lines around
a cue are not part of that: a context line is marked "do NOT translate", is not
counted, and the alignment check is skipped for a single cue anyway. Keeping it
cannot reintroduce the shift the retry exists to escape.

Measured against the running router, on a line from the video above:

```
So, if you're coming from the three or the twos,
  alone           Vậy nếu bạn đến từ đường ba hoặc đường hai,
  with 3 before   Vậy nếu bạn đang dùng thế hệ ba hay hai thì
```

**"đường ba" is road number three.** Nothing in the line says these are AirPods
generations, and Vietnamese has to choose a word where English left none — so
without the surrounding lines every pronoun and bare noun phrase is resolved by
guesswork.

`context_for` slides the window: the caller's three lines run out as the batch
is walked and the batch's own earlier cues take their place, so a line late in a
batch is read against its real neighbours rather than against three lines from
before all of them.

### And the web app had been eating apostrophes

Found while writing the above. The four typographic quote marks in
`cleanCueText`'s symbol class — “ ” ‘ ’ — had at some point been flattened to
straight `"` and `'`, silently, by an editor or a formatter. A class holding a
straight apostrophe strips the apostrophe out of every contraction in every
caption: "they're" reached the translator and the synthesiser as "theyre". The
Go port has the correct marks, so the server and the mobile app were never
affected. They are `\u` escapes now, because a literal can be flattened by the
same pass that flattened it the first time.

## 0.0.15 — 2026-09-07

**Only a download ever wrote a description, so the watch screen had nothing to
draw for 94% of the library.**

Reported from the mobile app: the description is missing. It was, and the app
was right to draw nothing — `GET /api/videos/{id}` answers `description: ""`
for anything that arrived through a scan or the RSS pass. Measured across the
first 24 videos of the feed: **0 of 24** had one. In the catalogue as a whole,
**2761 of 43295** rows (6.4%).

`ytdlp/downloader.go` sets `Description` from a full metadata fetch, and the
download path is the only caller that ever reaches it. A flat listing carries no
description, so every scanned video keeps the empty string it arrived with.

| | |
|---|---|
| `POST /api/videos/l5XJnEpGpDo/metadata` | `{"updated":true}` in **1.86s**, 0 → **906** chars |
| the same call again | `{"updated":false,"skipped":true}` in **16ms** |
| `GET /api/videos/{id}` after | 906 chars |

- **`RefreshVideoMetadata` is its own RPC, not a flag on `EnsureVideo`.** They
  are different intentions: EnsureVideo asks "is there a row for this?" and
  answers yes without touching upstream when there is, which is right for
  opening a search result and is exactly wrong here — measured before the split,
  calling it on a row that already existed left the description at 0.
- **The gateway refuses before it fetches.** One call is one full metadata
  fetch, and this library has been blocked once for making too many — the note
  on `BackfillTopics` records what that cost: every full metadata request
  answered with "Sign in to confirm you're not a bot", which takes out stream
  resolution too. So a video that already has a description is answered from the
  row, and `skipped` is told apart from `updated: false` because the two mean
  opposite things about whether asking again is worth anything.
- **The video id is read from the row, not taken from the caller.** Passing a
  URL in would be the one way this could write one video's metadata onto
  another's id.
- **`updated: false` is not an error.** A private or removed video is a fact
  about that video, and the page it came from is showing it perfectly well
  without the field. Same judgement `comments/fetch` already makes.
- **It does not carry the backfill's `switch`.** That one refuses to write when
  upstream has no category, because a pass picked the video for its *topics* and
  an empty topic list cannot be told from not having tried. A caller here named
  one video and wants whatever came back; the upsert decides what survives, and
  it already leaves `media_state`, `media_path` and `added_at` alone while
  keeping every non-empty answer.
- **The backfill is deliberately not what answers this.** Its pass is bounded,
  paced and prioritised because it walks forty thousand rows; a video somebody
  has just opened cannot wait for a scheduled pass to reach it. Widening its
  predicate to "missing description" would fill the library in eventually and
  remains the right way to do that; it is not the way to answer one open.

## 0.0.14 — 2026-09-06

**The feed ranked the whole library on every request, and opening a video asked
YouTube three times.**

Reported from the phone: pulling Home down waited about three seconds on a
skeleton, and the watch screen waited longer and sometimes never arrived — "lâu
lâu xuất hiện", over a LAN to the Mac mini. The network was ruled out first: the
feed's JSON is 24 KB.

| | before | after |
|---|---|---|
| `GET /api/feed` | p50 724ms, max 2.2s | p50 6ms |
| the same after 30s idle | 1.99s | 16ms |
| resolves per cold open | 3 | 1 |
| `master.m3u8` after `/stream` warmed it | — | 6.9ms |

- **An ordering already being served is no longer ranked again.** `GetFeedPage`
  called `rankAll` unconditionally and then read the snapshot, whose whole
  purpose is that the ordering is frozen while it lives — so every video in the
  library was scored, sorted and quota'd to append nothing, on page two, page
  three and every pull-to-refresh alike.
- **The library is fingerprinted over its ids, not counted.** An ingest that adds
  one video and drops another leaves the count where it was, and the ordering
  would go on believing it had seen material it never had.
- **The feed still reacts exactly as before.** Nothing about *when* an ordering
  is rebuilt changed: `InvalidateUser` still drops it the moment somebody watches
  something, and the TTL still expires it.
- **The catalog projection is served stale and refreshed behind the caller.** It
  is held for 30s and the refresh ran in front of whoever found it stale, so one
  request in every thirty paid an extra second and a half — which is the "lâu
  lâu" in the report. The first caller after a restart still waits, having
  nothing stale to be served.
- **One resolve per video, however many playlists ask at once.** The master
  playlist and both media playlists miss the cache together, and each called
  `ResolveTracks` on its own — three yt-dlp processes and three requests to
  YouTube for one press of a thumbnail. The caller's wall time is unchanged; what
  changes is what upstream is asked, which is the counted, rate-limited thing.
  The shared call runs on a context of its own, so a player that abandons the
  master playlist cannot cancel the answer the other two are waiting on.
- **The ladder is resolved at `/stream`**, where it overlaps the client's own
  work rather than being paid for after it. Never on a `prefetch`: that boundary
  is about requests upstream, and a resolve is exactly such a request.

The cost was in Go, not in Postgres. `VideoRetention` and `ImpressionCoverage`
are unbounded aggregates and read as the obvious suspects; measured, they are
20ms and 4ms. What settled it was a differential rather than a profile —
`pageSize=1` cost 0.73s and `pageSize=100` cost 0.66s, so the work scaled with
the library and not with the page.

No migrations. No API changes.

## 0.0.10 — 2026-09-03

**A narration pass now begins where the viewer is.**

Reported by comparing the two clients. In the browser, seeking to 1:20 and
turning narration on translates and speaks from 1:20; `POST
/api/videos/{id}/narration` ran cue 0 to the end and nothing else, so the mobile
app's first spoken line was always the opening of a video the picture had long
left behind. A pass takes minutes, and all of them were being spent on lines
already gone past.

- **`?from=<seconds>`**, absent meaning the beginning — every existing caller is
  untouched.
- **From there to the end, then back for the start.** Not a filter: the earlier
  half is wanted by anybody who seeks backwards, and by then it is already paid
  for.
- **A start on a running pass retargets it** when the position has moved more
  than 30 seconds, and does nothing when it has not. The threshold is here and
  only here, so a client can ask on every seek without carrying a second rule
  that can disagree with this one.
- **Nothing is thrown away by a retarget.** Every translated and spoken line is
  on disk and is skipped; what is abandoned is the order, not the work.
- **The clips a retarget inherits are kept.** A client replaces its whole list
  from each poll, so emptying them would silence a narration that is playing
  correctly.
- **A cancelled run can no longer write over its replacement.** It sits between
  two cues when the cancel lands and would otherwise report the new pass idle;
  each goroutine now checks a generation number before touching the registry.
- **The manifest is sorted by start, one clip per cue.** A retargeted pass walks
  the cues in a different order and some of them twice, and a client that buffers
  the next clip by taking the first one after the playhead would otherwise fetch
  the wrong file.

No migrations.

## 0.0.9 — 2026-09-02

**Narration was read one sentence ahead of the film**, and the batch translator
had been checking the wrong thing for as long as it had existed.

A batch asks the model for N numbered lines and `aligned_or_none` verified that
N came back, in order, with no gaps. A model that merged two cues into line 1
then had to invent a line to keep the count — it repeated one it had already
written — and every check passed. From that point on each cue carried the *next*
cue's words, which is heard as the narrator speaking before anybody on screen
does. Reported from both clients at once, because both read the same cache.

Measured on `_01Sm2lWwgM`, where the answer that shipped is still on disk:

| cue | English | the line it was given |
|---|---|---|
| 0.24s | "So, you may or may not know this about me," | cues 1 **and** 2, joined |
| 1.839s | "but I've been a huge Pokemon fanatic…" | "Tôi còn nhớ hồi năm 1999…" — the *next* cue |
| 5.359s | "I remember back in 1999…" | the same line again |

- **Counting the lines is not checking the alignment.** `misaligned` now refuses
  a batch on either signature of a shift: a line repeated for two cues that are
  not themselves the same line, and a line far longer than the one it
  translates. Both are what a model must do to keep the count after moving the
  content.
- **A refused batch already had somewhere to go.** It falls back to translating
  one cue at a time, where there is no ordering left to get wrong — so this is a
  stricter guard rather than a new path.
- **Numbering the lines by hash would not have helped**, and that was the first
  fix considered. The model returned every number correctly; it put the wrong
  text under the right number. Only the content can catch that.
- `scripts/narration-audit.py` finds videos whose stored answers are already
  shifted, and with `--delete` removes their translation cache and `vi-mt`
  subtitle so the next pass asks again. The synthesised WAVs are keyed by the
  text that produced them, so a wrong line's audio is simply never asked for
  again. **Measured on this library: 6 of 207.**
  - The first version of that check compared every line against every other and
    reported 87 — almost all wrong, because "Yeah." and "Yep." both translate to
    "Ừ." A repeat is only evidence inside one batch of fifteen, and only for a
    line long enough not to collide by chance.

No migrations.

## 0.0.7 — 2026-08-28

**Some videos listed a subtitle track that showed nothing**, and the translation
panel said "No subtitles available" over a file that was plainly on the disk.

The caption track addresses YouTube hands out already carry a format —
`fmt=srv3` — and the download appended `&fmt=vtt` rather than replacing it. Two
`fmt` parameters, and YouTube takes the first. Measured on a real URL:
appended answered `<?xml …><timedtext format="3">`, replaced answered `WEBVTT`.

So an 81 KB file named `.vtt` was written holding XML. **Nothing failed anywhere
along the way** — the fetch succeeded, the catalogue listed the track, `/media`
served it 200, and the log said `outcome=landed`. The browser parsed zero cues
out of it, which is the correct thing to do with XML.

- **The format is replaced, never appended.**
- **A body that does not begin `WEBVTT` is refused rather than written.** On disk
  it is indistinguishable from a real subtitle file until somebody opens it, and
  this app treats a file that exists as captions that arrived.
- Measured on the video that reported it: **0 cues before, 807 after.**

Existing bad files are replaced on the next caption fetch. To force one, delete
the video's `.vtt` and open it again.

No migrations.

## 0.0.6 — 2026-08-28

**A port is not an identity.** The captions helper shipped on `:8009` in 0.0.4,
and another project on this machine took that port while the stack was stopped.
`dev.sh` saw something listening and reported the helper as up — a check copied
from the speech server, where "leave it alone" is right because that server
belongs to somebody else. Every caption fetch then came back **404 from a
stranger**, and the log said only `server said 404 Not Found`.

The symptom was captions silently not arriving, three hours after a release whose
whole subject was captions arriving.

- **The port moved into this app's own 818x block** (`8185`), beside the services
  that already live there.
- **What is listening is asked who it is.** `GET /health` answers
  `{"service": "local-mytube-transcript"}`; `dev.sh` leaves the port alone only
  when that is what comes back, and otherwise says so loudly and prints the
  command line of whatever is holding it. `TRANSCRIPT_PORT` moves it.
- **A 404 from the helper is named on the ingest side too**, rather than logged
  as a bare status — "nothing answered at that address, is something else holding
  the port?" is the sentence that would have saved the debugging.

No migrations.

## 0.0.5 — 2026-08-28

**Resolution is a control now.** The ladder was 1080/720/480 with nothing to
choose from and nowhere to go, and it is seven rungs with a menu:
`Auto · 4K · 2K · 1080p · 720p · 480p`.

### Why it could not simply be raised

Above 1080p **YouTube publishes no H.264 at all**. Measured on a real 4K upload:
1440p and 2160p exist as vp9 and av01 and nothing else. So the ceiling could not
move without letting another codec onto a ladder that was deliberately H.264
only.

- **VP9 needed no rule.** YouTube ships it as webm over https, or as vp09 in mp4
  over m3u8 — the container and protocol filters already remove both. The change
  is AV1 alone.
- **Bitrate stopped being a quality comparison, and that was a live bug.** The
  rule was "keep the best bitrate at each height", written when every candidate
  at a height was H.264. At 1080p YouTube publishes both, and on one measured
  video avc1 carries 3358k against av01's 1619k *for the same picture* — AV1 at
  half the bits is the entire point of AV1. Compatibility decides first now, so
  **1080p and below are byte for byte what they were** and AV1 appears only where
  nothing else is offered. Confirmed on the running stack: `avc1` at
  1080/720/480/360/240, `av01` at 1440/2160.

### The phone is capped at 720p, by the server

Not a preference. On iOS, HLS plays natively and a page has **no way to pin or
limit a level** — Safari picks from whatever ladder it is handed. So the ceiling
travels as `?max=720` on the playlist URL and the taller rungs are never written.
A condition in the player would work on Chrome and do nothing on the device it is
for.

720p already exceeds an iPhone 16e's long edge (2532×1170); everything above is
bytes spent on pixels the screen cannot draw, over the one road measured to be
refused in waves.

The gateway had to stop swallowing the query string on its way to ingest —
without that fix `?max=720` would have arrived as no cap, and a phone would have
played 4K with nothing anywhere saying why the setting did nothing.

### Two things the ladder broke, and how they were found

- **A climb could make the picture worse.** The ladder reaches 2160 and the file
  on disk is 1080p, so "the copy has landed" and "the copy is better" stopped
  being the same statement — and the player would have dropped a viewer from 4K
  to 1080p mid-video, which is the opposite of what every tier in this app exists
  to do. It now declines the local file only while a genuinely taller rung is
  playing.
- **A pin outliving the video that could honour it was drawn as nothing at all.**
  Pin 4K, open a 1080p video: hls.js finds no 2160 rung and goes to automatic,
  which is right. But the menu drew `value={2160}` against a list with no 2160 in
  it, so **no segment was highlighted** and nothing said the player was on
  automatic. It shows `Auto (1080p)` now, and the pin survives — the next video
  that publishes 4K plays 4K. Found by writing the test first.

### Also

- **240p and 360p exist on the ladder and not in the menu.** They are an escape
  for a bad minute, not a preference, and a row for one is a row whose only
  honest use is admitting the connection is bad. 144p is absent entirely (§7).
- **Auto says which rung it settled on**, in the menu and on the badge over the
  picture. The badge already claimed to state "the resolution actually on screen"
  and was reading the height the *server* started from, so it said "1080p live"
  over a 360p picture.
- **Seven rungs cost no extra wall clock.** The per-rendition probes run
  concurrently and the first refusal cancels the rest; every rung is still
  verified and one refusal still fails the attempt.
- `QualityChoice` is `'auto' | number`; a stored `'high'`/`'low'` migrates to
  1080/360 rather than being reset.

No migrations.

## 0.0.4 — 2026-08-28

0.0.3 ended with a paragraph headed *"What is still not fixed, honestly"*: the
block is on the **public address**, a second machine in the same house shares
it, and none of that release's work could lift a block. This one lifts it.

### What was measured

Four videos, one minute, one machine — the only variable being which address the
request left by:

| | direct | through a rotating residential proxy |
|---|---|---|
| captions fetched | **0 of 4** (`IpBlocked`) | **4 of 4** |

And end to end on the running stack afterwards: yt-dlp refused with `429`, the
helper answered through the proxy, `outcome=landed langs=en`, the `.vtt` on disk
four seconds later.

### What changed

- **Settings → Transcript is gone; Settings → Proxy replaces it.** The old
  screen asked *which other machine to ask*, and that premise was wrong —
  measured on this household's Home Assistant box, it was refused with the same
  429 in the same minute. A second door in the same wall is not a second door.
- **One field, `scheme://user:pass@host:port`**, which is what every provider
  hands out and what both consumers take. http, https, socks5 and socks5h.
  Nothing about it is Webshare-specific.
- **Which traffic goes through it is chosen one kind at a time** — subtitles,
  metadata & search, comments, video. They differ by three orders of magnitude
  (tens of kilobytes against hundreds of megabytes) and a residential proxy is
  metered by the gigabyte, so one switch covering both would be somebody turning
  on captions and losing a month's allowance by morning.
- **The video switch asks before it turns on**, and says what it costs. It is
  not hidden: a geo-blocked video is a real reason to want it, and a control
  that does not exist cannot be used. Turning it *off* never asks.
- **The password is masked rather than withheld** — `http://user:••••@host:80`.
  Every other credential here is never sent to the browser; this one lives
  inside the field somebody must be able to read, and blanking it leaves them
  unable to tell which provider they configured.
- **Test reports three things, because three fail separately**: the address
  without the proxy, the address through it, and one real caption fetch. Two
  equal addresses mean a proxy that carries the request and changes nothing —
  the failure most easily mistaken for a broken proxy when it is doing exactly
  what it was told, and invisible without both numbers.
- **The captions helper moved to loopback** (`127.0.0.1:8009`) and lost its
  shared secret with the premise that needed one. `scripts/dev.sh` starts it;
  nobody configures it. The proxy travels to it per request in a header, so
  saving the form takes effect without restarting anything.

### Two bugs that only measurement found

- **A masked URL cannot be parsed.** `url.Parse` rejects the bullets outright,
  so the obvious parse-edit-print version silently returned the mask *as the
  password* — and would have saved four dots as the credential the first time
  anybody toggled a switch.
- **`youtube_transcript_api` swallows transport failures** and re-raises them as
  its own `IpBlocked`. Catching `ProxyError` therefore reported a proxy nobody
  could connect to as YouTube refusing the address: the worst available answer,
  since it sends somebody to wait out a block that does not exist while their
  password stays wrong. Which of the two happened is now measured, on the
  failing path only.

### Also

- One switch implementation for the whole of settings (`ToggleRow`), rather than
  the seventh hand-written one.
- "Proxy" stays English in both dictionaries, under §4b's technical-term rule.

No migrations.

## 0.0.3 — 2026-08-28

One fault, chased to the bottom: **subtitles stopped arriving**. It turned out
to be three separate things wearing the same symptom, and the last of them
cannot be fixed from here at all.

### What was actually wrong

- **YouTube rate-limits the caption endpoint by address**, separately from
  everything else. Video bytes come from googlevideo on signed URLs and were
  never affected — which is exactly why videos kept playing while captions did
  not, and why this took so long to see. Measured on 2026-08-27 it refused this
  address for **thirteen hours straight**: 21 attempts, not one through.
- **The app was spending four requests per video** where one would do — two
  passes (authored and automatic) times two languages — so it reached the limit
  four times faster than it needed to.
- **A hover answered the question pressing play asks.** `?prefetch=1`
  deliberately fetches no captions and queues no transfer, and the prefetch
  wrote its answer under the player's own cache key. Hovering a card and then
  opening it meant the real request was never issued: measured on one video,
  every `/stream` request the gateway had ever seen for it carried
  `prefetch=true` and its folder was never created.
- **A refusal left no trace and was never retried.** `_, _ = cmd.Run(...)`, so
  "upstream said no" and "this video has no captions" were the same empty
  folder and the same silence.

### What changed

- **One request instead of four.** One player call lists what exists, one
  download takes the best of it — Vietnamese if YouTube has it, since its own
  translation beats the one this app would make, English otherwise.
- **A refusal is written down and asked about again**, on the worker's existing
  sweep: 1 min → 5 → 20 → 60 → 3 h → 6 h, and the last step repeats rather than
  giving up. It did give up after four tries at first; the block outlasted that
  by eleven hours and five videos were abandoned mid-outage.
- **Leaving the watch page stops the asking.** A video opened by mistake and
  left after three seconds was being asked about for ever.
- **The caption path says what it is doing**, always — `outcome=landed`,
  `refused` or `none`, with the languages that landed. Every failure had a line
  and success had none, which makes "is this working" a question about the disk
  rather than about the log.
- **A second machine can be asked**, configured in Settings → Transcript beside
  Translation. It sits between the local path and yt-dlp because it answers the
  one failure neither can: both of those leave by the same front door.
  `docs/transcript-server` carries a small server that answers it and a Pyscript
  file that starts it on a Home Assistant box.

### What is still not fixed, honestly

The block is on the **public address**. A second machine in the same house
shares it — measured, and refused with the same 429 in the same minute. That
server helps only through a rotating residential proxy, or on a different
connection entirely; it says which at startup rather than looking like it is
helping. Everything above makes the app reach the limit far more slowly and
recover on its own when a block lifts. None of it lifts a block.

Requires `services/ingest/migrations/0005_subtitle_retries.sql`.

## 0.0.2 — 2026-08-24

A day of faults found on the phone, and one change of how this is run at all.
Every fix below was measured before it was made; three of them were
instrumented first, because the fault produced no evidence and a label is not
evidence.

### The stack starts itself

- **A LaunchAgent** (`scripts/install-agent.sh`), so the Mac coming back does
  not need a terminal. It waits for `/Volumes/Data2` to mount and for Postgres
  to answer before starting anything — a stack started against an unmounted
  media root is [§8 risk 1](CLAUDE.md) happening on every reboot, quietly.
  A login agent, not a daemon: this needs `$HOME` and a mounted volume, so it
  starts on **login**, and a machine expected to return on its own needs
  auto-login too.
- **The gateway serves the built bundle** at `/`, beside `/api` and `/media`,
  and nothing runs on `:5173` any more. Vite is a development server; the
  household is not developing. The app is now at **`:8180`**, one origin.
- Caddy is still §3's answer and is still not installed. What was in the way
  was not TLS — it was serving the library through a dev server.

### The home indicator was taking a band it does not need

`env(safe-area-inset-bottom)` is 34pt, and the tab bar reserved all of it below
its labels: most of a second tab bar of empty space, which reads as a gap under
the app rather than as clearance. The indicator is a line the system draws
*over* what is beneath it.

- The bar is 3.5rem flat, the page reserves 3.5rem, and the **miniplayer rests
  on the bar** instead of hovering a home indicator's height above it with the
  page scrolling past in the gap. On a screen with no tab bar it is one bar
  tall rather than a bar plus a band of bar-coloured nothing.
- **Rotating no longer drops the miniplayer under the tab bar.** Safari answers
  `innerHeight` mid-rotation with a figure that is not yet true and does not
  always correct it, so the viewport is measured three times: now, next frame,
  and once the animation has finished.

### Narration

- **"Speech not started" over a video that was speaking.** The status was
  honest — the pre-generation sweep really had not begun — and it had been told
  there were no cues by two different paths, on a video with 121 of them.
  Cancelling the translation pass woke every waiter with a literal empty list;
  and the sweep, whose effect is declared above the one that fetches cues, was
  told "nobody is fetching" every single time it asked.
- **Narration went silent after switching apps and could not be brought back.**
  The `AudioContext` reports `running` with its clock stopped — measured at
  53.0 seconds for two minutes of playback — so every clip is scheduled behind
  a mark that never arrives and dropped as late. `resume()` cannot help a
  context that believes it is running, and neither can the toggle; only a new
  context has a running clock, which is why reloading was the only remedy.
  The graph now notices its own clock has died and rebuilds itself, re-routing
  both video layers and re-applying the equaliser and the room.
- The sweep, the skipped cues, the audio state and the viewport all say what
  they are doing in the server log now. Three of the faults above were invisible
  for days because the working case and the broken case produced exactly the
  same evidence: none.

## 0.0.1 — 2026-08-23

The first tag. 406 commits, 2026-07-28 to 2026-08-23 — everything Phase 1 and
most of Phase 2 in [CLAUDE.md §7](CLAUDE.md). It runs a household's library on
one Mac and is watched on a desktop and an iPhone daily; it has never been run
anywhere else, which is the honest measure of how finished it is.

### Getting video in

- **Paste a link, follow a channel, or curate `topics.yaml`.** The catalogue is
  asked by id first, so a link to something already here costs no request.
- **An hourly scan over every source**, plus a **five-minute RSS pass** for
  subscribed channels only — an hour is the whole of how late a followed
  channel's upload can be, and RSS is cheap enough to ask that often.
- **A metadata backfill on a timer**, one thread, 4 s apart, 200 a pass, giving
  up after 15 consecutive failures. YouTube blocks by address, not by endpoint.
- **A download queue with one worker**, `SELECT … FOR UPDATE SKIP LOCKED`,
  cancel that reaches the process, and retries that wait 2 → 10 → 30 minutes
  rather than arguing with a refusal.
- **Videos upstream will not hand over** are recorded as such and never retried
  automatically — members-only, private, removed. A temporary refusal is
  deliberately never recorded as a permanent one.

### Watching

- **It plays before it has downloaded.** Three tiers — the local file, HLS, and
  a stream muxed from YouTube's own adaptive tracks — and the player opens on
  the best one the browser can play, then climbs to the file when it lands, a
  median of thirteen seconds later.
- **Live broadcasts are their own tier**, with the hour of rewind YouTube's own
  window gives, a LIVE button rather than two numbers that are always wrong, and
  a Live chip that is absent when nothing is on air.
- **Two `<video>` layers** with a handover measured against the viewer's own
  playhead, so a climb never lands behind them or seeks a stream that cannot be
  seeked.
- **A ten-band equaliser and four rooms**, both layers through one Web Audio
  graph, per device — an equaliser corrects for the speakers.
- **Subtitles translated in the page** and, optionally, read aloud, through any
  service that speaks OpenAI's API. The translation is written back as a
  selectable track.
- **Picture in picture, fullscreen, a miniplayer that survives navigation**, and
  a watch screen that is a layer over the tab underneath on a phone.

### The feed

- **Heuristic ranking, no ML** — every score explained component by component at
  `GET /api/feed/explain`.
- **A feed mix you set** with three sliders, and a bucket count so you can see
  what each share can actually draw on.
- **Channel rotation**: heat, revival, an ignored penalty, and a diversity rule
  that keeps a channel from taking two slots in a row.
- **Uninvited videos must be in a language the household watches** — learned
  from history, never configured, and off entirely on a young library.
- **Seven ranking constants on a settings screen**, clamped by the ranker rather
  than trusted.

### The library

- **A storage budget and an eviction sweep** — least recently used, unpinned,
  metadata and thumbnail kept, "Removed — press to fetch again".
- **Save is a personal shelf; pinning is a fact about the disk.** One member
  saving a video keeps its bytes for everybody without putting it on anybody
  else's shelf.
- **Search asks YouTube alongside the library**, split into two sections.
- **History, Watch later, playlists**, the last two a read-only mirror of the
  member's YouTube account.

### The household

- **Profiles, not logins** — two to five people on a trusted LAN. Subscriptions,
  history and recommendations are per person; the videos are the household's.
- **A YouTube account per member**, cookies held as a file at mode 0600 and
  never in the database, write-only across the API. Two authentication failures
  retire an account rather than replaying a dead session hourly.

### The app itself

- **English and Tiếng Việt**, per device, with three guard layers that fail the
  build on a string nobody translated.
- **Four services, a gateway and a log viewer** — ConnectRPC and protobuf
  inside, REST only at the edge, one Postgres schema and one role per service.
- **`logview` on :8184** reads every service's log as one page, including the
  browser's own since this release.

### Known limits

- No `identity` service: the gateway reads `X-User-Id` and anything on the LAN
  can claim to be anyone. That is §6b's decision, not an oversight.
- No ABR yet — Phase 2's 720p rendition is not fetched alongside the 1080p one.
- No TV UI, no auto-follow, no native app.
- iOS: HLS never reaches Web Audio, so the equaliser is off for the seconds
  before a download lands, and background playback is impossible from the web.

---

## 0.0.1 — Tiếng Việt

Bản tag đầu tiên. 406 commit, từ 28/07/2026 đến 23/08/2026. Chạy thư viện của
một nhà trên một máy Mac, xem hằng ngày trên desktop và iPhone — và chưa từng
chạy ở đâu khác, đó là thước đo thật cho mức độ hoàn thiện.

- **Nạp video**: dán link, theo dõi kênh, hoặc khai trong `topics.yaml`. Quét
  mỗi giờ, thêm một lượt RSS 5 phút cho kênh đã đăng ký. Hàng chờ tải một luồng,
  huỷ được, thử lại có giãn cách. Video YouTube từ chối đưa được ghi nhận riêng.
- **Xem**: phát trước khi tải xong — file trên đĩa, HLS, hoặc luồng ghép từ
  chính track của YouTube; trung vị 13 giây là có file. Phát được cả buổi phát
  trực tiếp, tua lại được trong cửa sổ một tiếng của YouTube.
- **Âm thanh**: equalizer 10 dải và 4 kiểu phòng, lưu theo từng thiết bị.
- **Phụ đề**: dịch ngay trong trang và đọc thành tiếng, qua bất kỳ dịch vụ nào
  nói được API của OpenAI.
- **Trang chủ**: xếp hạng theo quy tắc, không ML, giải thích được từng thành
  phần điểm. Ba thanh trượt chia trang, có xoay vòng kênh, và lọc theo ngôn ngữ
  mà nhà này thật sự xem — học từ lịch sử chứ không phải cấu hình.
- **Ổ đĩa**: có hạn mức và lượt dọn tự động. Giữ file là chuyện của cả nhà, còn
  Lưu là kệ riêng của từng người.
- **Nhiều người dùng**: hồ sơ riêng chứ không phải đăng nhập. Mỗi người gắn được
  tài khoản YouTube của mình để lấy về kênh đăng ký, video đã thích và playlist.
- **Hai ngôn ngữ**, English và Tiếng Việt, có ba lớp kiểm tra chặn build nếu còn
  chuỗi chưa dịch.

**Chưa có**: ABR, giao diện cho TV, app native. Trên iOS, HLS không đi qua Web
Audio nên equalizer tắt trong lúc chờ tải, và web không phát nền được.
