# 缺陷复现说明

## Bug 是什么
并发创建租赁单时，库存检查与库存扣减不是同一个原子操作。多个请求可能同时通过最后一件商品的库存检查，进而重复预占同一件库存并创建多张租赁单。

## 如何触发
让多个建单请求同时竞争最后一件同型号装备的库存；它们都会先读取到可用库存，再分别执行后续预占和建单流程。

## 运行指令

```bash
go test ./internal/service -race -run '^TestCreateRejectsConcurrentOversell$' -count=20
```

## 错误信息
在并发执行时，预期只有一个租赁单能成功，但实际会有多个请求成功，说明最后一件库存被重复租出。

## 错误堆栈

```text
--- FAIL: TestCreateRejectsConcurrentOversell
    inventory_reservation_test.go:66: stock=1 must allow exactly one rental, got successes=2 stock=0
FAIL
```
