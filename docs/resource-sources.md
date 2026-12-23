# 资源来源接口约定

## TouchGal

站点：<https://www.touchgal.pro/>。
核对源码：[KunMoe/kun-touchgal-next](https://github.com/KunMoe/kun-touchgal-next)，提交 `05b2ab8ee0f5878c4579bf904f3f491e112e6239`。

- `POST /api/search`：`queryString` 是 JSON 字符串形式的建议项数组，关键词项包含 `type: keyword`、`mode: include`、`name`。同时发送分页、排序和筛选参数。
- `GET /api/patch/resource?patchId=ID`：返回资源数组，字段来自 `app/api/patch/resource/_dto.ts`。外部分享 URL 在 `links[].content`，提取码、解压密码分别在 `code`、`password`。
- 作品原帖：`/{uniqueId}`；资源详情：`/{uniqueId}/resource/{resourceId}`。
- 业务失败可能是 HTTP 200 的 JSON 字符串，不能当成功或空结果。
- 搜索 POST 使用站点自己的 `X-Requested-With: kun-fetch` 和站点 Origin / Referer。
- 新版偏好 Cookie 是 `kun-patch-setting-store|state|data|kunNsfwEnable`；值为 `all` / `sfw`。仅对有效登录会话采信，不能由游客偏好获得受限内容。
- `s3`、`touchgal` 类型是托管存储，`content` 不视为可打开的外部 URL。只提供原帖入口。
- 连接测试只读 `GET /api/home/random`，不调用资源下载计数接口。
- 浏览器搜索入口为 `/search`。已核对 `components/search/Container.tsx`、`Input.tsx`：关键词和已选搜索项仅存在 React 状态中，没有 URL 参数读取。点击应用中的网页搜索按钮才复制关键词并打开此路由，用户在网页粘贴搜索；不伪造 `?q=`，不自动打开浏览器。
- 内置搜索或资源请求失败时提供浏览器搜索和保留关键词切回鲲 Galgame 的入口。Cookie / 令牌是可选高级会话，不能保证解决站点验证；浏览器首页没有 Cookie 是正常情况之一。
- 本环境访问新站会遇到 Cloudflare 验证页；自动化验证依赖本地 HTTP 测试服务和公开源码契约，不声称已通过用户真实会话验证。

## 鲲 Galgame

站点：<https://www.kungal.com/>；接口前缀 `/api/v1`。

- `GET /search/works`：匿名作品搜索，使用 `q/page/limit/include_nsfw`。
- `GET /works/{workId}/resources`：匿名资源列表，GET 不含下载地址。
- `POST /galgame-resources/{resourceId}/downloads`：明确点击“获取链接”后调用一次，会增加站点下载计数。不预取、不自动重试。
- GET 短期缓存按站点根地址与请求路径隔离；更改站点不会复用另一站点的缓存。
- 独立保存站点地址和内容偏好，无需 TouchGal 的 Cookie 或令牌。

## 应用约定

每次打开找资源面板都从鲲 Galgame 开始，TouchGal 作为第二个补充来源。远端正文只作为纯文本展示。HTTP(S) 链接允许打开，其他支持的下载协议只允许复制；目录、脚本协议、托管对象键不能当网页 URL。设置按来源整组保存，保存成功后才测试连接。跨域重定向不自动跟随。
