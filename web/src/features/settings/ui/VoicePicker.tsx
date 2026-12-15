import { Check, ChevronDown, Loader2, Play, Square } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useVoices } from '@/features/settings/application/queries'
import { VOICE_SAMPLE_EVENT, voiceRows } from '@/features/settings/application/voice-sample'
import { voiceSampleUrl } from '@/features/settings/infrastructure/settingsRepository'

type Sample = { voice: string; state: 'fetching' | 'playing' } | null

/**
 * This browser's TTS voice, chosen from the speech service's list with a
 * sample beside each voice. A popover under the field; Escape or a click
 * outside closes it. A service with no list leaves a typed name.
 */
export function VoicePicker({ value, onChange }: { value: string; onChange: (voice: string) => void }) {
  const { t } = useTranslation()
  const { data } = useVoices()
  const [open, setOpen] = useState(false)
  const [typing, setTyping] = useState(false)
  const [sample, setSample] = useState<Sample>(null)
  const [sampleFailed, setSampleFailed] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const audio = useRef<HTMLAudioElement | null>(null)

  const householdDefault = data?.default ?? ''
  const voices = data?.voices ?? []
  const label = (voice: string) =>
    voice || (householdDefault ? t('narration.voiceDefault', { name: householdDefault }) : t('narration.voiceDefaultUnknown'))

  const stopSample = () => {
    audio.current?.pause()
    audio.current = null
    setSample(null)
  }

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    const onDown = (e: MouseEvent) => {
      if (box.current && !box.current.contains(e.target as Node)) setOpen(false)
    }
    window.addEventListener('keydown', onKey)
    window.addEventListener('mousedown', onDown)
    return () => {
      window.removeEventListener('keydown', onKey)
      window.removeEventListener('mousedown', onDown)
    }
  }, [open])

  useEffect(() => {
    if (!open) stopSample()
  }, [open])

  const toggleSample = (voice: string) => {
    if (sample?.voice === voice) {
      stopSample()
      return
    }
    stopSample()
    const spoken = voice || householdDefault
    if (!spoken) return
    const clip = new Audio(voiceSampleUrl(spoken))
    audio.current = clip
    setSampleFailed(false)
    setSample({ voice, state: 'fetching' })
    clip.oncanplaythrough = () => {
      if (audio.current !== clip) return
      window.dispatchEvent(new Event(VOICE_SAMPLE_EVENT))
      setSample({ voice, state: 'playing' })
      void clip.play().catch(() => undefined)
      clip.oncanplaythrough = null
    }
    clip.onended = () => {
      if (audio.current === clip) stopSample()
    }
    clip.onerror = () => {
      if (audio.current !== clip) return
      stopSample()
      setSampleFailed(true)
    }
    clip.load()
  }

  const choose = (voice: string) => onChange(voice.trim())

  return (
    <div ref={box} className="relative min-w-0 flex-1">
      <button
        type="button"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={t('ui.voice')}
        className="flex w-full items-center justify-between rounded-lg bg-surface-input px-3 py-2 text-left text-sm ring-1 ring-line focus:outline-none focus:ring-2 focus:ring-ring"
        onClick={() => setOpen((o) => !o)}
      >
        <span className="truncate">{label(value)}</span>
        <ChevronDown size={16} className="shrink-0 text-text-2" />
      </button>
      {open && (
        <div className="absolute z-20 mt-1 w-full rounded-lg bg-surface py-1 text-sm shadow-lg ring-1 ring-line">
          {sampleFailed && <p className="px-3 py-1 text-xs text-text-2">{t('narration.sampleFailed')}</p>}
          <ul role="listbox" aria-label={t('ui.voice')} className="max-h-72 overflow-y-auto">
            {voiceRows(voices, value).map((row) => {
              const chosen = row.voice === value
              const playing = sample?.voice === row.voice ? sample.state : null
              return (
                <li key={`voice:${row.voice}`} role="option" aria-selected={chosen} className="flex items-center gap-1 px-1">
                  <button
                    type="button"
                    className="flex min-w-0 flex-1 items-center gap-2 rounded-md px-2 py-2 text-left hover:bg-surface-hover"
                    onClick={() => choose(row.voice)}
                  >
                    <span className="min-w-0 flex-1 truncate">
                      <span className={chosen ? 'font-medium' : undefined}>{label(row.voice)}</span>
                      {!row.listed && <span className="ml-2 text-xs text-text-2">{t('narration.voiceNotListed')}</span>}
                    </span>
                    {chosen && <Check size={16} className="shrink-0" />}
                  </button>
                  {(row.voice || householdDefault) && (
                    <button
                      type="button"
                      aria-label={playing ? t('narration.stopSample') : t('narration.playSample', { name: label(row.voice) })}
                      className="flex h-9 w-9 shrink-0 items-center justify-center rounded-md hover:bg-surface-hover"
                      onClick={() => toggleSample(row.voice)}
                    >
                      {playing === 'fetching' ? (
                        <Loader2 size={16} className="animate-spin" />
                      ) : playing === 'playing' ? (
                        <Square size={14} />
                      ) : (
                        <Play size={16} />
                      )}
                    </button>
                  )}
                </li>
              )
            })}
          </ul>
          {typing || voices.length === 0 ? (
            <input
              autoFocus={typing}
              className="mx-1 mt-1 w-[calc(100%-0.5rem)] rounded-md bg-surface-input px-3 py-2 text-sm outline-none ring-1 ring-line focus:ring-2 focus:ring-ring"
              placeholder={t('narration.voiceTyped')}
              aria-label={t('narration.voiceTyped')}
              onKeyDown={(e) => {
                const typed = e.currentTarget.value.trim()
                if (e.key === 'Enter' && typed) choose(typed)
              }}
            />
          ) : (
            <button
              type="button"
              className="mx-1 w-[calc(100%-0.5rem)] rounded-md px-2 py-2 text-left hover:bg-surface-hover"
              onClick={() => setTyping(true)}
            >
              {t('narration.voiceOther')}
            </button>
          )}
        </div>
      )}
    </div>
  )
}
