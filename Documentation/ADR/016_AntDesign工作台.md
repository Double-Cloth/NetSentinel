# ADR-016 使用 Ant Design 统一 React 工作台

2026-12-18，关联 [#160](https://github.com/Double-Cloth/NetSentinel/issues/160)、WP-16 和 WP-17。待人工评审。

## 选择

为统一登录、筛选、数据表、导航、弹窗与操作反馈，采用 React 组件库 `antd` 6.7.4，MIT 许可。该版本要求 React 与 React DOM 至少 18，兼容项目的 19.3.1。精确版本及传递依赖见 [npm 锁文件](../../frontend/package-lock.json)，发布目录包含 [许可证](../../frontend/public/licenses/AntDesign.txt)。

按[设计体系](../../DESIGN.md)统一组件主题。沿用 [ADR-007](007_前端状态与请求管理.md) 中的状态与请求边界，继续通过 History API 导航。服务端多数列表只提供 `has_more`，保留上一页和下一页及条目范围。UTC 时间沿用秒级输入及既有转换。上传由 `Upload` 选择文件并阻止自动上传，仍由业务接口提交文件和解析配置。

## 构建与部署

React 运行时独立分包，工作台和补录页面按需加载。新增依赖增加了浏览器下载量。发布时同时更新静态资源与 [Nginx 配置](../../deploy/nginx.conf)。

Nginx 在入口 HTML 中替换每次响应的样式 nonce，并同步写入 CSP。入口不缓存。脚本仍限同源，未开启 `unsafe-inline`。Ant Design 通过 `ConfigProvider.csp` 使用该 nonce。锁定的 `@rc-component/util` 1.14.1 和 `@rc-component/portal` 2.2.1 在滚动条测量和弹窗锁屏时直接调用 `updateCSS`，没有传入上下文。[Vite 构建配置](../../frontend/vite.config.ts) 仅在这两个调用处补传 nonce，保留依赖源文件。

升级时检查两个调用是否已支持 CSP，支持后移除对应转换。对生产构建验证表格、选择器、弹窗与滚动恢复，并检查浏览器控制台。自行部署到其他静态服务器时也须处理入口占位符和响应头。

## 工作台日期范围

[#194](https://github.com/Double-Cloth/NetSentinel/issues/194) 使用 Ant Design 的 RangePicker。将其已锁定的传递依赖 `dayjs` 1.11.23（[MIT 许可证](../../frontend/public/licenses/Dayjs.txt)）声明为直接依赖，用于受控日历的日期值和中文月份显示。按所选年月日计算 UTC 微秒边界，沿用原表单支持精确到秒与单侧时间筛选。
