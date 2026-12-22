# SafeGO
避免 goroutine panic 的工具集
## safego.TryRecover
 recover 的封装，同时会记录一些 metrics 信息, 注意必须直接 `defer safego.TryRecover()` 才可以捕捉到

亦或者使用 `defer safego.TryRecoverWithContext(ctx)`  或许能携带一些有用的 context 信息

## safego.Go
 go func() 的封装，会使用 safegeo.TryRecover 来 recover

## safego.ErrGroup
`golang.org/x/sync/errgroup` 的封装，会使用 safegeo.TryRecover 来 recover

使用 构造函数 `safego.NewErrGroup` 或 `safego.NewErrGroupWithContext` 来创建

## safego.RecoverHandler
 `safego.GO` 和  `safego.TryRecover` 等都提供了 `safego.RecoverHandler` 可选参数，在 recover 后会调用传入的 handler 函数

## Example
可以看 [example_test.go](./example_test.go) 文件

## 注意

`recover` 只能接住当前 goroutine。直接写 `go func()` 的 panic 不会进到这里。

使用方调用 `SetAppName` 标出自己的服务名，再通过 `SetRecoverRecorder` 上报。上报参数里带有 `app_name`。backend 把它记到 `aicp_goroutine_panics_total`，`app_name` 为 `aicp`。
