// What jsdom doesn't have: layout, focus, the top layer, colours. Checks the
// demo in Chromium: `npm run build && npm run test:browser`. CHROMIUM_PATH is
// its executable; SHOTS a folder for pictures of every page.
import assert from 'node:assert/strict'
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { homedir } from 'node:os'
import { join } from 'node:path'
import { chromium } from 'playwright-core'
import { preview } from 'vite'

const cache = join(homedir(), '.cache/ms-playwright')
const found = existsSync(cache) ? readdirSync(cache).filter((d) => d.startsWith('chromium_headless_shell')).map((d) => join(cache, d, 'chrome-headless-shell-linux64/chrome-headless-shell')).findLast(existsSync) : undefined
const executablePath = process.env.CHROMIUM_PATH ?? found
const server = await preview({ preview: { port: 0 }, logLevel: 'error' })
const base = server.resolvedUrls.local[0].replace(/\/$/, '')
// With scrollbars that take room, as on most desktops.
const browser = await chromium.launch({ executablePath, ignoreDefaultArgs: ['--hide-scrollbars'] })
const axe = readFileSync('node_modules/axe-core/axe.min.js', 'utf8')

const pages = ['/', '/forms', '/overlays', '/messages', '/content', '/tables', '/charts', '/frame']
const themes = readdirSync('demo/themes').map((file) => file.replace('.css', ''))
const css = Object.fromEntries(themes.map((name) => [name, readFileSync(`demo/themes/${name}.css`, 'utf8')]))
const problems = []
const say = (text) => { problems.push(text) }

async function open(path, { theme = 'tegel', mode = 'light', width = 1280, height = 900, touch = false } = {}) {
  const context = await browser.newContext({ viewport: { width, height }, colorScheme: mode, hasTouch: touch, isMobile: touch, reducedMotion: 'reduce' })
  const page = await context.newPage()
  page.setDefaultTimeout(5000)
  page.on('pageerror', (e) => say(`${path}: ${e.message}`))
  page.on('console', (m) => { if (['error', 'warning'].includes(m.type()) && !m.text().includes('no-such-picture') && !m.location().url.includes('no-such-picture')) say(`${path}: ${m.text()}`) })
  await page.addInitScript(([theme, css]) => { sessionStorage.setItem('demo-theme', theme); sessionStorage.setItem('demo-css', css) }, [theme, css[theme]])
  await page.goto(base + path)
  await page.waitForTimeout(150)
  return page
}
async function check(page, what) {
  await page.evaluate(axe)
  const { violations } = await page.evaluate(() => window.axe.run(document, { runOnly: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa', 'best-practice'], iframes: false }))
  for (const v of violations) for (const node of v.nodes.slice(0, 4)) say(`${what}: ${v.id}: ${node.target.join(' ')} ${(node.any[0] ?? node.all[0] ?? node.none[0])?.message ?? ''}`)
}
// The edge of a field or a checkbox is all that shows where it is, and axe doesn't look at it.
async function edges(page, what) {
  const contrast = await page.evaluate(() => {
    const light = (name) => {
      const canvas = Object.assign(document.createElement('canvas'), { width: 1, height: 1 }).getContext('2d')
      const probe = document.body.appendChild(Object.assign(document.createElement('i'), { style: `color: var(${name})` }))
      canvas.fillStyle = getComputedStyle(probe).color
      probe.remove()
      canvas.fillRect(0, 0, 1, 1)
      const [r, g, b] = [...canvas.getImageData(0, 0, 1, 1).data].map((v) => (v / 255 <= 0.04045 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4))
      return 0.2126 * r + 0.7152 * g + 0.0722 * b
    }
    const [a, b] = [light('--line-strong'), light('--surface')].sort((x, y) => y - x)
    return (a + 0.05) / (b + 0.05)
  })
  if (contrast < 3) say(`${what}: --line-strong has a contrast of ${contrast.toFixed(2)} to --surface, 3 is the least`)
}
const pool = async (jobs, size = 6) => { await Promise.all(Array.from({ length: size }, async () => { for (let job; (job = jobs.shift());) await job() })) }

// Every page, in every theme, light and dark: accessible, with enough contrast, and not wider than the window.
const jobs = []
for (const theme of themes) for (const mode of ['light', 'dark']) for (const path of pages) for (const width of theme === 'tegel' ? [1280, 360] : [1280]) {
  jobs.push(async () => {
    const page = await open(path, { theme, mode, width, touch: width < 500 })
    const what = `${path} ${theme} ${mode} ${width}`
    await check(page, what)
    if (path === '/forms') await edges(page, what)
    const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    if (over > 0) say(`${what}: ${over}px too wide`)
    if (process.env.SHOTS) await page.screenshot({ path: join(process.env.SHOTS, `${path.slice(1) || 'actions'}-${theme}-${mode}-${width}.png`), fullPage: true })
    await page.context().close()
  })
}
await pool(jobs)

const test = async (name, run) => { try { await run() } catch (e) { say(`${name}: ${e.message.split('\n').slice(0, 6).join(' | ')}`) } }
const focused = (page) => page.evaluate(() => document.activeElement?.getAttribute('aria-label') ?? document.activeElement?.textContent?.trim())
const inside = async (page, locator) => {
  const box = await locator.boundingBox()
  const view = page.viewportSize()
  assert.ok(box && box.x >= 0 && box.y >= 0 && box.x + box.width <= view.width + 1 && box.y + box.height <= view.height + 1, `inside the window: ${JSON.stringify(box)}`)
}

await Promise.all([
  test('moving between pages', async () => {
    const page = await open('/tables')
    let documents = 0
    page.on('request', (r) => { if (r.isNavigationRequest()) documents++ })
    const heading = (name) => page.getByRole('heading', { name, level: 1 }).waitFor()
    const at = () => page.evaluate(() => Math.round(scrollY))
    await page.evaluate(() => scrollTo(0, 900))
    await page.getByRole('navigation').getByRole('link', { name: 'Charts' }).click()
    await heading('Charts')
    await page.waitForFunction(() => scrollY === 0)
    await page.goBack()
    await heading('Tables and lists')
    await page.waitForTimeout(300)
    assert.ok(Math.abs(await at() - 900) <= 2, `Back returns to the same place: ${await at()}`)
    assert.equal(documents, 0, 'without loading the document again')
    // Not one of the pages: left to the server, which answers with the app.
    await page.evaluate(() => { document.querySelector('nav a').href = '/nowhere' })
    await page.getByRole('navigation').getByRole('link').first().click()
    await page.getByText('There is no page at this address').waitFor()
    assert.equal(documents, 1)
    await page.getByRole('link', { name: 'Go to the start page' }).click()
    await heading('Actions')
    assert.equal(documents, 1)
  }),
  test('moving between pages in a browser without the Navigation API', async () => {
    const page = await open('/')
    await page.addInitScript(() => { delete Window.prototype.navigation; delete window.navigation })
    await page.reload()
    assert.equal(await page.evaluate(() => 'navigation' in window), false)
    await page.getByRole('navigation').getByRole('link', { name: 'Charts' }).click()
    await page.getByRole('heading', { name: 'Charts', level: 1 }).waitFor()
    await page.goBack()
    await page.getByRole('heading', { name: 'Actions', level: 1 }).waitFor()
  }),
  test('signing in', async () => {
    await Promise.all(['both', 'first', 'provider'].flatMap((show) => [[1280, 'light'], [360, 'dark']].map(async ([width, mode]) => {
      const page = await open(`/shell.html?signin=${show}`, { width, mode, touch: width < 500 })
      await check(page, `sign-in ${show} ${width}`)
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'not too wide')
      if (show === 'provider') return
      await page.getByLabel('Username').fill('tove')
      await page.getByLabel('Password').fill('long enough')
      await page.keyboard.press('Enter')
      await page.getByRole('alert').getByText('Nobody can sign in').waitFor()
      await check(page, `sign-in failed ${show} ${width}`)
    })))
  }),
  test('messages are above a bar at the bottom', async () => {
    const page = await open('/forms')
    const lift = () => page.evaluate(() => getComputedStyle(document.querySelector('.ui-toasts')).bottom)
    const before = parseFloat(await lift())
    await page.getByRole('region', { name: 'SaveBar' }).getByRole('textbox').first().fill('changed')
    const bar = await page.locator('.ui-bulk').boundingBox()
    assert.ok(parseFloat(await lift()) >= before + bar.height, 'above it')
    await page.getByRole('button', { name: 'Undo changes' }).click()
    assert.equal(parseFloat(await lift()), before)
  }),
  test('folder picker', async () => {
    for (const width of [1280, 360]) {
      const page = await open('/overlays', { width })
      await page.getByRole('button', { name: 'Choose a folder', exact: true }).click()
      const dialog = page.getByRole('dialog', { name: 'Choose a folder' })
      assert.equal(await focused(page), 'Filter these folders')
      await dialog.getByRole('button', { name: 'Books', exact: true }).click()
      assert.equal(await focused(page), 'Filter these folders', 'the focus stays in the dialog')
      await inside(page, dialog)
      await check(page, `folder picker ${width}`)
      await dialog.getByRole('button', { name: 'Choose Books' }).click()
      await page.getByText('/media/Books', { exact: true }).waitFor()
      assert.equal(await focused(page), 'Choose a folder')
    }
  }),
  test('radio buttons without a choice look empty', async () => {
    const page = await open('/forms')
    const radios = page.locator('main .ui-check input[type="radio"]')
    const name = await radios.first().getAttribute('name')
    // Filled, the border has the same colour.
    const filled = await page.locator(`input[name="${name}"]`).evaluateAll((all) => { for (const radio of all) radio.checked = false; return all.map((radio) => getComputedStyle(radio).borderColor === getComputedStyle(radio).backgroundColor) })
    assert.ok(filled.length > 1 && !filled.includes(true))
  }),
  test('one theme.css changes everything', async () => {
    const page = await open('/')
    const button = page.locator('main').getByRole('button', { name: 'Save', exact: true })
    const look = () => button.evaluate((b) => { const s = getComputedStyle(b); return [s.backgroundColor, s.borderRadius, s.fontSize] })
    const before = await look()
    await page.locator('.theme select').selectOption('card-collector')
    const after = await look()
    for (const i of [0, 1, 2]) assert.notEqual(after[i], before[i])
    await page.getByRole('button', { name: 'Edit theme.css' }).click()
    await page.getByLabel('theme.css', { exact: true }).fill(':root { --accent: rgb(1, 2, 3); }')
    assert.equal((await look())[0], 'rgb(1, 2, 3)')
  }),
  test('menu', async () => {
    const page = await open('/')
    const button = page.getByRole('button', { name: 'New', exact: true })
    await button.click()
    await page.getByRole('menu').waitFor()
    await check(page, 'menu')
    assert.match(await focused(page), /^List/)
    await page.keyboard.press('Escape')
    assert.equal(await page.getByRole('menu').count(), 0)
    assert.equal(await focused(page), 'New')
    await button.click()
    await button.click()
    assert.equal(await page.getByRole('menu').count(), 0, 'a second press closes it')
    await button.click()
    await page.mouse.click(700, 850)
    assert.equal(await page.getByRole('menu').count(), 0, 'a press outside closes it')
  }),
  test('a dialog is as high as it needs and the window allows', async () => {
    for (const height of [600, 1000, 1600]) {
      const page = await open('/overlays', { height })
      await page.getByRole('button', { name: 'Open', exact: true }).click()
      const small = page.getByRole('dialog', { name: 'About this book' })
      assert.ok((await small.boundingBox()).height < 400, `no higher than it needs at ${height}`)
      await page.keyboard.press('Escape')
      const measure = (dialog) => dialog.evaluate((e) => { const body = e.querySelector('.ui-dialog-body'); return { height: e.offsetHeight, scrolls: body.scrollHeight > body.clientHeight + 1, needs: e.offsetHeight + body.scrollHeight - body.clientHeight } })
      await page.getByRole('button', { name: 'Large, with long content' }).click()
      const large = await measure(page.getByRole('dialog', { name: 'Terms' }))
      assert.ok(Math.abs(large.height - Math.min(height - 24, large.needs)) <= 1, `all of the window at ${height}: ${JSON.stringify(large)}`)
      await page.keyboard.press('Escape')
      await page.getByRole('button', { name: 'Choose a folder', exact: true }).click()
      const picker = page.getByRole('dialog', { name: 'Choose a folder' })
      await picker.getByRole('button', { name: 'Archive', exact: true }).click()
      await picker.getByRole('button', { name: '1966', exact: true }).waitFor()
      const long = await measure(picker)
      assert.ok(Math.abs(long.height - (height - 24)) <= 1 && !long.scrolls, `the list has the room that is left at ${height}: ${JSON.stringify(long)}`)
      await page.context().close()
    }
  }),
  test('the page stays put when a scrollbar comes or goes, and behind a dialog', async () => {
    const page = await open('/overlays')
    const place = () => page.evaluate(() => { const { left, width } = document.querySelector('main').getBoundingClientRect(); return [left, width] })
    const long = await place()
    assert.ok(await page.evaluate(() => document.documentElement.scrollHeight > innerHeight + 100))
    const hide = await page.addStyleTag({ content: 'main > * { display: none !important }' })
    assert.ok(await page.evaluate(() => document.documentElement.scrollHeight <= innerHeight))
    assert.deepEqual(await place(), long, 'on a page that fits')
    await hide.evaluate((e) => e.remove())
    await page.getByRole('button', { name: 'Open', exact: true }).click()
    assert.deepEqual(await place(), long, 'behind a dialog')
    const at = await page.evaluate(() => scrollY)
    await page.mouse.move(20, 450)
    await page.mouse.wheel(0, 300)
    await page.waitForTimeout(150)
    assert.equal(await page.evaluate(() => scrollY), at, 'it does not scroll behind a dialog')
    await page.context().close()
  }),
  test('dialogs and what is inside them', async () => {
    const page = await open('/overlays')
    await page.getByRole('button', { name: 'Open', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: 'About this book' })
    await dialog.waitFor()
    await check(page, 'dialog')
    await dialog.getByRole('button', { name: 'A menu inside' }).click()
    await inside(page, page.getByRole('menu'))
    await page.getByRole('menuitem', { name: 'Two' }).click({ trial: true })
    await page.keyboard.press('Escape')
    assert.equal(await page.getByRole('menu').count(), 0)
    assert.equal(await dialog.count(), 1, 'Escape closes the menu first')
    const author = dialog.getByRole('combobox')
    await author.click()
    await page.getByRole('option', { name: 'Tove Jansson' }).click({ trial: true })
    await page.keyboard.press('Escape')
    assert.equal(await page.locator('.ui-list-pop').count(), 0)
    assert.equal(await dialog.count(), 1, 'Escape closes the list first')
    await dialog.getByRole('button', { name: 'Another dialog' }).click()
    await page.keyboard.press('Escape')
    assert.equal(await page.getByRole('dialog', { name: 'On top' }).count(), 0)
    assert.equal(await focused(page), 'Another dialog')
    await page.keyboard.press('Escape')
    assert.equal(await page.getByRole('dialog').count(), 0)
    assert.equal(await focused(page), 'Open', 'the focus goes back')
  }),
  test('a dialog that asks', async () => {
    const page = await open('/overlays')
    await page.getByRole('button', { name: 'Asks before it closes' }).click()
    await page.getByLabel('Write something').fill('x')
    for (let i = 0; i < 3; i++) {
      await page.keyboard.press('Escape')
      await page.getByRole('dialog', { name: 'Drop the note?' }).waitFor()
      assert.equal(await focused(page), 'Cancel')
      await page.keyboard.press('Escape')
      await page.getByRole('dialog', { name: 'Drop the note?' }).waitFor({ state: 'detached' })
      assert.equal(await page.getByLabel('Write something').inputValue(), 'x')
    }
    await page.keyboard.press('Escape')
    await page.getByRole('button', { name: 'Drop', exact: true }).click()
    await page.getByRole('dialog').first().waitFor({ state: 'detached' })
  }),
  test('a long dialog on a phone', async () => {
    const page = await open('/overlays', { width: 360, height: 640, touch: true })
    await page.getByRole('button', { name: 'Large, with long content' }).click()
    const dialog = page.getByRole('dialog', { name: 'Terms' })
    await inside(page, dialog)
    await inside(page, dialog.getByRole('button', { name: 'Close' }).last())
    await dialog.getByText('25. The heading').scrollIntoViewIfNeeded()
    await inside(page, dialog.getByRole('button', { name: 'Close' }).first())
  }),
  test('form dialog and toast', async () => {
    const page = await open('/overlays')
    await page.getByRole('button', { name: 'New list' }).click()
    await page.keyboard.type('Books')
    await page.keyboard.press('Enter')
    await page.getByRole('alert').getByText('There is a list').waitFor()
    await page.keyboard.type(' 2')
    await page.keyboard.press('Enter')
    await page.getByRole('status').getByText('Created Books 2').waitFor()
    await inside(page, page.getByText('Created Books 2'))
    await check(page, 'toast')
    await page.getByRole('button', { name: 'Dismiss' }).click()
    assert.equal(await page.getByText('Created Books 2').count(), 0)
  }),
  test('tooltip', async () => {
    const page = await open('/overlays')
    const download = page.getByRole('button', { name: 'Download' })
    await download.hover()
    const tip = page.locator('.ui-tip-text')
    await tip.waitFor()
    await inside(page, tip)
    const box = await tip.boundingBox()
    await page.mouse.move(box.x + 5, box.y + 5, { steps: 8 })
    assert.equal(await tip.count(), 1, 'the pointer can go over to it')
    await page.keyboard.press('Escape')
    assert.equal(await tip.count(), 0)
    await page.mouse.move(0, 0)
    await page.getByRole('button', { name: 'With something to press' }).focus()
    // The button for its code is between them.
    await page.keyboard.press('Tab')
    await page.keyboard.press('Tab')
    await tip.waitFor()
  }),
  test('combobox in the page', async () => {
    const page = await open('/forms', { height: 500 })
    const author = page.getByRole('combobox', { name: 'Author' })
    await author.scrollIntoViewIfNeeded()
    await author.click()
    const list = page.locator('.ui-list-pop')
    await inside(page, list)
    await check(page, 'combobox')
    const [field, pop] = [await author.boundingBox(), await list.boundingBox()]
    assert.ok(Math.abs(field.x - pop.x) < 2 && pop.width >= field.width - 1, 'as wide as the field')
    await page.mouse.wheel(0, 60)
    await page.waitForTimeout(200)
    const [field2, pop2] = [await author.boundingBox(), await list.boundingBox()]
    assert.ok(Math.abs(Math.min(Math.abs(pop2.y - field2.y - field2.height), Math.abs(field2.y - pop2.y - pop2.height)) - 4) < 2, 'follows the field when the page scrolls')
    await page.getByRole('option', { name: /Terry/ }).click()
    assert.equal(await author.inputValue(), 'Terry Pratchett')
    const city = page.getByRole('combobox', { name: 'City' })
    await city.fill('mal')
    await page.getByRole('option', { name: 'Malmö' }).waitFor({ timeout: 1500 }).catch(() => {})
    await city.fill('x')
    await page.getByText('The search didn’t work').waitFor()
  }),
  test('table on a phone and its menu for sorting', async () => {
    const page = await open('/tables', { width: 360, height: 700, touch: true })
    const table = page.getByRole('table', { name: 'Books' })
    await page.getByRole('button', { name: 'Sort by' }).click()
    await page.getByRole('menuitem', { name: 'Pages' }).click()
    assert.match(await table.locator('tbody tr').first().innerText(), /Middlemarch/)
    const [opens, box] = [await table.getByRole('button', { name: 'Details of Middlemarch' }).boundingBox(), await table.boundingBox()]
    assert.ok(opens.x + opens.width <= box.x + box.width, 'the button that opens a row is not cut off')
    await table.getByRole('checkbox', { name: 'Select Middlemarch' }).check()
    await inside(page, page.getByRole('group', { name: 'Actions for the selected' }))
  }),
  test('all of a row is its link, except what else can be pressed in it', async () => {
    for (const width of [1280, 360]) {
      const page = await open('/tables', { width, height: 800 })
      const row = page.getByRole('table', { name: 'Lists' }).locator('tbody tr').first()
      await row.getByRole('button', { name: 'Rename' }).click()
      assert.match(page.url(), /tables$/)
      const box = await row.boundingBox()
      await page.mouse.click(box.x + box.width / 2, box.y + box.height - 4)
      await page.getByRole('heading', { name: 'Content', level: 1 }).waitFor()
    }
  }),
  test('a toast with something to press', async () => {
   for (const theme of themes) {
    const page = await open('/overlays', { theme })
    await page.getByRole('button', { name: 'With something to press' }).click()
    const toast = page.locator('.ui-toasts .ui-notice')
    const middle = (box) => box.y + box.height / 2
    const all = await toast.boundingBox()
    for (const part of [toast.getByText('Moved to the bin'), toast.getByRole('button', { name: 'Undo' }), toast.getByRole('button', { name: 'Dismiss' }), toast.locator('> svg')]) {
      assert.ok(Math.abs(middle(await part.boundingBox()) - middle(all)) <= 1, `in the middle in ${theme}`)
    }
    await page.goto(base + '/messages')
    const notice = page.locator('.ui-notice', { hasText: 'Not saved' })
    const [cross, first] = [await notice.getByRole('button').boundingBox(), await notice.locator('.ui-notice-title').boundingBox()]
    assert.ok(Math.abs(middle(cross) - middle(first)) <= 1, `the cross of a notice is beside its first line in ${theme}`)
   }
  }),
  test('the checkboxes of a table', async () => {
    const page = await open('/tables')
    const table = page.getByRole('table', { name: 'Books' })
    const boxes = table.getByRole('checkbox')
    await table.scrollIntoViewIfNeeded()
    const [head, row] = [await boxes.nth(0).boundingBox(), await boxes.nth(1).boundingBox()]
    assert.deepEqual([head.x, head.width], [row.x, row.width], 'under each other')
    const left = (cell) => cell.evaluate((td) => { const r = document.createRange(); r.selectNodeContents(td); return r.getBoundingClientRect().left })
    assert.ok(Math.abs(await left(table.locator('thead th').nth(1).locator('button')) - await left(table.locator('tbody td').nth(1))) < 1, 'the heading is above its column')
    for (const [cell, box] of [[table.locator('tbody td').first(), boxes.nth(1)], [table.locator('thead th').first(), boxes.nth(0)]]) {
      for (const corner of [(b) => [b.x + 2, b.y + 2], (b) => [b.x + b.width - 2, b.y + b.height - 2]]) {
        const before = await box.isChecked()
        await page.mouse.click(...corner(await cell.boundingBox()))
        assert.equal(await box.isChecked(), !before, 'all of the cell selects')
      }
    }
  }),
  test('a long hint in the palette leaves room for what it is about', async () => {
    const page = await open('/frame', { width: 360, height: 700, touch: true })
    await page.getByRole('button', { name: 'Search everything' }).click()
    const hit = page.getByRole('option', { name: /The left hand/ })
    await hit.waitFor()
    const [label, hint] = [await hit.getByText('The left hand of darkness').boundingBox(), await hit.locator('.ui-item-hint').boundingBox()]
    assert.ok(hint.y >= label.y + label.height - 1, 'the hint is below')
    assert.ok(label.height < 30, 'the label is on one line')
  }),
  test('a wide table', async () => {
    for (const theme of themes) for (const width of theme === 'tegel' ? [1280, 390] : [1280]) {
      const page = await open('/tables', { width, height: 700, theme })
      const at = `in ${theme} at ${width}`
      const table = page.getByRole('table', { name: 'Editions' })
      const near = (a, b, what) => assert.ok(Math.abs(a - b) <= 1, `${what} ${at}: ${a} and ${b}`)
      await table.locator('tbody tr').nth(8).evaluate((row) => window.scrollTo(0, row.getBoundingClientRect().top + scrollY - 200))
      const measure = () => page.evaluate(() => {
        const box = (e) => { const { x, y, width, height, bottom } = e.getBoundingClientRect(); return { x, y, width, height, bottom } }
        const all = document.querySelector('table[aria-label="Editions"]')
        const [copy] = all.closest('.ui-table-wide').children
        return { copy: [...copy.querySelectorAll('th')].map(box), real: [...all.querySelectorAll('th')].map(box), row: [...all.querySelectorAll('tbody tr')[8].cells].map(box), bar: box(document.querySelector('.ui-shell-bar')), more: all.parentElement.scrollWidth - all.parentElement.clientWidth, check: box(all.querySelector('tbody .ui-check input')), cell: box(all.querySelector('tbody td')) }
      })
      const before = await measure()
      near(before.copy[0].y, before.bar.bottom, 'the headings are below the top bar')
      assert.ok(before.check.x + before.check.width < before.cell.x + before.cell.width, `the checkbox fits ${at}`)
      const bar = page.getByRole('scrollbar', { name: 'Scroll the table sideways' })
      const track = await bar.boundingBox()
      assert.ok(track.y + track.height <= 700 && track.y > 670, `the scrollbar is at the bottom of the window ${at}`)
      await page.mouse.move(track.x + 10, track.y + 6)
      await page.mouse.down()
      await page.mouse.move(track.x + track.width, track.y + 6, { steps: 4 })
      await page.mouse.up()
      await page.waitForTimeout(100)
      const after = await measure()
      near(before.row[2].x - after.row[2].x, before.more, 'dragging reaches the last column')
      near(before.row[1].x - after.row[1].x, width < 768 ? before.more : 0, 'the first column stays, but not on a phone')
      after.copy.forEach((cell, i) => { near(cell.x, after.real[i].x, `heading ${i}`); near(cell.width, after.real[i].width, `the width of heading ${i}`) })
      if (process.env.SHOTS) await page.screenshot({ path: join(process.env.SHOTS, `wide-${theme}-${width}.png`) })
      if (width > 500) {
        await page.mouse.click(after.copy[0].x + 10, after.copy[0].y + 10)
        assert.equal(await table.getByRole('checkbox', { checked: true }).count(), 31, `the headings that stay select all ${at}`)
        await page.mouse.click(after.row[1].x + 40, after.row[1].y + 10)
        await page.getByRole('heading', { name: 'Content', level: 1 }).waitFor()
      }
      await page.context().close()
    }
  }),
  test('sorting by hand', async () => {
    const page = await open('/tables')
    const rows = page.locator('.ui-sortable > li')
    await rows.first().scrollIntoViewIfNeeded()
    const from = await page.getByRole('button', { name: 'Move A Wizard' }).boundingBox()
    const to = await rows.nth(2).boundingBox()
    await page.mouse.move(from.x + 8, from.y + 8)
    await page.mouse.down()
    await page.mouse.move(from.x + 8, to.y + to.height / 2 + 6, { steps: 10 })
    await page.mouse.up()
    assert.match(await rows.nth(2).innerText(), /Wizard/)
  }),
  test('cards of a board', async () => {
    const page = await open('/tables')
    const card = page.getByRole('link', { name: 'Emma Jane Austen' })
    await card.scrollIntoViewIfNeeded()
    await card.dragTo(page.getByRole('list', { name: /^Read / }), { targetPosition: { x: 40, y: 40 } })
    assert.equal(await page.getByRole('list', { name: /^Read / }).getByRole('link').count(), 1)
    await page.getByRole('link', { name: 'Persuasion Jane Austen' }).dragTo(page.getByText('Give away'))
    await page.getByText('Persuasion was given away').waitFor()
    await page.getByText('By author').click()
    await page.getByRole('button', { name: /^Bram Stoker/ }).click()
    assert.equal(await page.getByRole('link', { name: /Dracula/ }).count(), 0)
  }),
  test('a panel beside the page, and over it on a phone', async () => {
    for (const width of [1280, 360]) {
      const page = await open('/overlays', { width, touch: width < 500 })
      await page.getByRole('button', { name: 'Emma' }).click()
      const panel = page.getByRole('dialog', { name: 'Emma' })
      await check(page, `panel ${width}`)
      assert.equal(await panel.evaluate((dialog) => dialog.matches(':modal')), width < 500, `${width}: over the page`)
      if (width > 500) {
        await page.getByRole('button', { name: 'Dracula' }).click()
        await page.getByRole('dialog', { name: 'Dracula' }).getByText('Bram Stoker').waitFor()
      }
      await page.getByRole('dialog').focus()
      await page.keyboard.press('Escape')
      assert.equal(await page.getByRole('dialog').count(), 0)
    }
  }),
  test('drawer of the frame on a phone', async () => {
    const page = await open('/forms', { width: 360, height: 700, touch: true })
    await page.getByRole('button', { name: 'Menu', exact: true }).click()
    const drawer = page.getByRole('dialog', { name: 'Menu' })
    await check(page, 'drawer')
    await drawer.getByRole('link', { name: 'Charts' }).click()
    await page.getByRole('heading', { name: 'Charts', level: 1 }).waitFor()
    assert.equal(await drawer.count(), 0)
  }),
  test('search in the top bar', async () => {
    for (const nav of ['side', 'top']) for (const width of [1280, 360]) {
      const page = await open(`/shell.html?nav=${nav}`, { width, touch: width < 500 })
      await check(page, `shell ${nav} ${width}`)
      const search = page.getByRole('banner').getByRole('searchbox')
      await inside(page, search)
      const box = await search.boundingBox()
      assert.ok(box.width >= 200, `${nav} ${width}: room to type: ${box.width}`)
      await inside(page, page.getByRole('banner').getByRole('img', { name: 'Tove Jansson' }))
      await search.fill('book 12')
      await page.getByText('Book 3', { exact: true }).waitFor({ state: 'detached' })
      assert.equal(await page.getByText('Book 12', { exact: true }).count(), 1)
      if (process.env.SHOTS) await page.screenshot({ path: join(process.env.SHOTS, `shell-${nav}-${width}.png`) })
    }
  }),
  test('search palette', async () => {
    const page = await open('/')
    await page.keyboard.press('Control+k')
    await page.keyboard.type('pager')
    await page.getByRole('option', { name: 'Pager' }).waitFor()
    await check(page, 'palette')
    await page.keyboard.press('Enter')
    await page.waitForURL('**/tables#Pager')
    await page.getByRole('heading', { name: 'Pager', exact: true }).waitFor()
    assert.equal(await page.getByRole('dialog').count(), 0)
  }),
  test('chart', async () => {
    const page = await open('/charts')
    await page.locator('.ui-chart-band').nth(3).hover()
    await page.locator('.ui-chart-tip').getByText('4 November').waitFor()
    for (const n of [0, 29]) {
      await page.locator('.ui-chart-band').nth(n).hover()
      const [tip, plot] = [await page.locator('.ui-chart-tip').boundingBox(), await page.locator('.ui-chart-area').first().boundingBox()]
      assert.ok(tip.x >= plot.x - 1 && tip.x + tip.width <= plot.x + plot.width + 1, 'the tip stays over the chart')
    }
    await page.getByRole('button', { name: 'Show as table' }).first().click()
    // Nothing on the page is half behind the bar at the top.
    await page.evaluate(() => scrollTo(0, 0))
    await check(page, 'chart as table')
  }),
  test('the width of a page', async () => {
    const box = async (page, selector) => { const { x, width } = await page.locator(selector).first().boundingBox(); return { x: Math.round(x), width: Math.round(width) } }
    for (const [nav, side, gap] of [['side', 248, 32], ['top', 0, 16]]) {
      const all = { x: side + gap, width: 2560 - side - 2 * gap }
      // Beside a menu a page starts where the search does; under one it is in the middle.
      const normal = { x: nav === 'side' ? side + gap : (2560 - 1536) / 2 + gap, width: 1536 - 2 * gap }
      for (const [full, head, card] of [['', normal, normal], ['page', all, all], ['part', normal, all]]) {
        const page = await open(`/shell.html?nav=${nav}&full=${full}`, { width: 2560 })
        // The strip for the scrollbar isn't the page's.
        const bar = await page.evaluate(() => innerWidth - document.documentElement.clientWidth)
        const less = (at) => (at === all ? { x: at.x, width: at.width - bar } : { x: nav === 'side' ? at.x : Math.round(at.x - bar / 2), width: at.width })
        for (const [selector, want] of [['.ui-page-head', head], ['.ui-card', card]]) {
          const got = await box(page, selector)
          assert.ok(Math.abs(got.x - less(want).x) <= 1 && Math.abs(got.width - less(want).width) <= 1, `${nav} ${full} ${selector}: ${JSON.stringify(got)}, not ${JSON.stringify(less(want))}`)
        }
      }
      // On a phone there is nothing to centre.
      const phone = await open(`/shell.html?nav=${nav}&full=part`, { width: 360, touch: true })
      assert.equal((await box(phone, '.ui-page-head')).x, 16)
    }
  }),
  test('a button in a message stays on one line', async () => {
    const page = await open('/messages', { width: 360 })
    const box = await page.locator('.ui-notice').getByRole('button', { name: 'Copy' }).boundingBox()
    assert.ok(box.width > box.height * 1.5, `${box.width} by ${box.height}`)
  }),
  test('the reader’s choice of theme, and Swedish', async () => {
    const page = await open('/overlays', { mode: 'dark' })
    const bg = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor)
    const dark = await bg()
    await page.getByRole('radio', { name: 'Light' }).check({ force: true })
    assert.notEqual(await bg(), dark)
    await page.getByRole('radio', { name: 'Svenska' }).check({ force: true })
    await page.getByRole('button', { name: 'Open', exact: true }).click()
    await page.getByRole('button', { name: 'Stäng' }).waitFor()
  }),
])

await browser.close()
await server.close()
const seen = [...new Set(problems)]
if (seen.length) { console.error(seen.join('\n')); console.error(`${seen.length} problems`) } else console.log('ok')
process.exit(seen.length ? 1 : 0)
