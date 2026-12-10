import type { ConversationTool } from './types';

export interface ToolDetailState {
  ref: string;
  tool?: ConversationTool;
  pending: boolean;
  error?: string;
}

/** One explicit detail read at a time; changing a live summary never schedules one. */
export class ToolDetailReader {
  private abort?: AbortController;
  private state: ToolDetailState = { ref: '', pending: false };

  constructor(private readonly publish: (state: ToolDetailState) => void) {}

  async read(ref: string, load: (ref: string, signal: AbortSignal) => Promise<ConversationTool>): Promise<void> {
    if (this.state.ref === ref && (this.state.pending || this.state.tool)) return;
    this.cancel();
    const abort = new AbortController();
    this.abort = abort;
    this.set({ ref, pending: true });
    try {
      const tool = await load(ref, abort.signal);
      if (!abort.signal.aborted) this.set({ ref, tool, pending: false });
    } catch (failure) {
      if (!abort.signal.aborted) this.set({ ref, pending: false, error: failure instanceof Error ? failure.message : 'Tool detail could not be loaded' });
    } finally {
      if (this.abort === abort) this.abort = undefined;
    }
  }

  cancel(): void {
    this.abort?.abort();
    this.abort = undefined;
    if (this.state.pending) this.set({ ref: '', pending: false });
  }

  private set(state: ToolDetailState): void {
    this.state = state;
    this.publish(state);
  }
}
