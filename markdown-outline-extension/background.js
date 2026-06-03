// 后台脚本 - 处理右键菜单和配置管理

// 默认配置
const DEFAULT_CONFIG = {
  enabledDomains: ['localhost']
};

// 初始化
chrome.runtime.onInstalled.addListener(() => {
  // 初始化存储配置
  chrome.storage.sync.get(['enabledDomains'], (result) => {
    if (!result.enabledDomains) {
      chrome.storage.sync.set({ enabledDomains: DEFAULT_CONFIG.enabledDomains });
    }
  });

  // 创建右键菜单
  chrome.contextMenus.create({
    id: 'md-outline-config',
    title: '配置 Markdown Outline 域名',
    contexts: ['page', 'all']
  });

  // 子菜单：添加当前域名
  chrome.contextMenus.create({
    id: 'md-outline-add-domain',
    parentId: 'md-outline-config',
    title: '添加当前域名到启用列表',
    contexts: ['page', 'all']
  });

  // 子菜单：管理域名
  chrome.contextMenus.create({
    id: 'md-outline-manage-domains',
    parentId: 'md-outline-config',
    title: '管理启用的域名...',
    contexts: ['page', 'all']
  });

  // 子菜单：在当前域名启用/禁用
  chrome.contextMenus.create({
    id: 'md-outline-toggle-domain',
    parentId: 'md-outline-config',
    title: '在当前域名切换启用状态',
    contexts: ['page', 'all']
  });
});

// 处理右键菜单点击
chrome.contextMenus.onClicked.addListener((info, tab) => {
  if (!tab || !tab.url) return;

  const url = new URL(tab.url);
  const domain = url.host;

  switch (info.menuItemId) {
    case 'md-outline-add-domain':
      addDomain(domain);
      break;
    case 'md-outline-manage-domains':
      chrome.runtime.openOptionsPage();
      break;
    case 'md-outline-toggle-domain':
      toggleDomain(domain);
      break;
  }
});

// 添加域名到启用列表
function addDomain(domain) {
  chrome.storage.sync.get(['enabledDomains'], (result) => {
    const domains = result.enabledDomains || DEFAULT_CONFIG.enabledDomains;
    
    if (domains.includes(domain)) {
      // 使用 notification 替代 alert
      showNotification('域名已存在', `${domain} 已经在启用列表中`);
      return;
    }

    domains.push(domain);
    chrome.storage.sync.set({ enabledDomains: domains }, () => {
      showNotification('添加成功', `已将 ${domain} 添加到启用列表，刷新页面后生效`);
      // 通知所有标签页配置已更新
      notifyConfigUpdate();
    });
  });
}

// 切换域名启用状态
function toggleDomain(domain) {
  chrome.storage.sync.get(['enabledDomains'], (result) => {
    let domains = result.enabledDomains || DEFAULT_CONFIG.enabledDomains;
    
    if (domains.includes(domain)) {
      domains = domains.filter(d => d !== domain);
      chrome.storage.sync.set({ enabledDomains: domains }, () => {
        showNotification('已禁用', `已从启用列表中移除 ${domain}，刷新页面后生效`);
        notifyConfigUpdate();
      });
    } else {
      domains.push(domain);
      chrome.storage.sync.set({ enabledDomains: domains }, () => {
        showNotification('已启用', `已将 ${domain} 添加到启用列表，刷新页面后生效`);
        notifyConfigUpdate();
      });
    }
  });
}

// 显示通知
function showNotification(title, message) {
  chrome.notifications.create({
    type: 'basic',
    iconUrl: 'icons/icon128.png',
    title: title,
    message: message
  });
}

// 通知所有标签页配置已更新
function notifyConfigUpdate() {
  chrome.tabs.query({}, (tabs) => {
    tabs.forEach(tab => {
      chrome.tabs.sendMessage(tab.id, { action: 'configUpdated' }).catch(() => {
        // 忽略无法发送消息的标签页错误
      });
    });
  });
}

// 处理来自内容脚本的消息
chrome.runtime.onMessage.addListener((request, sender, sendResponse) => {
  if (request.action === 'getEnabledDomains') {
    chrome.storage.sync.get(['enabledDomains'], (result) => {
      sendResponse({ 
        enabledDomains: result.enabledDomains || DEFAULT_CONFIG.enabledDomains 
      });
    });
    return true; // 保持消息通道开放
  }
  
  if (request.action === 'checkDomainEnabled') {
    const domain = request.domain;
    chrome.storage.sync.get(['enabledDomains'], (result) => {
      const domains = result.enabledDomains || DEFAULT_CONFIG.enabledDomains;
      // 检查精确匹配或后缀匹配（支持带端口）
      const isEnabled = domains.some(d => {
        if (d === domain) return true;
        // 支持配置项不带端口时匹配带端口的域名（如 localhost 匹配 localhost:9090）
        const domainWithoutPort = domain.split(':')[0];
        if (d === domainWithoutPort) return true;
        // 支持通配符匹配
        if (d.startsWith('*.')) {
          const suffix = d.slice(2);
          return domain.endsWith(suffix) || domainWithoutPort.endsWith(suffix);
        }
        return false;
      });
      sendResponse({ enabled: isEnabled });
    });
    return true; // 保持消息通道开放
  }
});
