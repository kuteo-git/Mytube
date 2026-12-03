const GAP = 8

/**
 * How far above the viewport's bottom the cast mini bar sits.
 *
 * On a phone the bottom chrome it must clear — the tab bar and the full-width
 * miniplayer bar — spans the whole width, so the centred mini bar is lifted by
 * the page's reserved bottom. On a wider screen the miniplayer is a corner
 * window off to the side and there is no bottom bar, so lifting the centred bar
 * by that height would strand it in the middle of the page; it sits at the
 * bottom instead.
 */
export function castBarBottomOffset(isMobile: boolean, reservedBottom: number | undefined): number {
  return isMobile ? (reservedBottom ?? 0) + GAP : GAP
}
