import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { AgentService, ServiceDraft } from '@/features/settings/domain/agent-services'
import type { HaDevice, HaSettings } from '@/features/settings/domain/ha-devices'
import type { FeedMix } from '@/features/settings/domain/feed-mix'
import type { RankingSettings } from '@/features/settings/domain/ranking'
import {
  settingsRepository,
  type StoredFeedMix,
  type ProxyConfig,
  type ProxyTestResult,
  type TranslateConfig,
  type TranslateTestResult,
  type AgentTestResult,
  type HaAddress,
  type ColdConfig,
  type ColdStatus,
} from '@/features/settings/infrastructure/settingsRepository'

/**
 * Where speech is synthesised, and what to ask it for.
 *
 * This replaces a `useVoices` that fetched the synthesiser's own list. OpenAI
 * publishes no endpoint that lists voices, so the app cannot ask a question
 * that only one provider can answer — the voice is typed instead, and this
 * carries the endpoint that will be given it.
 */
export function useTTSConfig() {
  return useQuery({
    queryKey: ['tts-config'],
    queryFn: () => settingsRepository.getTTSConfig(),
  })
}

/**
 * Try the settings before committing them.
 *
 * Takes the form's current values rather than what is stored: testing after
 * saving is testing the thing you have already accepted, which is the wrong way
 * round when the point is to find out whether to accept it.
 */
export function useTestTTS() {
  return useMutation({
    mutationFn: (input: { baseUrl: string; model: string; apiKey: string; voice: string }) =>
      settingsRepository.testTTS(input),
  })
}

export function useSaveTTSConfig() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (input: { baseUrl: string; model: string; apiKey: string; voice: string }) =>
      settingsRepository.saveTTSConfig(input),
    onSuccess: (saved) => client.setQueryData(['tts-config'], saved),
  })
}

export function useVoices() {
  return useQuery({
    queryKey: ['tts-voices'],
    queryFn: () => settingsRepository.getVoices(),
  })
}

export function useTranslateConfig() {
  return useQuery({
    queryKey: ['translate-config'],
    queryFn: () => settingsRepository.getTranslateConfig(),
  })
}

export function useSaveTranslateConfig() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (input: {
      baseUrl: string
      model: string
      apiKey: string
    }) => settingsRepository.saveTranslateConfig(input),
    onSuccess: (saved: TranslateConfig) => {
      client.setQueryData(['translate-config'], saved)
      // The translation cache is partitioned by model, so the player has to be
      // told the model changed or it would go on reading the old partition.
      void client.invalidateQueries({ queryKey: ['video'] })
    },
  })
}

export function useColdConfig() {
  return useQuery({
    queryKey: ['cold-config'],
    queryFn: () => settingsRepository.getColdConfig(),
  })
}

export function useSaveColdConfig() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (input: ColdConfig) => settingsRepository.saveColdConfig(input),
    onSuccess: (saved: ColdConfig) => {
      client.setQueryData(['cold-config'], saved)
    },
  })
}

export function useColdStatus() {
  return useQuery({
    queryKey: ['cold-status'],
    queryFn: () => settingsRepository.getColdStatus(),
    // Poll while a video is in hand; fall quiet when the sweep is idle so the
    // settings page is not asking twice a second for a list that is not moving.
    refetchInterval: (query: { state: { data?: ColdStatus } }) =>
      query.state.data?.current ? 2000 : 10_000,
    staleTime: 1_000,
  })
}

export function useClearColdFinished() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: () => settingsRepository.clearColdFinished(),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['cold-status'] })
    },
  })
}

export function useFeedMix() {
  return useQuery({
    queryKey: ['feed-mix'],
    queryFn: () => settingsRepository.getFeedMix(),
    // One file on the gateway; it changes only when somebody presses Save here.
    staleTime: Infinity,
  })
}

export function useSaveFeedMix() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (mix: FeedMix) => settingsRepository.saveFeedMix(mix),
    onSuccess: (saved) => {
      client.setQueryData(['feed-mix'], (old: StoredFeedMix | undefined) =>
        old ? { ...old, ...saved } : old,
      )
      // The feed is frozen into a snapshot for half an hour so that paging
      // stays stable, which means a saved change would otherwise be invisible
      // until it expired — indistinguishable from the setting not working.
      // Dropping the cached feed sends the next request without a page token,
      // and the ranker starts a new snapshot under the new mix.
      void client.invalidateQueries({ queryKey: ['feed'] })
    },
  })
}

/**
 * How many videos each share has to choose from.
 *
 * Its own query, loaded after the sliders rather than with them. It costs a full
 * ranking pass, and the sliders are useful without it — so a slow or failed
 * count should cost the reader a line of context, not the setting.
 */
export function useBucketSizes() {
  return useQuery({
    queryKey: ['feed-mix-buckets'],
    queryFn: () => settingsRepository.getBucketSizes(),
    // Changes as the library grows, but nothing on this page changes it.
    staleTime: 5 * 60 * 1000,
    retry: false,
  })
}

export function useRanking() {
  return useQuery({
    queryKey: ['ranking'],
    queryFn: () => settingsRepository.getRanking(),
    staleTime: Infinity,
  })
}

export function useSaveRanking() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (settings: RankingSettings) => settingsRepository.saveRanking(settings),
    onSuccess: (saved) => {
      client.setQueryData(['ranking'], saved)
      // Same reason the mix does it: the feed is frozen into a snapshot, so a
      // change would otherwise stay invisible until it expired and look exactly
      // like a setting that does nothing.
      void client.invalidateQueries({ queryKey: ['feed'] })
      // The fresh-subscribed share is one of these settings, and it decides how
      // much the three mix sliders divide — so their readouts are now stale.
      void client.invalidateQueries({ queryKey: ['feed-mix'] })
      void client.invalidateQueries({ queryKey: ['feed-mix-buckets'] })
    },
  })
}

export function useTranslateModels() {
  return useMutation({
    mutationFn: ({ baseUrl, apiKey }: { baseUrl: string; apiKey: string }) =>
      settingsRepository.listModels(baseUrl, apiKey),
  })
}

export function useProxyConfig() {
  return useQuery({
    queryKey: ['proxy-config'],
    queryFn: () => settingsRepository.getProxyConfig(),
  })
}

export function useSaveProxyConfig() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (input: ProxyConfig) => settingsRepository.saveProxyConfig(input),
    onSuccess: (saved: ProxyConfig) => {
      client.setQueryData(['proxy-config'], saved)
    },
  })
}

export function useTestProxy() {
  return useMutation<ProxyTestResult, Error, ProxyConfig>({
    mutationFn: (input) => settingsRepository.testProxy(input),
  })
}

export function useTestTranslate() {
  return useMutation<
    TranslateTestResult,
    Error,
    { baseUrl: string; model: string; apiKey: string }
  >({
    mutationFn: (input) => settingsRepository.testTranslate(input),
  })
}

export function useAgentConfig() {
  return useQuery({
    queryKey: ['agent-config'],
    queryFn: () => settingsRepository.getAgentConfig(),
  })
}

export function useSaveAgentConfig() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (input: { baseUrl: string; model: string; apiKey: string }) =>
      settingsRepository.saveAgentConfig(input),
    onSuccess: (saved: TranslateConfig) => {
      client.setQueryData(['agent-config'], saved)
      void client.invalidateQueries({ queryKey: ['agent-status'] })
    },
  })
}

export function useAgentModels() {
  return useMutation({
    mutationFn: ({ baseUrl, apiKey }: { baseUrl: string; apiKey: string }) =>
      settingsRepository.listAgentModels(baseUrl, apiKey),
  })
}

export function useTestAgent() {
  return useMutation<AgentTestResult, Error, { baseUrl: string; model: string; apiKey: string }>({
    mutationFn: (input) => settingsRepository.testAgent(input),
  })
}

/** Whether the agent's model answers: what is set under it waits for that. */
export function useAgentStatus() {
  return useQuery({
    queryKey: ['agent-status'],
    queryFn: () => settingsRepository.getAgentStatus(),
    staleTime: 60_000,
  })
}

const SERVICES = ['agent-services']

/**
 * The household's services as they are kept, then again once the ones not
 * asked for a while have answered.
 */
export function useServices() {
  const client = useQueryClient()
  const kept = useQuery({ queryKey: SERVICES, queryFn: () => settingsRepository.getServices() })
  const checked = useQuery({
    queryKey: ['agent-services-check'],
    queryFn: async () => {
      client.setQueryData(SERVICES, await settingsRepository.checkServices())
      return true
    },
    enabled: kept.isSuccess,
    gcTime: 0,
  })
  return { ...kept, checking: checked.isFetching }
}

function useServiceList() {
  const client = useQueryClient()
  return (services: AgentService[]) => client.setQueryData(SERVICES, services)
}

export function useSaveService() {
  const keep = useServiceList()
  return useMutation({
    mutationFn: (draft: ServiceDraft) => settingsRepository.saveService(draft),
    onSuccess: (saved) => keep(saved.services),
  })
}

export function useSwitchService() {
  const keep = useServiceList()
  return useMutation({
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) => settingsRepository.switchService(id, enabled),
    onSuccess: keep,
  })
}

export function useDeleteService() {
  const keep = useServiceList()
  return useMutation({
    mutationFn: (id: string) => settingsRepository.deleteService(id),
    onSuccess: keep,
  })
}

export function useTryService() {
  return useMutation({
    mutationFn: ({ draft, question }: { draft: ServiceDraft; question: string }) =>
      settingsRepository.tryService(draft, question),
  })
}

export function useDraftServiceRead() {
  return useMutation({ mutationFn: (draft: ServiceDraft) => settingsRepository.draftServiceRead(draft) })
}

const HA = ['agent-ha']

/** The household's Home Assistant, then again once it was asked. */
export function useHaSettings() {
  const client = useQueryClient()
  const kept = useQuery({ queryKey: HA, queryFn: () => settingsRepository.getHaSettings() })
  const checked = useQuery({
    queryKey: ['agent-ha-check'],
    queryFn: async () => {
      client.setQueryData(HA, await settingsRepository.checkHa())
      return true
    },
    enabled: Boolean(kept.data?.configured && kept.data.enabled),
    gcTime: 0,
  })
  return { ...kept, checking: checked.isFetching }
}

function useHaChange<T>(change: (input: T) => Promise<HaSettings>) {
  const client = useQueryClient()
  return useMutation({
    mutationFn: change,
    onSuccess: (saved: HaSettings) => client.setQueryData(HA, saved),
  })
}

export const useSaveHaSettings = () => useHaChange((input: HaAddress) => settingsRepository.saveHaSettings(input))
export const useSaveHaDevices = () => useHaChange((devices: HaDevice[]) => settingsRepository.saveHaDevices(devices))
export const useSwitchHa = () => useHaChange((enabled: boolean) => settingsRepository.switchHa(enabled))

export function useTryHa() {
  return useMutation({ mutationFn: (input: HaAddress) => settingsRepository.tryHa(input) })
}

export function useHaEntities() {
  return useMutation({ mutationFn: (input: HaAddress) => settingsRepository.listHaEntities(input) })
}
