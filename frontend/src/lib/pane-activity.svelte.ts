import { createSubscriber } from 'svelte/reactivity';
import { fromStore, get } from 'svelte/store';
import { relayStore } from './store';
import { securityState } from './security';
import type { Agent } from './types';

const PANE_POLL_MS = 2_000;
const PANE_WATCH_READ_RETRY_MS = 8_000;
const INPUT_REFRESH_CHECK_MS = 500;
const INPUT_REFRESH_AGE_MS = 1_500;

const security = fromStore(securityState);
const watchVisibility = createSubscriber((update) => {
  document.addEventListener('visibilitychange', update);
  return () => document.removeEventListener('visibilitychange', update);
});

// A locked app shows a pane to nobody who has verified, so it counts as hidden.
export const paneActive = {
  get current() {
    watchVisibility();
    return document.visibilityState !== 'hidden' && !security.current.locked;
  },
};

// Call inside untrack so the effect does not depend on every field of the agent.
export function pollPane(
  agent: Agent,
  { lines, forceRepeats = true, keepInputFresh = false }: { lines?: number; forceRepeats?: boolean; keepInputFresh?: boolean } = {},
): () => void {
  const target = { ...agent };
  relayStore.readPane(target, true, lines);
  const registeredWatch = !forceRepeats;
  if (registeredWatch) relayStore.watchPane(target, lines);
  // Advertising deltas is not enough: a failed first read leaves no watch.
  const timer = setInterval(() => {
    if (!registeredWatch) relayStore.readPane(target, true, lines);
    else if (!relayStore.paneWatchStarted(target)) relayStore.readPane(target, false, lines, PANE_WATCH_READ_RETRY_MS);
  }, PANE_POLL_MS);
  // Idle watches send no frames. Refresh the composer’s input state before
  // its safety check expires, without fetching unchanged terminal content.
  const inputTimer = registeredWatch && keepInputFresh ? setInterval(() => {
    if (!relayStore.paneWatchStarted(target)) return;
    const receivedAt = get(relayStore.terminalFrames).get(target.pane_id)?.receivedAt;
    if (receivedAt === undefined || performance.now() - receivedAt >= INPUT_REFRESH_AGE_MS) {
      relayStore.readPane(target, false, lines, PANE_WATCH_READ_RETRY_MS);
    }
  }, INPUT_REFRESH_CHECK_MS) : undefined;
  return () => {
    clearInterval(timer);
    clearInterval(inputTimer);
    if (registeredWatch) relayStore.unwatchPane(target);
  };
}
