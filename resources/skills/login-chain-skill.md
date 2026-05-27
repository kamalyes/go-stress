# 登录依赖链压测

适用：需要先登录拿 token，再访问受保护接口的链路。

1. 登录步骤用 `extractors` 把 token 提取为变量，例如 `login.token`
2. 后续步骤写 `depends_on: [login]`，并在请求头引用 `Bearer {{.login.token}}`
3. 多租户场景把租户标识与账号参数化，不要写死某个租户；并发混租户会互相干扰缓存
4. 用 `stress_validate_config` 校验依赖顺序与变量引用
5. 先 `concurrency=1、requests=1` 验证链路，再放大；token 过期时配置 `token` 续期
