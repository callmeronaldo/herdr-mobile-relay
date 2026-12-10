import { describe, expect, it } from 'vitest';
import { normalizeConversationBatch } from '$lib/conversation-page';
import { expandConversationTextPatches } from '$lib/conversation-text-patches';
import type { ConversationEntry } from '$lib/types';

const base: ConversationEntry = { id: 'live:1', role: 'assistant', timestamp: '', text: '中文🙂'.repeat(80) };
const patch = { id: base.id, base_bytes: new TextEncoder().encode(base.text).length, append: '\n续写🙂' };
const wire = { kind: 'batch', subscription_id: 'sub', source_revision: 'r', sequence: 2, entries: [], remove: [], state: 'generating', text_patches: [patch] };

describe('conversation text suffix patches', () => {
  it('restores Unicode and retains previous metadata without mutating the base', () => {
    const batch = normalizeConversationBatch(wire);
    expect(expandConversationTextPatches(batch, new Map([[base.id, base]]), true)).toEqual([{ ...base, text: base.text + patch.append }]);
    expect(base.text).not.toContain(patch.append);
  });
  it('rejects unacknowledged, absent, wrong-length and conflicting bases', () => {
    const batch = normalizeConversationBatch(wire);
    const tail = new Map([[base.id, base]]);
    expect(expandConversationTextPatches(batch, tail, false)).toBeNull();
    expect(expandConversationTextPatches(batch, new Map(), true)).toBeNull();
    expect(expandConversationTextPatches(batch, new Map([[base.id, { ...base, text: 'different' }]]), true)).toBeNull();
    expect(expandConversationTextPatches({ ...batch, remove: [base.id] }, tail, true)).toBeNull();
    expect(expandConversationTextPatches({ ...batch, entries: [base] }, tail, true)).toBeNull();
    expect(expandConversationTextPatches({ ...batch, textPatches: [...batch.textPatches!, ...batch.textPatches!] }, tail, true)).toBeNull();
  });
  it('leaves full-entry legacy batches unchanged', () => {
    const batch = normalizeConversationBatch({ ...wire, text_patches: undefined, entries: [base] });
    expect(expandConversationTextPatches(batch, new Map(), false)).toBe(batch.entries);
  });
  it('rejects malformed and oversized wire patches', () => {
    for (const value of [{ ...patch, id: 'pi:1' }, { ...patch, base_bytes: 1 }, { ...patch, base_bytes: '800' }, { ...patch, append: '' }, { ...patch, append: 'x'.repeat(65536) }]) {
      expect(() => normalizeConversationBatch({ ...wire, text_patches: [value] })).toThrow();
    }
    expect(() => normalizeConversationBatch({ ...wire, kind: 'heartbeat' })).toThrow();
  });
});
