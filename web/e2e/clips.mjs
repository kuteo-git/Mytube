import { chromium } from '@playwright/test'

/**
 * The TikTok page in a real browser: the wheel, the keys, the pointer, fingers,
 * and sound a browser holds back.
 *
 *   node e2e/clips.mjs <base> <profile>
 *
 * Neither has a default: every clip turned to is written down as seen by the
 * profile, so it is run against a clips service and a profile of its own.
 */
const [base, profile] = process.argv.slice(2)
if (!base || !profile) {
  console.error('usage: node e2e/clips.mjs <base> <profile>')
  process.exit(2)
}

const check = (what, passed, saw = '') => {
  console.log(passed ? 'PASS' : 'FAIL', what, passed ? '' : saw)
  if (!passed) process.exitCode = 1
}

const browser = await chromium.launch({ args: ['--mute-audio'] })

async function open(options, path = '/') {
  const context = await browser.newContext(options)
  await context.addInitScript((id) => window.localStorage.setItem('yt-profile-id-v1', id), profile)
  const page = await context.newPage()
  await page.goto(base + path)
  return page
}

const at = (page) =>
  page.evaluate(() => {
    const reel = document.querySelector('[data-testid=clip-reel]')
    return reel.scrollTop / reel.clientHeight
  })
const showing = (page) =>
  page.evaluate(() => {
    const top = document.querySelector('[data-testid=clip-reel]').getBoundingClientRect().top
    const videos = [...document.querySelectorAll('[data-testid=clip-stage] video')]
    const near = videos.find((v) => v.src && Math.abs(v.getBoundingClientRect().top - top) < 40)
    return near && { src: near.src, time: near.currentTime, paused: near.paused, muted: near.muted, fit: getComputedStyle(near).objectFit }
  })
const controls = (page) =>
  page.evaluate(() => getComputedStyle(document.querySelector('[data-testid=clip-stage] [role=slider]')).visibility)

{
  const page = await open({ viewport: { width: 1440, height: 900 } })
  await page.locator('a[href="/tiktok"]:visible').first().click()
  await page.waitForTimeout(2500)
  let clip = await showing(page)
  check('from the menu it plays, with sound', clip && !clip.paused && !clip.muted, JSON.stringify(clip))

  await page.mouse.move(800, 450)
  for (let i = 0; i < 30; i++) {
    await page.mouse.wheel(0, Math.max(2, 120 - i * 5))
    await page.waitForTimeout(16)
  }
  await page.waitForTimeout(1200)
  check('one roll, dying away, is one clip', (await at(page)) === 1, String(await at(page)))

  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  await page.waitForTimeout(1800)
  check('two presses are two clips', (await at(page)) === 3, String(await at(page)))

  const before = (await showing(page)).time
  await page.keyboard.press('ArrowRight')
  await page.waitForTimeout(200)
  const moved = (await showing(page)).time - before
  check('the right arrow goes five seconds', moved > 4.5 && moved < 6, String(moved))

  await page.keyboard.press(' ')
  await page.waitForTimeout(200)
  check('Space pauses', (await showing(page)).paused)
  await page.mouse.click(800, 250)
  await page.waitForTimeout(200)
  check('a press on the clip plays', !(await showing(page)).paused)

  await page.evaluate(() => [...document.querySelectorAll('[data-testid=clip-stage] video')].find((v) => !v.paused).pause())
  await page.waitForTimeout(200)
  await page.keyboard.press(' ')
  await page.waitForTimeout(300)
  check('stopped from outside, one press plays it again', !(await showing(page)).paused)

  const from = await at(page)
  for (let i = 0; i < 20; i++) {
    await page.keyboard.down('ArrowDown')
    await page.waitForTimeout(33)
  }
  await page.keyboard.up('ArrowDown')
  await page.waitForTimeout(1200)
  check('a key held down is one clip', (await at(page)) === from + 1, String(await at(page)))

  const over = await controls(page)
  await page.mouse.move(300, 450)
  await page.waitForTimeout(400)
  check('the seek line is there with the pointer', over === 'visible' && (await controls(page)) === 'hidden')

  clip = await showing(page)
  await page.locator('a[href="/history"]').first().click()
  await page.waitForTimeout(800)
  await page.locator('a[href="/tiktok"]:visible').first().click()
  await page.waitForTimeout(600)
  const again = await showing(page)
  check(
    'come back to, it goes on',
    again?.src === clip.src && Math.abs(again.time - clip.time) < 2.5,
    JSON.stringify([clip, again]),
  )
  await page.context().close()
}

{
  const page = await open({ viewport: { width: 1440, height: 900 } }, '/tiktok')
  await page.waitForTimeout(2500)
  check('by its address it plays muted', (await showing(page))?.muted && !(await showing(page)).paused)
  await page.mouse.click(800, 250)
  await page.waitForTimeout(400)
  const clip = await showing(page)
  check('the first press gives sound, and does not pause', !clip.muted && !clip.paused, JSON.stringify(clip))
  await page.context().close()
}

{
  const page = await open({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })
  await page.locator('a[href="/tiktok"]:visible').first().tap()
  await page.waitForTimeout(1500)
  const cdp = await page.context().newCDPSession(page)
  const touch = (type, ...points) =>
    cdp.send('Input.dispatchTouchEvent', { type, touchPoints: points.map(([x, y, id = 0]) => ({ x, y, id })) })
  // By the touch's own clock, none waited for: a finger whose moves come 50 ms
  // apart, as they do when each is, has stopped to a browser, and turns nothing.
  const swipe = async (from, to) => {
    let seconds = Date.now() / 1000
    const send = (type, touchPoints) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints, timestamp: seconds })
    const sent = [send('touchStart', [{ x: 180, y: from }])]
    for (let i = 1; i <= 20; i++) {
      await page.waitForTimeout(8)
      seconds += 0.008
      sent.push(send('touchMove', [{ x: 180, y: from + ((to - from) * i) / 20 }]))
    }
    sent.push(send('touchEnd', []))
    await Promise.all(sent)
    await page.waitForTimeout(900)
  }

  await swipe(600, 250)
  check('a swipe up is one clip', (await at(page)) === 1, String(await at(page)))
  check('and leaves nothing over it', (await controls(page)) === 'hidden')
  await swipe(300, 650)
  check('a swipe down goes back', (await at(page)) === 0)
  check('and brings the controls', (await controls(page)) === 'visible')
  await page.waitForTimeout(5200)
  check('which go by themselves', (await controls(page)) === 'hidden')

  const fit = async (from, to) => {
    await touch('touchStart', [195 - from, 400, 0], [195 + from, 400, 1])
    for (let i = 1; i <= 8; i++) {
      const half = from + ((to - from) * i) / 8
      await touch('touchMove', [195 - half, 400, 0], [195 + half, 400, 1])
      await page.waitForTimeout(16)
    }
    await touch('touchEnd')
    await page.waitForTimeout(300)
    return page.evaluate(() => window.localStorage.getItem('yt-clips-fill-v1'))
  }
  check('two fingers in show it whole', (await fit(100, 30)) === 'whole')
  check('and out fill the glass', (await fit(30, 100)) === 'fill')
  check('without turning it', (await at(page)) === 0)
  await page.context().close()
}

await browser.close()
