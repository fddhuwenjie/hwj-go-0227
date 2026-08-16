# HTTP JSON 接口

所有请求和响应使用 JSON。服务会拒绝未知字段、超过 1 MiB 的请求体和尾随 JSON。额度字段均为半天单位。

## 配置年度额度

`POST /v1/quotas`

```json
{"employee_id":"e-100","leave_type":"annual","year":2031,"annual_limit_units":30,"initial_units":2,"monthly_units":3}
```

相同配置重复提交返回现有额度，不同配置返回冲突。

## 累积到指定月份

`POST /v1/accruals`

```json
{"employee_id":"e-100","leave_type":"annual","year":2031,"month":6}
```

指定月份不能晚于服务当前时间；提前发放未来月份额度会返回冲突。

## 查询额度

`GET /v1/quotas/e-100/annual/2031`

响应中的 `available_units` 可由 `earned_units + carried_units - reserved_units - used_units` 得出。

## 提交申请

`POST /v1/requests`

```json
{"id":"req-001","employee_id":"e-100","leave_type":"annual","days":[{"date":"2031-06-03","part":"full"},{"date":"2031-06-04","part":"am"}]}
```

`part` 只接受 `full`、`am`、`pm`。申请编号是幂等键；相同内容可重放，不同内容会返回幂等冲突。

## 查询、批准与撤回

- `GET /v1/requests/req-001`
- `POST /v1/requests/req-001/approve`
- `POST /v1/requests/req-001/withdraw`

批准和撤回自身可重复调用，但已批准申请不能撤回。

## 跨年结转

`POST /v1/carryovers`

```json
{"employee_id":"e-100","leave_type":"annual","from_year":2031,"max_units":10}
```

调用前必须配置下一年度额度。源年度结束后才能结转，结转完成后源年度关闭。
使用相同上限重复调用会返回同一结果，改变已完成结转的上限会返回幂等冲突。
