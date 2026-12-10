// Authenticated server payloads are either JSON or a complete Gzip member.
// The server's plaintext send buffer is bounded to 4 MiB.
export const MAX_CONVERSATION_GZIP_BYTES = 4 * 1024 * 1024;
export function supportsConversationGzip(): boolean {
  return typeof DecompressionStream !== 'undefined';
}

export async function decodeConversationGzip(bytes: Uint8Array<ArrayBuffer>): Promise<Uint8Array<ArrayBuffer>> {
  if (bytes[0] !== 0x1f || bytes[1] !== 0x8b) return bytes;
  if (!supportsConversationGzip()) throw new Error('Gzip is unavailable');
  const reader = new Blob([bytes]).stream().pipeThrough(new DecompressionStream('gzip')).getReader();
  const chunks: Uint8Array[] = [];
  let size = 0;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      size += value.byteLength;
      if (size > MAX_CONVERSATION_GZIP_BYTES) throw new Error('Compressed conversation exceeds message limit');
      chunks.push(value);
    }
  } catch (error) {
    await reader.cancel(error).catch(() => {});
    throw error;
  } finally {
    reader.releaseLock();
  }
  const result = new Uint8Array(size);
  let offset = 0;
  for (const chunk of chunks) { result.set(chunk, offset); offset += chunk.byteLength; }
  return result;
}
