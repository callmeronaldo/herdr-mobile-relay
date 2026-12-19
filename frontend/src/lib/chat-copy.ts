import { get } from 'svelte/store';
import { copyText } from './clipboard';
import { securityState } from './security';
import { relayStore } from './store';

export const chatCopyEnabled = true;
export async function copyChatCode(text: string): Promise<void> {
  if (get(securityState).locked) return;
  const copied = await copyText(text);
  relayStore.showToast(copied ? 'Code copied.' : 'Could not copy. Select it manually.', !copied);
}
