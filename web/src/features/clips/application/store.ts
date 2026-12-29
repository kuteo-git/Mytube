import { useSyncExternalStore } from 'react'

/** State that outlives the component showing it. */
export class Store<S> {
  private readonly listeners = new Set<() => void>()

  constructor(private current: S) {}

  readonly get = (): S => this.current

  set(change: Partial<S>) {
    this.current = { ...this.current, ...change }
    this.listeners.forEach((listener) => listener())
  }

  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }
}

export function useStore<S>(store: Store<S>): S {
  return useSyncExternalStore(store.subscribe, store.get)
}
