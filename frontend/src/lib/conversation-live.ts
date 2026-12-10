import { conversationIdentity } from './conversation-history';
import { expandConversationTextPatches } from './conversation-text-patches';
import type { Agent, ConversationBatch, ConversationCapabilities, ConversationEntry, ConversationPage } from './types';

export const LIVE_MAX_BYTES = 1024 * 1024;
export const LIVE_MAX_ENTRIES = 16;
export type LiveReaderState = 'synchronizing' | 'live' | 'recorded' | 'disconnected' | 'incomplete' | 'paused' | 'unavailable';
export interface LiveReaderOptions {
  request: (agent: Agent, revision: string, after: number, signal: AbortSignal, subscriptionId: string, textDelta: boolean) => Promise<ConversationBatch>;
  supportsStream?: (agent: Agent) => boolean;
  stream?: (agent: Agent, revision: string, after: number, signal: AbortSignal, subscriptionId: string, receive: (batch: ConversationBatch) => void) => Promise<void>;
  unsubscribe: (agent: Agent, subscriptionId: string) => void;
  apply: (revision: string, entries: ConversationEntry[], sequence: number) => boolean;
  reset: () => void;
  onState: (state: LiveReaderState, entries: ConversationEntry[], capabilities?: ConversationCapabilities) => void;
}

export class ConversationLiveReader {
  private identity = '';
  private agent: Agent | null = null;
  private revision = '';
  private subscription = '';
  private sequence = 0;
  private epoch = 0;
  private abort: AbortController | null = null;
  private tail = new Map<string, ConversationEntry>();
  private capabilities?: ConversationCapabilities;
  private retry: ReturnType<typeof setTimeout> | undefined;
  private active = true;

  constructor(private readonly options: LiveReaderOptions) {}

  get observing(): boolean { return Boolean(this.identity && this.abort); }

  observe(agent: Agent, page: ConversationPage): void {
    if (!this.active || !page.available || page.state !== 'ready' || !page.capabilities || !page.sourceRevision || !page.subscriptionId) return;
    const identity = `${conversationIdentity(agent)}:${page.sourceRevision}:${page.subscriptionId}`;
    if (identity === this.identity && this.abort && (page.sequence || 0) <= this.sequence) return;
    this.stop(false);
    this.identity = identity;
    this.agent = { ...agent };
    this.revision = page.sourceRevision;
    this.subscription = page.subscriptionId;
    this.sequence = page.sequence || 0;
    this.capabilities = page.capabilities;
    this.tail = new Map((page.provisional || []).map(entry => [entry.id, entry]));
    if (!this.fitTail()) {
      this.stop();
      this.options.onState('incomplete', [], this.capabilities);
      return;
    }
    this.abort = new AbortController();
    this.options.onState('synchronizing', [...this.tail.values()], this.capabilities);
    void this.run(this.epoch, this.abort);
    this.publish(page.liveState || 'ready');
  }

  pause(): void {
    this.active = false;
    this.stop();
    this.options.onState('paused', [], this.capabilities);
  }

  resume(): void { this.active = true; }

  stop(unsubscribe = true): void {
    this.epoch++;
    this.abort?.abort();
    this.abort = null;
    if (unsubscribe && this.agent) this.options.unsubscribe(this.agent, this.subscription);
    this.agent = null;
    this.identity = '';
    this.tail.clear();
    clearTimeout(this.retry);
    this.retry = undefined;
  }

  private async run(epoch: number, abort: AbortController): Promise<void> {
    let textDelta = false; // Establish a full batch after every snapshot or reconnect.
    const current = () => this.active && this.agent !== null && epoch === this.epoch && !abort.signal.aborted;
    const receive = (batch: ConversationBatch) => {
      if (!current()) return;
      if (!this.receiveBatch(batch, textDelta)) return;
      if (batch.kind === 'batch') textDelta = this.capabilities?.source === 'pi_events';
    };
    try {
      if (this.agent && this.options.stream && this.options.supportsStream?.(this.agent)) {
        await this.options.stream(this.agent, this.revision, this.sequence, abort.signal, this.subscription, receive);
        if (current()) this.resynchronize('disconnected');
        return;
      }
      while (current() && this.agent) {
        receive(await this.options.request(this.agent, this.revision, this.sequence, abort.signal, this.subscription, textDelta));
      }
    } catch {
      if (current()) this.resynchronize('disconnected');
    }
  }

  private receiveBatch(batch: ConversationBatch, textDelta: boolean): boolean {
    if (batch.subscriptionId !== this.subscription || batch.kind === 'reset' || batch.sourceRevision !== this.revision || batch.sequence < this.sequence
      || (batch.kind !== 'heartbeat' && batch.sequence !== this.sequence + 1)) {
      this.resynchronize('synchronizing');
      return false;
    }
    if (batch.kind === 'heartbeat') {
      if (batch.sequence !== this.sequence) { this.resynchronize('synchronizing'); return false; }
      this.publish(batch.state);
      return true;
    }
    const entries = expandConversationTextPatches(batch, this.tail, textDelta);
    if (!entries) { this.resynchronize('synchronizing'); return false; }
    const committed = entries.filter(entry => !entry.id.startsWith('live:'));
    if (!this.options.apply(this.revision, committed, batch.sequence)) {
      this.options.onState('incomplete', [...this.tail.values()], this.capabilities);
      this.stop();
      return false;
    }
    for (const id of batch.remove) this.tail.delete(id);
    for (const entry of entries) if (entry.id.startsWith('live:')) this.tail.set(entry.id, entry);
    if (!this.fitTail()) {
      this.resynchronize('incomplete');
      return false;
    }
    this.sequence = batch.sequence;
    this.publish(batch.state);
    return true;
  }

  private fitTail(): boolean {
    if (this.tail.size > LIVE_MAX_ENTRIES) return false;
    const encoder = new TextEncoder();
    const fits = (entries: ConversationEntry[]) => encoder.encode(JSON.stringify(entries)).length <= LIVE_MAX_BYTES;
    const entries = [...this.tail.values()];
    if (fits(entries)) return true;
    const raw = entries.map(entry => entry.tools?.some(tool => tool.diff)
      ? { ...entry, tools: entry.tools.map(tool => ({ ...tool, diff: undefined })) }
      : entry);
    if (!fits(raw)) return false;
    this.tail = new Map(raw.map(entry => [entry.id, entry]));
    return true;
  }

  private publish(state: string): void {
    this.options.onState(state === 'incomplete' ? 'incomplete' : this.capabilities?.source === 'pi_events' ? 'live' : 'recorded', [...this.tail.values()], this.capabilities);
  }

  private resynchronize(state: LiveReaderState): void {
    this.stop();
    this.options.onState(state, [], this.capabilities);
    if (this.active) this.retry = setTimeout(() => { this.retry = undefined; this.options.reset(); }, 1000);
  }
}
