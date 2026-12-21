import { readFileSync } from 'node:fs'
import path from 'node:path'
import { globSync } from 'node:fs'
import { describe, expect, it } from 'vitest'

// Every text field wears `.field` (index.css): a hairline, red when pointed at
// or typed in. Each field once wrote its own focus colour, and they drifted to
// red, the focus ring's blue and grey, so a field drawn its own way again is
// refused here: focus and hover belong to the class.
const root = path.resolve(__dirname, '../..')
const sources = globSync('**/*.tsx', { cwd: root }).filter((f) => !f.includes('.test.'))
const ownFocus = /\b(?:focus|focus-within|focus-visible):(?:ring|border)-/

describe('text fields', () => {
  it('draw no focus line of their own', () => {
    const offenders = sources.flatMap((file) =>
      readFileSync(path.join(root, file), 'utf8')
        .split('\n')
        .map((line, i) => ({ file, line: i + 1, text: line }))
        .filter(({ text }) => ownFocus.test(text) && !text.trim().startsWith('//')),
    )
    expect(offenders.map((o) => `${o.file}:${o.line}`)).toEqual([])
  })

  it('the class draws the line red when pointed at and when typed in', () => {
    const css = readFileSync(path.join(root, 'index.css'), 'utf8')
    const rule = css.match(/\.field:hover,\s*\.field:focus,\s*\.field:focus-within\s*\{([^}]*)\}/)?.[1] ?? ''
    expect(rule).toMatch(/var\(--color-brand\)/)
  })
})
