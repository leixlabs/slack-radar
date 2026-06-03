(function() {
  'use strict';

  // 配置
  const CONFIG = {
    minHeadings: 2,
    sidebarWidth: 280,
    maxLevel: 4,
    scrollOffset: 80,
  };

  let state = {
    headings: [],
    activeId: null,
    sidebar: null,
    tocList: null,
    isCollapsed: false,
    isRawMarkdown: false,
    markdownText: '',
    domainEnabled: false
  };

  // 检查当前域名是否启用
  async function checkDomainEnabled() {
    return new Promise((resolve) => {
      const domain = location.host;
      
      // 向后台脚本发送消息检查域名
      chrome.runtime.sendMessage(
        { action: 'checkDomainEnabled', domain: domain },
        (response) => {
          if (chrome.runtime.lastError) {
            console.log('[Markdown Outline] Error checking domain:', chrome.runtime.lastError);
            // 出错时默认启用，保持向后兼容
            resolve(true);
            return;
          }
          resolve(response && response.enabled);
        }
      );
    });
  }

  async function init() {
    console.log('[Markdown Outline] Initializing...');
    
    // 检查域名是否启用
    const domainEnabled = await checkDomainEnabled();
    state.domainEnabled = domainEnabled;
    
    if (!domainEnabled) {
      console.log('[Markdown Outline] Domain not enabled, exiting. Use right-click menu to enable.');
      return;
    }
    
    // 检测页面类型
    const pageType = detectPageType();
    console.log('[Markdown Outline] Page type:', pageType);
    
    if (!pageType.isMarkdown) {
      console.log('[Markdown Outline] Not a markdown page, exiting');
      return;
    }

    state.isRawMarkdown = pageType.isRaw;
    state.markdownText = pageType.content || '';

    // 等待页面加载
    if (document.readyState === 'loading') {
      document.addEventListener('DOMContentLoaded', () => setup(pageType));
    } else {
      setup(pageType);
    }
  }

  // 检测页面类型
  function detectPageType() {
    const url = location.href;
    const contentType = document.contentType || '';
    
    console.log('[Markdown Outline] URL:', url);
    console.log('[Markdown Outline] Content-Type:', contentType);

    // 检查是否是 localhost:9901/api/read/md
    if (url.includes('localhost:9901/api/read/md')) {
      return {
        isMarkdown: true,
        isRaw: true,
        content: getRawContent()
      };
    }

    // 检查 content-type
    if (contentType.includes('markdown') || contentType.includes('text/plain')) {
      return {
        isMarkdown: true,
        isRaw: true,
        content: getRawContent()
      };
    }

    // 检查 URL 模式
    if (url.includes('.md') || url.includes('/md') || url.includes('markdown')) {
      // 可能是渲染后的 HTML，也可能是纯文本
      const pre = document.querySelector('body > pre');
      if (pre) {
        return {
          isMarkdown: true,
          isRaw: true,
          content: pre.textContent
        };
      }
      return {
        isMarkdown: true,
        isRaw: false,
        content: null
      };
    }

    // 检查是否是已渲染的 Markdown HTML
    const headings = document.querySelectorAll('h1, h2, h3, h4');
    if (headings.length >= 2) {
      return {
        isMarkdown: true,
        isRaw: false,
        content: null
      };
    }

    return { isMarkdown: false };
  }

  // 获取原始内容
  function getRawContent() {
    // 尝试从 <pre> 标签获取
    const pre = document.querySelector('body > pre');
    if (pre) {
      return pre.textContent;
    }
    
    // 尝试从 body 获取
    const body = document.body;
    if (body && body.children.length === 0) {
      return body.textContent;
    }
    
    return document.body ? document.body.innerText : '';
  }

  // 设置
  function setup(pageType) {
    console.log('[Markdown Outline] Setting up...');

    let headings = [];
    
    if (pageType.isRaw && state.markdownText) {
      // 纯文本 Markdown，先转换为 HTML 以便更好地处理
      headings = parseRawMarkdown(state.markdownText);
      if (headings.length > 0) {
        renderMarkdownToHtml(headings);
      }
    } else {
      // 已经是 HTML
      headings = parseHtmlHeadings();
    }

    console.log('[Markdown Outline] Found', headings.length, 'headings');

    if (headings.length < CONFIG.minHeadings) {
      console.log('[Markdown Outline] Not enough headings, need at least', CONFIG.minHeadings);
      return;
    }

    state.headings = headings;

    // 创建大纲 UI
    createSidebar();
    
    // 绑定事件
    bindEvents();
    
    // 高亮当前位置
    updateActiveHeading();
    
    console.log('[Markdown Outline] Setup complete');
  }

  // 解析纯文本 Markdown
  function parseRawMarkdown(text) {
    const headings = [];
    const lines = text.split('\n');
    
    lines.forEach((line, index) => {
      // 匹配 Markdown 标题: # Title 或 ## Title 等
      const match = line.match(/^(#{1,6})\s+(.+)$/);
      if (match) {
        const level = match[1].length;
        if (level <= CONFIG.maxLevel) {
          headings.push({
            id: `md-heading-${index}`,
            level: level,
            text: match[2].trim(),
            lineIndex: index,
            element: null,
            top: 0
          });
        }
      }
    });

    return headings;
  }

  // 将 Markdown 渲染为 HTML
  function renderMarkdownToHtml(headings) {
    console.log('[Markdown Outline] Rendering markdown to HTML...');
    
    const pre = document.querySelector('body > pre');
    if (!pre) return;

    // 创建容器
    const container = document.createElement('div');
    container.id = 'md-rendered-content';
    container.className = 'md-rendered-content';
    
    // 简单的 Markdown 渲染
    const html = simpleMarkdownRender(state.markdownText, headings);
    container.innerHTML = html;
    
    // 替换页面内容
    pre.style.display = 'none';
    document.body.insertBefore(container, pre);
    
    // 更新 heading 元素引用
    const renderedHeadings = container.querySelectorAll('h1, h2, h3, h4, h5, h6');
    headings.forEach((h, i) => {
      if (renderedHeadings[i]) {
        h.element = renderedHeadings[i];
        h.id = renderedHeadings[i].id;
      }
    });
  }

  // 简单的 Markdown 渲染器
  function simpleMarkdownRender(text, headings) {
    let html = '';
    let inCodeBlock = false;
    let codeBlockContent = '';
    let codeBlockLang = '';
    
    const lines = text.split('\n');
    let headingIndex = 0;
    
    for (let i = 0; i < lines.length; i++) {
      const line = lines[i];
      
      // 代码块
      if (line.startsWith('```')) {
        if (inCodeBlock) {
          html += `<pre><code class="language-${codeBlockLang}">${escapeHtml(codeBlockContent.slice(0, -1))}</code></pre>\n`;
          codeBlockContent = '';
          inCodeBlock = false;
        } else {
          inCodeBlock = true;
          codeBlockLang = line.slice(3).trim() || 'text';
        }
        continue;
      }
      
      if (inCodeBlock) {
        codeBlockContent += line + '\n';
        continue;
      }
      
      // 标题
      const headingMatch = line.match(/^(#{1,6})\s+(.+)$/);
      if (headingMatch) {
        const level = headingMatch[1].length;
        const content = headingMatch[2].trim();
        const id = `md-heading-${headingIndex}`;
        html += `<h${level} id="${id}">${escapeHtml(content)}</h${level}>\n`;
        headingIndex++;
        continue;
      }
      
      // 空行
      if (line.trim() === '') {
        html += '<br>\n';
        continue;
      }
      
      // 列表项
      if (line.match(/^[-*]\s/)) {
        html += `<p class="md-list-item">${escapeHtml(line)}</p>\n`;
        continue;
      }
      
      // 普通段落
      html += `<p>${escapeHtml(line)}</p>\n`;
    }
    
    return html;
  }

  // HTML 转义
  function escapeHtml(text) {
    const div = document.createElement('div');
    div.textContent = text;
    return div.innerHTML;
  }

  // 解析 HTML 标题
  function parseHtmlHeadings() {
    const headings = [];
    const elements = document.querySelectorAll('h1, h2, h3, h4, h5, h6');
    
    elements.forEach((el, index) => {
      const level = parseInt(el.tagName[1]);
      if (level > CONFIG.maxLevel) return;

      const text = el.textContent.trim();
      if (!text) return;

      // 确保有 id
      if (!el.id) {
        el.id = `md-heading-${index}`;
      }

      headings.push({
        id: el.id,
        element: el,
        level: level,
        text: text,
        top: 0
      });
    });

    updateHeadingsPosition(headings);
    return headings;
  }

  // 更新标题位置
  function updateHeadingsPosition(headings) {
    headings.forEach(h => {
      if (h.element) {
        h.top = getElementTop(h.element);
      }
    });
  }

  function getElementTop(el) {
    let top = 0;
    while (el) {
      top += el.offsetTop;
      el = el.offsetParent;
    }
    return top;
  }

  // 创建侧边栏
  function createSidebar() {
    console.log('[Markdown Outline] Creating sidebar...');
    
    const sidebar = document.createElement('div');
    sidebar.id = 'md-outline-sidebar';
    sidebar.className = 'md-outline-sidebar';

    // 头部
    const header = document.createElement('div');
    header.className = 'md-outline-header';
    
    const title = document.createElement('span');
    title.className = 'md-outline-title';
    title.textContent = '目录';
    
    const toggleBtn = document.createElement('button');
    toggleBtn.className = 'md-outline-toggle';
    toggleBtn.innerHTML = '◀';
    toggleBtn.title = '收起';
    toggleBtn.addEventListener('click', toggleSidebar);
    
    header.appendChild(title);
    header.appendChild(toggleBtn);
    sidebar.appendChild(header);

    // 目录列表容器
    const tocContainer = document.createElement('div');
    tocContainer.className = 'md-outline-container';

    // 生成目录
    const tocList = document.createElement('ul');
    tocList.className = 'md-outline-list';
    
    state.headings.forEach(h => {
      const item = document.createElement('li');
      item.className = `md-outline-item md-outline-level-${h.level}`;
      item.dataset.id = h.id;
      
      const link = document.createElement('a');
      link.href = `#${h.id}`;
      link.textContent = h.text;
      link.addEventListener('click', (e) => {
        e.preventDefault();
        scrollToHeading(h.id);
      });
      
      item.appendChild(link);
      tocList.appendChild(item);
    });

    tocContainer.appendChild(tocList);
    sidebar.appendChild(tocContainer);

    // 展开按钮（收起时显示）
    const expandBtn = document.createElement('button');
    expandBtn.className = 'md-outline-expand';
    expandBtn.innerHTML = '▶';
    expandBtn.title = '展开目录';
    expandBtn.addEventListener('click', toggleSidebar);
    sidebar.appendChild(expandBtn);

    document.body.appendChild(sidebar);
    
    state.sidebar = sidebar;
    state.tocList = tocList;

    // 调整页面布局
    adjustPageLayout();
  }

  // 调整页面布局
  function adjustPageLayout() {
    const container = document.getElementById('md-rendered-content');
    const pre = document.querySelector('body > pre');
    
    if (container) {
      container.style.marginRight = CONFIG.sidebarWidth + 'px';
    } else if (pre) {
      pre.style.marginRight = CONFIG.sidebarWidth + 'px';
    }
    
    // 添加全局样式调整
    const style = document.createElement('style');
    style.id = 'md-outline-layout-style';
    style.textContent = `
      body { padding-right: ${CONFIG.sidebarWidth}px !important; }
      @media (max-width: 768px) {
        body { padding-right: 0 !important; }
      }
    `;
    document.head.appendChild(style);
  }

  // 切换侧边栏
  function toggleSidebar() {
    state.isCollapsed = !state.isCollapsed;
    state.sidebar.classList.toggle('collapsed', state.isCollapsed);
    
    const container = document.getElementById('md-rendered-content');
    const pre = document.querySelector('body > pre');
    
    const rightMargin = state.isCollapsed ? '40px' : `${CONFIG.sidebarWidth}px`;
    
    if (container) {
      container.style.marginRight = rightMargin;
    } else if (pre) {
      pre.style.marginRight = rightMargin;
    }
  }

  // 滚动到标题
  function scrollToHeading(id) {
    const heading = state.headings.find(h => h.id === id);
    if (!heading) return;

    const element = document.getElementById(id);
    if (!element) return;

    const targetTop = getElementTop(element) - CONFIG.scrollOffset;
    window.scrollTo({
      top: targetTop,
      behavior: 'smooth'
    });

    setActiveHeading(id);
  }

  // 设置活动标题
  function setActiveHeading(id) {
    state.activeId = id;
    
    const items = state.tocList.querySelectorAll('.md-outline-item');
    items.forEach(item => {
      item.classList.toggle('active', item.dataset.id === id);
    });

    const activeItem = state.tocList.querySelector(`[data-id="${id}"]`);
    if (activeItem) {
      activeItem.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    }
  }

  // 更新当前活动标题
  function updateActiveHeading() {
    const scrollTop = window.scrollY + CONFIG.scrollOffset;
    
    let activeId = null;
    for (let i = state.headings.length - 1; i >= 0; i--) {
      const h = state.headings[i];
      const element = document.getElementById(h.id);
      if (element) {
        const top = getElementTop(element);
        if (top <= scrollTop) {
          activeId = h.id;
          break;
        }
      }
    }
    
    if (activeId && activeId !== state.activeId) {
      setActiveHeading(activeId);
    }
  }

  // 绑定事件
  function bindEvents() {
    // 滚动事件（节流）
    let ticking = false;
    window.addEventListener('scroll', () => {
      if (!ticking) {
        requestAnimationFrame(() => {
          updateActiveHeading();
          ticking = false;
        });
        ticking = true;
      }
    }, { passive: true });

    // 窗口大小改变
    window.addEventListener('resize', () => {
      updateHeadingsPosition(state.headings);
    });

    // 键盘快捷键
    document.addEventListener('keydown', (e) => {
      if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.key === 'O') {
        e.preventDefault();
        toggleSidebar();
      }
    });
  }

  // 监听配置更新消息
  chrome.runtime.onMessage.addListener((request, sender, sendResponse) => {
    if (request.action === 'configUpdated') {
      console.log('[Markdown Outline] Config updated, reloading page to apply changes...');
      // 可选：自动刷新页面以应用新配置
      // location.reload();
    }
  });

  // 启动
  init();
})();
