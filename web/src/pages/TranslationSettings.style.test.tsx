import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { TranslationSettings } from './SettingsPage'

/**
 * The voice is chosen per video from the player now, so the settings page has
 * no field for one and sends none.
 */

const save = vi.fn()

vi.mock('@/features/settings/application/queries', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  useTranslateConfig: () => ({
    // An old gateway that still answers with a style must not bring the field back.
    data: { baseUrl: 'http://r/v1', model: 'm1', hasKey: false, keyHint: '', style: 'swear a lot' },
  }),
  useSaveTranslateConfig: () => ({ mutate: save, isPending: false }),
  useTestTranslate: () => ({ mutate: () => {}, isPending: false, data: undefined }),
  useTranslateModels: () => ({ mutate: () => {}, data: [], isPending: false, isPaused: false }),
}))

describe('the translation settings', () => {
  it('has no style field, preset or free text', () => {
    render(<TranslationSettings headless />)

    expect(screen.getByDisplayValue('m1')).toBeInTheDocument()
    expect(screen.queryByRole('textbox', { name: /style/i })).not.toBeInTheDocument()
    expect(screen.queryByText(/style/i)).not.toBeInTheDocument()
    expect(screen.queryByDisplayValue('swear a lot')).not.toBeInTheDocument()
  })

  it('saves the connection without a style', () => {
    render(<TranslationSettings headless />)

    screen.getByRole('button', { name: /save/i }).click()

    expect(save).toHaveBeenCalledTimes(1)
    expect(save.mock.calls[0][0]).not.toHaveProperty('style')
  })
})
