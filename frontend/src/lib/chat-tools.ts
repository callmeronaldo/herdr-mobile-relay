import type { ConversationTool } from './types';

export interface ChatToolGroup {
  question: boolean;
  items: { tool: ConversationTool; index: number }[];
}

export function chatToolGroups(tools: ConversationTool[]): ChatToolGroup[] {
  const groups: ChatToolGroup[] = [];
  tools.forEach((tool, index) => {
    const question = tool.name === 'AskUserQuestion';
    const last = groups.at(-1);
    if (!question && last && !last.question) last.items.push({ tool, index });
    else groups.push({ question, items: [{ tool, index }] });
  });
  return groups;
}
