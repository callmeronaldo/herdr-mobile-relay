import type { ConversationBatch, ConversationEntry } from './types';

const encoder = new TextEncoder();

/** Restore exact entries before the existing reducer sees them. A patch only
 * applies to the acknowledged tail of this subscription and source revision. */
export function expandConversationTextPatches(
  batch: ConversationBatch, tail: ReadonlyMap<string, ConversationEntry>, accepted: boolean,
): ConversationEntry[] | null {
  if (!batch.textPatches?.length) return batch.entries;
  if (!accepted) return null;
  const entries = [...batch.entries];
  const occupied = new Set([...batch.remove, ...entries.map(entry => entry.id)]);
  for (const patch of batch.textPatches) {
    const base = tail.get(patch.id);
    if (!base || occupied.has(patch.id) || base.role !== 'assistant' || base.tools?.length
      || encoder.encode(base.text).length !== patch.baseBytes) return null;
    const text = base.text + patch.append;
    if (encoder.encode(text).length > 65536) return null;
    entries.push({ ...base, text });
    occupied.add(patch.id);
  }
  return entries;
}
