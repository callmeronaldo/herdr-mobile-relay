"""Exercise the real markdown renderer and chat CSS in a DOM fixture.
This is not a Svelte or end-to-end Relay test. Requires Python Playwright and Chromium.
"""
import sys
from pathlib import Path
from playwright.sync_api import sync_playwright
root = Path(__file__).resolve().parents[2]
js = Path(sys.argv[1]).read_text()
css = (root / 'src/app.css').read_text() + '\n' + (root / 'src/chat.css').read_text()
html = '''<!doctype html><html><head><meta name="viewport" content="width=device-width, initial-scale=1"></head><body><main class="conversation-page chat-page" style="height:100dvh;display:flex;flex-direction:column;min-width:0;box-sizing:border-box"><div class="conversation-list" style="flex:1;min-height:0;overflow-y:auto"><div class="conversation-stream"><article class="conversation-entry chat-turn conversation-user"><div class="conversation-markdown"><p>Review the code.</p></div></article><article class="conversation-entry chat-turn conversation-reply"><div id="body" class="conversation-markdown"></div></article></div></div><div class="conversation-input-area chat-composer"><div class="term-input"><button class="attach-trigger" aria-label="Attach">+</button><button class="chat-icon chat-slash">/</button><div class="composer-field" style="flex:1;min-width:0"><textarea aria-label="Prompt" style="width:100%"></textarea></div><button class="chat-send" aria-label="Send">↑</button></div></div></main></body></html>'''
with sync_playwright() as p:
    browser = p.chromium.launch(executable_path='/usr/bin/chromium', args=['--no-sandbox'])
    count = 0
    for width in [320,375,390,430]:
        for scheme in ['light','dark']:
            page = browser.new_page(viewport={'width': width, 'height': 844}, color_scheme=scheme, reduced_motion='reduce')
            errors=[]
            page.on('pageerror', lambda error: errors.append(str(error)))
            page.set_content(html)
            page.evaluate("theme => { document.documentElement.dataset.theme = theme; }", scheme)
            page.add_style_tag(content=css)
            page.add_script_tag(content=js)
            assert page.locator("html").evaluate("el => getComputedStyle(el).colorScheme") == scheme
            result = page.evaluate('''() => {
                const {safeMarkdownHtml} = ChatSource.markdown;
                const {renderChatMarkdown} = ChatSource['chat-markdown'];
                const node = document.querySelector('#body');
                const code = '  int x = 1;\\n' + 'x'.repeat(180);
                const text = '# Review\\n\\nA stable paragraph.\\n\\n```cpp\\n'+code+'\\n```\\n\\n| A | B |\\n| --- | --- |\\n| '+ 'wide '.repeat(50)+' | value |';
                let copied = null;
                const render = renderChatMarkdown(node,{html:safeMarkdownHtml(text),copy:value=>copied=value});
                const before = node.firstElementChild;
                const pre = node.querySelector('pre');
                const table = node.querySelector('.conversation-table');
                pre.scrollLeft=50;
                const offset=pre.scrollLeft;
                node.querySelector('button[data-chat-copy]').click();
                render.update({html:safeMarkdownHtml(text+'\\n\\nNew paragraph.'),copy:value=>copied=value});
                const appended = node.lastElementChild;
                const firstPass = before===node.firstElementChild && pre===node.querySelector('pre') && table===node.querySelector('.conversation-table') && pre.scrollLeft===offset;
                render.update({html:safeMarkdownHtml(text+'\\n\\nNew paragraph.'),copy:value=>copied=value});
                const identical = appended===node.lastElementChild;
                render.update({html:safeMarkdownHtml(text+'\\n\\nNew paragraph. Updated.'),copy:value=>copied=value});
                const changed = appended!==node.lastElementChild && before===node.firstElementChild;
                const safe = document.createElement('div');
                renderChatMarkdown(safe,{html:safeMarkdownHtml('<img src=x onerror=alert(1)>'),copy:null});
                const motion = getComputedStyle(node.lastElementChild).animationName;
                const input = document.querySelector('textarea').getBoundingClientRect();
                const send = document.querySelector('.chat-send').getBoundingClientRect();
                return {copy:copied===code,firstPass,identical,changed,safe:!safe.querySelector('img'),motion,overflow:document.documentElement.scrollWidth>innerWidth,input:input.width>60 && input.bottom<=innerHeight,send:send.right<=innerWidth};
            }''')
            assert result['copy'] and result['firstPass'] and result['identical'] and result['changed'] and result['safe'], result
            assert result['motion']=='none' and not result['overflow'] and result['input'] and result['send'], result
            assert not errors, errors
            count+=1
            print(f'PASS DOM/CSS fixture {width}px {scheme}: copy, preserved nodes, scroll offset, changed suffix, safe HTML, reduced motion, viewport')
            page.close()
    browser.close()
    print(f'{count} Chromium fixture tests passed.')
