/* 本地语言切换层；仅使用 vendor/dictionary.json 的精确词条，无外部翻译服务。 */
(() => {
  'use strict';
  if (window.__weknoraLangfuseUI) return;
  window.__weknoraLangfuseUI = true;
  const KEY = 'weknora.langfuse.language';
  let language = 'zh-CN';
  try { if (localStorage.getItem(KEY) === 'en') language = 'en'; } catch {}
  const originals = new Map();
  const attributes = new Map();
  let dictionary = {}, observer, timer, languageBox;
  const protectedArea = [
    '#weknora-language', 'script', 'style', 'code', 'pre', 'textarea',
    'nav[aria-label="breadcrumb"] button',
    '[contenteditable]', '[role="textbox"]', '[role="tree"]', '[role="treeitem"]',
    'td', '[role="gridcell"]', '[role="cell"]', 'tbody',
    '.prose', '.markdown', '.markdown-body', '.monaco-editor', '.cm-editor',
    '[data-no-translate]', '[data-langfuse-no-zh]', '[data-language]',
    '[class*="json-view"]', '[class*="jsonview"]', '[class*="json-viewer"]',
    '[class*="trace-name"]', '[class*="session-name"]', '[data-testid*="input-output"]',
  ].join(',');
  const controls = 'button,label,option,nav,aside,header,th,[role="tab"],[role="menuitem"],[role="option"],[role="tooltip"],[data-sidebar]';
  const fixedPaths = /^\/project\/[^/]+\/(?:dashboard|dashboards|traces|sessions|observations|scores|datasets|prompts|playground|settings|evaluations|experiments|models|annotation-queues|users|evals|annotation)(?:\?|$|\/$)/;
  function eligible(element, attribute = false) {
    if (!element || element.closest(protectedArea)) return false;
    const link = element.closest('a[href]');
    if (link && link.getAttribute('href')?.startsWith('/project/')) {
      const href = link.getAttribute('href');
      if (fixedPaths.test(href)) return true;
      if (/^\/project\/[^/?]+\/?$/.test(href) && link.matches('[data-sidebar="menu-button"]')) return true;
      return false;
    }
    if (element.closest(controls)) return true;
    if (attribute && element.matches('input:not([type="password"])')) return true;
    // 标题可能来自用户实体名称；仅登录页和项目总览允许匹配预定义标题。
    if (element.closest('h1,h2,h3') && (/^\/auth\//.test(location.pathname) || /^\/project\/[^/]+\/?$/.test(location.pathname))) return true;
    return element.matches('p') && /^\/auth\//.test(location.pathname);
  }
  function translated(value) {
    const key = value.replace(/\s+/g, ' ').trim();
    const replacement = dictionary[key];
    if (typeof replacement !== 'string') return value;
    const leading = value.match(/^\s*/)[0], trailing = value.match(/\s*$/)[0];
    return leading + replacement + trailing;
  }
  function restore() {
    for (const [node, record] of originals) {
      if (node.isConnected && node.nodeValue === record.translated) node.nodeValue = record.original;
    }
    originals.clear();
    for (const [element, records] of attributes) {
      if (!element.isConnected) continue;
      for (const [name, record] of Object.entries(records)) {
        if (element.getAttribute(name) === record.translated) element.setAttribute(name, record.original);
      }
    }
    attributes.clear();
  }
  function run() {
    observer?.disconnect();
    try {
      // 将选择器放入现有页头布局，不覆盖右侧日期筛选器；登录页用独立浮层。
      const toolbar = document.querySelector('#page-header .min-h-11');
      if (languageBox && toolbar) {
        if (languageBox.parentElement !== toolbar) toolbar.append(languageBox);
        Object.assign(languageBox.style,{position:'static',flexShrink:'0',marginLeft:'8px'});
      } else if (languageBox) {
        if (languageBox.parentElement !== document.body) document.body.append(languageBox);
        languageBox.style.position='fixed';
      }
      if (language === 'en') restore();
      else {
        const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
        let node;
        while ((node = walker.nextNode())) {
          if (!eligible(node.parentElement)) continue;
          const old = node.nodeValue, record = originals.get(node);
          if (record && old === record.translated) continue;
          const next = translated(old);
          if (next !== old) { originals.set(node, {original: old, translated: next}); node.nodeValue = next; }
        }
        for (const element of document.querySelectorAll('[placeholder],[title],[aria-label]')) {
          if (!eligible(element, true)) continue;
          for (const name of ['placeholder', 'title', 'aria-label']) {
            const value = element.getAttribute(name);
            if (!value) continue;
            const records = attributes.get(element) || {};
            if (records[name]?.translated === value) continue;
            const next = translated(value);
            if (next !== value) {
              records[name] = {original: value, translated: next}; attributes.set(element, records);
              element.setAttribute(name, next);
            }
          }
        }
        for (const node of originals.keys()) if (!node.isConnected) originals.delete(node);
        for (const element of attributes.keys()) if (!element.isConnected) attributes.delete(element);
      }
      document.documentElement.lang = language === 'en' ? 'en' : 'zh-CN';
      const select = document.querySelector('#weknora-language select');
      if (select) select.value = language;
    } finally {
      observer?.observe(document.body, {subtree: true, childList: true, characterData: true,
        attributes: true, attributeFilter: ['placeholder', 'title', 'aria-label']});
    }
  }
  function choose(value) {
    language = value === 'en' ? 'en' : 'zh-CN';
    try { localStorage.setItem(KEY, language); } catch {}
    run();
  }
  async function start() {
    try {
      const response = await fetch('/__langfuse_ui/dictionary.json');
      if (!response.ok) return;
      dictionary = await response.json();
      Object.assign(dictionary, {'Observability': '可观测性', 'Dashboards': '仪表盘',
        'Tracing': '调用链', 'Token Usage': 'Token 用量', 'Usage & Cost': '用量与费用',
        'Prompt Management': '提示词管理', 'Evaluators': '评估器', 'Go to...': '跳转到…',
        'Env': '环境', 'Book a call': '预约沟通', 'Langfuse Home': 'Langfuse 首页',
        'My Views': '我的视图', 'Columns': '列', 'Session ID': '会话 ID',
        'Trace Tags': '调用链标签', 'Bookmarked': '已收藏', 'Not bookmarked': '未收藏',
        'Session Duration': '会话时长', 'Traces Count': '调用链数量',
        'Input Tokens': '输入 Token', 'Output Tokens': '输出 Token',
        'Input Cost': '输入费用', 'Output Cost': '输出费用',
        'Categorical Scores': '分类评分', 'Numeric Scores': '数值评分',
        'Boolean Scores': '布尔评分', 'Comment Count': '评论数', 'Comment Content': '评论内容',
        'Rows per page': '每页行数', 'Users': '用户',
        'Edit this dashboard in Dashboards': '在仪表盘中编辑此看板',
        'forgot password?': '忘记密码？', 'Sign in to your account': '登录你的账号'});
      const box = document.createElement('div'); box.id = 'weknora-language';languageBox=box;
      Object.assign(box.style, {position:'fixed',right:'14px',top:'10px',zIndex:'2147483000',
        display:'flex',alignItems:'center',gap:'6px',padding:'5px 8px',borderRadius:'7px',
        background:'var(--background, #fff)',color:'var(--foreground, #111)',
        border:'1px solid #94a3b8',boxShadow:'0 1px 3px #0002',fontSize:'12px'});
      const label = document.createElement('label');label.htmlFor = 'weknora-language-choice';
      label.textContent = 'Language / 语言';
      const select = document.createElement('select');select.id = 'weknora-language-choice';
      select.setAttribute('aria-label', 'Language / 语言');
      for (const [value, title] of [['zh-CN','简体中文'],['en','English']]) {
        const option = document.createElement('option');option.value=value;option.textContent=title;select.append(option);
      }
      Object.assign(select.style,{background:'#fff',color:'#111',borderRadius:'4px',padding:'3px'});
      select.value=language;select.addEventListener('change',()=>choose(select.value));
      box.append(label,select);document.body.append(box);
      observer = new MutationObserver(() => {clearTimeout(timer);timer=setTimeout(run,100);});
      window.addEventListener('storage', event => {if(event.key===KEY){language=event.newValue==='en'?'en':'zh-CN';run();}});
      run();
    } catch { /* 语言层故障时保留原版页面。 */ }
  }
  if(document.readyState==='complete')setTimeout(start,500);
  else window.addEventListener('load',()=>setTimeout(start,500),{once:true});
})();
