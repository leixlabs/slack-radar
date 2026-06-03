# Markdown Outline Navigator

一个 Chrome 插件，在 Markdown 页面右侧显示大纲导航，支持快速跳转到各个章节。

## 实现思路

### 1. 页面类型检测

插件需要处理两种 Markdown 页面：

1. **原始 Markdown 文本**（如 `http://localhost:9901/api/read/md`）：
   - 服务器返回 `Content-Type: text/markdown` 或 `text/plain`
   - 浏览器会用 `<pre>` 标签包裹纯文本显示
   - 插件会检测 URL 模式和 `<pre>` 元素

2. **已渲染的 Markdown HTML**：
   - 已经包含 `<h1>` ~ `<h6>` 等 HTML 标题元素
   - 直接提取标题即可

### 2. 纯文本 Markdown 处理

对于原始 Markdown：

1. **提取内容**：从 `<pre>` 标签或 `document.body.innerText` 获取原始文本
2. **解析标题**：用正则 `/^(#{1,6})\s+(.+)$/` 匹配 Markdown 标题
3. **渲染 HTML**：将 Markdown 转换为基本的 HTML，为标题添加 `id` 属性
4. **创建 Outline**：根据解析的标题生成目录

### 3. 大纲功能

- **点击跳转**：点击目录项平滑滚动到对应标题
- **滚动跟踪**：监听 `scroll` 事件，高亮当前可视区域的章节
- **层级缩进**：根据标题层级（H1-H4）进行缩进显示
- **折叠展开**：点击 ◀/▶ 按钮切换侧边栏

### 4. 样式适配

- **亮色/暗黑模式**：使用 `prefers-color-scheme` 媒体查询
- **布局调整**：给主内容区域添加右边距，避免被侧边栏遮挡
- **响应式**：小屏幕下自动调整宽度

## 安装方法

### 开发者模式安装

1. 打开 Chrome 浏览器，进入 `chrome://extensions/`
2. 开启右上角的「开发者模式」
3. 点击「加载已解压的扩展程序」
4. 选择 `chrome-markdown-outline` 文件夹

### 测试

启动本地服务器：
```bash
cd /Users/lei/dev/personal/slack-radar/server
./server
```

访问测试 URL：
```
http://localhost:9901/api/read/md
```

## 使用方法

1. 打开任意 Markdown 页面
2. 右侧会自动显示大纲导航（需要至少 2 个标题）
3. 点击目录项跳转到对应章节
4. 点击顶部的 ◀ 按钮可以收起大纲
5. 使用快捷键 `Ctrl/Cmd + Shift + O` 快速切换

### 域名配置

插件默认只在 `localhost` 启用。要在其他域名使用：

**方法 1：右键菜单**
- 在任意页面右键点击
- 选择「配置 Markdown Outline 域名」
- 点击「添加当前域名到启用列表」
- 刷新页面后生效

**方法 2：配置页面**
- 点击 Chrome 工具栏上的插件图标
- 进入配置页面
- 添加或删除启用的域名

**支持的域名格式：**
- `localhost` - 匹配 localhost 及所有端口
- `example.com` - 精确匹配该域名
- `*.example.com` - 匹配所有子域名

## 文件结构

```
chrome-markdown-outline/
├── manifest.json      # 插件配置
├── content.js         # 内容脚本 - 检测、解析、渲染
├── content.css        # 样式 - 侧边栏、内容渲染、暗黑模式
├── background.js      # 后台脚本 - 右键菜单和配置管理
├── options.html       # 配置页面
├── options.js         # 配置页面脚本
├── icons/             # 图标
│   ├── icon16.png
│   ├── icon48.png
│   └── icon128.png
└── README.md          # 说明文档
```

## 调试方法

1. 打开 Chrome DevTools (F12)
2. 查看 Console，搜索 `[Markdown Outline]` 开头的日志
3. 确认页面类型检测是否正确
4. 检查标题解析数量

## 适配的页面类型

- ✅ `text/markdown` content-type 的页面
- ✅ URL 包含 `/md`、`.md` 或 `markdown` 的页面
- ✅ 包含 `<pre>` 标签的纯文本 Markdown
- ✅ 已渲染为 HTML 的 Markdown（有 H1-H6 标签）
