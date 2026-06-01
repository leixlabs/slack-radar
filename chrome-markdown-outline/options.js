// 配置页面脚本

const DEFAULT_DOMAINS = ['localhost'];
let enabledDomains = [];

// 初始化
document.addEventListener('DOMContentLoaded', () => {
  loadDomains();
  setupEventListeners();
});

// 加载域名列表
function loadDomains() {
  chrome.storage.sync.get(['enabledDomains'], (result) => {
    enabledDomains = result.enabledDomains || DEFAULT_DOMAINS;
    renderDomainList();
  });
}

// 渲染域名列表
function renderDomainList() {
  const list = document.getElementById('domainList');
  
  if (enabledDomains.length === 0) {
    list.innerHTML = '<li class="empty-state">暂无启用的域名</li>';
    return;
  }
  
  list.innerHTML = enabledDomains.map(domain => {
    const isDefault = DEFAULT_DOMAINS.includes(domain);
    return `
      <li class="domain-item">
        <span>
          <span class="domain-name">${escapeHtml(domain)}</span>
          ${isDefault ? '<span class="domain-badge default">默认</span>' : ''}
        </span>
        <button 
          class="btn-remove" 
          data-domain="${escapeHtml(domain)}"
          ${isDefault ? 'disabled title="默认域名不可删除"' : ''}
        >
          ${isDefault ? '默认' : '删除'}
        </button>
      </li>
    `;
  }).join('');
  
  // 绑定删除按钮事件
  document.querySelectorAll('.btn-remove').forEach(btn => {
    btn.addEventListener('click', (e) => {
      const domain = e.target.dataset.domain;
      removeDomain(domain);
    });
  });
}

// 设置事件监听
function setupEventListeners() {
  // 添加域名表单
  document.getElementById('addDomainForm').addEventListener('submit', (e) => {
    e.preventDefault();
    const input = document.getElementById('domainInput');
    const domain = input.value.trim();
    
    if (!domain) {
      showNotification('请输入域名', 'error');
      return;
    }
    
    if (!isValidDomain(domain)) {
      showNotification('域名格式无效', 'error');
      return;
    }
    
    if (enabledDomains.includes(domain)) {
      showNotification('该域名已在列表中', 'error');
      return;
    }
    
    addDomain(domain);
    input.value = '';
  });
}

// 验证域名格式
function isValidDomain(domain) {
  // 支持 localhost
  if (domain === 'localhost') return true;
  
  // 支持通配符域名
  if (domain.startsWith('*.')) {
    const baseDomain = domain.slice(2);
    return /^[a-zA-Z0-9][a-zA-Z0-9-]*\.[a-zA-Z0-9][a-zA-Z0-9-]*(\.[a-zA-Z0-9][a-zA-Z0-9-]*)*$/.test(baseDomain);
  }
  
  // 普通域名验证
  return /^[a-zA-Z0-9][a-zA-Z0-9-]*(\.[a-zA-Z0-9][a-zA-Z0-9-]*)+$/.test(domain);
}

// 添加域名
function addDomain(domain) {
  enabledDomains.push(domain);
  chrome.storage.sync.set({ enabledDomains }, () => {
    renderDomainList();
    showNotification(`已添加 ${domain}`);
    notifyConfigUpdate();
  });
}

// 删除域名
function removeDomain(domain) {
  // 不允许删除默认域名
  if (DEFAULT_DOMAINS.includes(domain)) {
    showNotification('默认域名不可删除', 'error');
    return;
  }
  
  enabledDomains = enabledDomains.filter(d => d !== domain);
  chrome.storage.sync.set({ enabledDomains }, () => {
    renderDomainList();
    showNotification(`已删除 ${domain}`);
    notifyConfigUpdate();
  });
}

// 通知配置更新
function notifyConfigUpdate() {
  chrome.tabs.query({}, (tabs) => {
    tabs.forEach(tab => {
      chrome.tabs.sendMessage(tab.id, { action: 'configUpdated' }).catch(() => {
        // 忽略错误
      });
    });
  });
}

// 显示通知
function showNotification(message, type = 'success') {
  const notification = document.getElementById('notification');
  notification.textContent = message;
  notification.className = `notification ${type} show`;
  
  setTimeout(() => {
    notification.classList.remove('show');
  }, 3000);
}

// HTML 转义
function escapeHtml(text) {
  const div = document.createElement('div');
  div.textContent = text;
  return div.innerHTML;
}
