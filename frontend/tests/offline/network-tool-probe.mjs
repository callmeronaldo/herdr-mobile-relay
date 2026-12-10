import assert from 'node:assert/strict';
import { createActivitySource } from '../../../relay/pi-command-bridge/activity.mjs';

// Measure existing upstream aggregate tool projections, not an implemented optimization.
const manager = { getLeafId: () => null, getEntry: () => undefined, getSessionId: () => 'fixture' };
const source = createActivitySource(manager);
const frames = [];
source.listen(frame => frames.push(frame));
try {
  for (let i = 0; i < 8; i++) {
    const id = `tool-${i}`;
    source.event('tool_execution_start', { toolCallId: id, toolName: 'bash', args: { command: `cat file${i}` } });
    if (i < 7) source.event('tool_execution_end', { toolCallId: id, toolName: 'bash', result: { content: 'x'.repeat(8192) }, isError: false });
  }
  source.page();
  for (let i = 1; i <= 16; i++) {
    source.event('tool_execution_update', { toolCallId: 'tool-7', toolName: 'bash', partialResult: { content: 'y'.repeat(i * 512) } });
    source.page();
  }
  const updates = frames.slice(1);
  let repeated = 0, all = 0;
  for (const frame of updates) for (const entry of frame.entries) for (const tool of entry.tools || []) {
    const size = Buffer.byteLength(tool.output || '');
    all += size;
    if (tool.id !== 'tool-7') repeated += size;
  }
  assert.equal(updates.length, 16);
  assert.equal(repeated, 7 * 8192 * 16);
  assert.equal(all, repeated + 512 * (16 * 17 / 2));
  console.log(JSON.stringify({ frames: updates.length, rawToolOutputBytes: all, repeatedCompletedToolOutputBytes: repeated, repeatShare: repeated / all, sourceFrameBytes: updates.reduce((sum, frame) => sum + Buffer.byteLength(JSON.stringify(frame)), 0) }, null, 2));
} finally { source.close(); }
