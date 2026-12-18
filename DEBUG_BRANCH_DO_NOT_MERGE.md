# ⚠️ 调试分支，不要合并

本分支 `yl/urltest-debug-logs` 只用于排查 iOS 上 URL 测速混传 vless、awg 时 awg 超时的问题，
**不要合并到 `mogo`、`v5` 或任何主分支**，也不要以它为基础开发其他功能。

改动：测速相关的 info / debug 日志一律以 `ERROR` 级别输出，前缀 `🔶URLTEST🔶[原级别]`，
在 App 默认的 `warn` 级别下也能看到。导出 box.log 后 `grep 🔶URLTEST🔶` 即可。
实现见 `log/h_urltest_debug.go`（开关 `URLTestDebugEnabled`）。

问题定位后删除本分支。

# ⚠️ Debug branch: do not merge

`yl/urltest-debug-logs` exists only to debug AmneziaWG URL tests timing out on iOS when tested
together with VLESS. **Never merge it into `mogo`, `v5` or any main branch.** It writes the URL
test lines at error, marked 🔶URLTEST🔶, see `log/h_urltest_debug.go`.
