import { SETTINGS_SECTIONS } from '@/features/settings/application/settings-sections'

const SEARCH_SETTINGS = '/settings/search'

/**
 * Screens that carry their own chrome on a phone.
 *
 * A phone's bottom bar holds the places you move *between* while browsing —
 * Home, Subscriptions, History, Settings. Everything else is somewhere you
 * arrive on purpose, and arriving somewhere on purpose is a screen of its own:
 * no search bar, no tab bar, a back arrow and the name of what you are looking
 * at. That is what a phone does everywhere, and it is the difference between a
 * page you are inside and a page you are passing through.
 *
 * One list, because three things read it and they must not disagree: the shell
 * decides which bars to draw, the player decides where its own bar rests, and
 * the back bar decides what to call the screen. The last time two of those
 * worked it out separately, the miniplayer floated a tab bar's height above the
 * bottom of a channel page.
 *
 * ## Watch later, Playlists and a playlist's own page
 *
 * These were kept out on the reasoning that a bare screen drops the tab bar for
 * a back arrow while a playlist's own page never did — so the parent would lose
 * the navigation while the child kept it, which is the wrong way round.
 *
 * The observation was right and the conclusion was not: the fix is to move the
 * whole chain rather than to hold the top of it back. They sit in the Account
 * group beside the profile and the YouTube connection, and two of four
 * behaving one way while two behave another is a rule nobody can see and
 * everybody has to learn.
 */

/**
 * What the back bar should call each screen, or null where the screen names
 * itself.
 *
 * A channel is the null: `ChannelHeader` already gives the name in large type,
 * and the bar fades its own copy in only once that has scrolled away — which is
 * behaviour the page owns rather than something a table can say.
 */
const TITLES: Array<[test: (path: string) => boolean, title: string | null]> = [
  [(p) => p.startsWith('/channel/'), null],
  [(p) => p === '/saved', 'nav.saved'],
  [(p) => p === '/charts', 'nav.charts'],
  [(p) => p === '/tiktok/saved', 'clips.savedTitle'],
  [(p) => p === '/tiktok/channels', 'clips.followedTitle'],
  // A playlist names itself, like a channel, so the shell draws no bar for it
  // and the page draws its own — see the note above on null.
  [(p) => p.startsWith('/playlist/'), null],
  [(p) => p === '/playlists', 'nav.playlists'],
  [(p) => p === '/watch-later', 'nav.watchLater'],
  // The two halves of "who am I and what is my account doing".
  //
  // These were missing rather than excluded, and the panels prove it: both
  // render `headless`, which means they deliberately draw no heading because
  // the shell was expected to name them — exactly as their four /settings/*
  // siblings do. Without an entry here the shell named nothing, so on a phone
  // both screens were untitled, under a search bar that had nothing to do with
  // them.
  [(p) => p === '/profile', 'nav.profile'],
  [(p) => p === '/account', 'nav.youtubeAccount'],
  // The two screens under Search name themselves: a + or a switch sits beside
  // the name, which the shell's bar has no place for.
  [(p) => p.startsWith(`${SEARCH_SETTINGS}/`), null],
  ...SETTINGS_SECTIONS.map(
    ({ path, label }): [(p: string) => boolean, string] => [(p) => p === path, label],
  ),
]

/**
 * Whether this path is the watch page.
 *
 * A prefix test on '/watch' is the obvious way to write this and is wrong:
 * `'/watch-later'.startsWith('/watch')` is true, so the Watch later page was
 * treated as a playing video — the tab bar went, and on a phone the whole page
 * became a layer over the tab underneath, with the pull-to-dismiss gesture and
 * the miniplayer's spacing to match. It reads as "the menu is hidden" and it is
 * not a styling fault.
 *
 * Named here, beside the other route predicates, so nobody has to rediscover
 * that the route below it starts with the same eight characters.
 */
export function isWatchScreen(pathname: string): boolean {
  return pathname === '/watch' || pathname.startsWith('/watch/')
}

/** Whether this path is clips from edge to edge: on a phone, with the tab bar over them and no top bar. */
export function isClipsStage(pathname: string): boolean {
  return pathname === '/tiktok' || pathname.startsWith('/tiktok/saved/')
}

/** Whether this path is one of those screens. */
export function isBareScreen(pathname: string): boolean {
  return TITLES.some(([test]) => test(pathname))
}

/**
 * The title for the shell's back bar, or null when the screen draws its own.
 *
 * Null for two different reasons that must not be confused: a path with no
 * entry here is not a bare screen at all, while a channel is one that names
 * itself. Callers ask `isBareScreen` first.
 */
export function bareTitle(pathname: string): string | null {
  return TITLES.find(([test]) => test(pathname))?.[1] ?? null
}

/**
 * Where back goes from a screen opened with nothing behind it (a shared link, a
 * reload): the screen it sits under. A Settings screen's parent is Settings, not
 * Home, and what hangs under Search goes back to Search.
 */
export function backFallback(pathname: string): string {
  if (pathname.startsWith(`${SEARCH_SETTINGS}/`)) return SEARCH_SETTINGS
  if (pathname.startsWith('/tiktok/')) return '/tiktok'
  return pathname.startsWith('/settings/') ? '/settings' : '/'
}
