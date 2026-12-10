/** Preserve the already rendered prefix when a live message adds another block. */
export function commonMarkdownPrefix(previous: readonly string[], next: readonly string[]): number {
  let index = 0;
  while (index < previous.length && index < next.length && previous[index] === next[index]) index++;
  return index;
}

export function renderChatMarkdown(node: HTMLElement, initial: { html: string; copy: ((text: string) => void) | null }) {
  let source: string[] = [];
  let rendered: ChildNode[] = [];
  let lastHtml: string | undefined;
  let copy = initial.copy;
  function update({ html, copy: nextCopy }: typeof initial) {
    copy = nextCopy;
    if (html === lastHtml) return;
    lastHtml = html;
    const template = node.ownerDocument.createElement('template');
    template.innerHTML = html;
    const incoming = [...template.content.childNodes];
    const next = incoming.map(child => child instanceof Element ? child.outerHTML : child.textContent || '');
    const prefix = commonMarkdownPrefix(source, next);
    if (prefix === source.length && prefix === next.length) return;
    for (const child of rendered.slice(prefix)) child.remove();
    const suffix = incoming.slice(prefix);
    for (const [index, child] of suffix.entries()) {
      if (!(child instanceof Element)) continue;
      const fences = child.matches('pre') ? [child] : [...child.querySelectorAll('pre')];
      for (const pre of copy ? fences : []) {
        const code = pre.querySelector(':scope > code');
        if (!code) continue;
        const toolbar = node.ownerDocument.createElement('div');
        toolbar.className = 'chat-code-toolbar';
        const label = node.ownerDocument.createElement('span');
        label.textContent = [...code.classList].find(name => name.startsWith('language-'))?.slice(9) || 'Code';
        const button = node.ownerDocument.createElement('button');
        button.type = 'button';
        button.dataset.chatCopy = '';
        button.textContent = 'Copy';
        button.setAttribute('aria-label', `Copy ${label.textContent} block`);
        toolbar.append(label, button);
        pre.prepend(toolbar);
      }
      if (source.length && prefix + index >= source.length) {
        child.classList.add('chat-new-block');
      }
    }
    node.append(...suffix);
    rendered = [...rendered.slice(0, prefix), ...suffix];
    source = next;
  }
  const click = (event: MouseEvent) => {
    const button = event.target instanceof Element && event.target.closest('button[data-chat-copy]');
    if (!button || !node.contains(button)) return;
    const code = button.closest('pre')?.querySelector(':scope > code');
    if (code) copy?.(code.textContent || '');
  };
  node.addEventListener('click', click);
  update(initial);
  return { update, destroy: () => node.removeEventListener('click', click) };
}
