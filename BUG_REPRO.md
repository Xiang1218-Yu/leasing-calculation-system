# 缺陷复现说明

## Bug 是什么
后台逾期扫描与用户手动检查并发处理同一张已逾期租赁单时，两个调用都可能在罚金关联字段为空时创建新罚金，导致同一租赁单出现重复罚金记录，且关联字段与罚金列表不一致。

## 如何触发
让后台扫描和手动检查同时处理同一张逾期租赁单；两条流程都先读到尚未关联罚金的状态，再各自尝试生成罚金。

## 运行指令

```bash
go test ./internal/service -race -run '^TestCheckOverdueKeepsSingleFineForConcurrentChecks$' -count=20
```

## 错误信息
并发检查后，预期每张逾期租赁单只保留一条关联罚金，但实际创建出多条罚金并且租赁单只关联其中一条。

## 错误堆栈

```text
--- FAIL: TestCheckOverdueKeepsSingleFineForConcurrentChecks
    overdue_concurrency_test.go:70: concurrent overdue checks must retain one linked fine, got fines=32 linked="F000032"
FAIL
```
