package safego_test

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"gateai_aicp/packages/safego"
)

func init() {
	//将 logger 输出到 stderr, 避免影响 example 判断 stdout
	safego.SetLogger(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
}

// go.go
func ExampleGo() {
	done := make(chan struct{})

	// 启动一个会 panic 的 goroutine
	safego.Go(func() {
		// 模拟一些工作后 panic
		time.Sleep(10 * time.Millisecond)
		panic("goroutine panic")
	}, func(ctx context.Context, panicValue any) { // 可选参数， RecoverHandler ，会在 Recover 后调用
		fmt.Println("panic value:", panicValue)
		done <- struct{}{}
	})

	// 等待 goroutine 完成
	<-done
	fmt.Println("goroutine 已恢复并完成")
	// Output:
	// panic value: goroutine panic
	// goroutine 已恢复并完成
}

// errgroup.go
func ExampleErrGroup() {
	// 创建一个 ErrGroup
	g := safego.NewErrGroup()

	// 设置并发限制
	g.SetLimit(2)

	// 添加一些任务
	for i := 0; i < 3; i++ {
		i := i // 捕获变量
		g.Go(func() error {
			if i == 1 {
				// 第二个任务会 panic
				panic("task panic")
			}
			time.Sleep(10 * time.Millisecond)
			return nil
		})
	}

	// 等待所有任务完成
	if err := g.Wait(); err != nil {
		fmt.Printf("发生错误: %v\n", err)
		return
	}
	fmt.Println("所有任务已完成")
	// Output:
	// 发生错误: errgroup panic:task panic
}

func ExampleErrGroup_withContext() {
	// 创建带有上下文的 ErrGroup
	ctx := context.Background()
	g, ctx := safego.NewErrGroupWithContext(ctx)

	// 设置并发限制
	g.SetLimit(2)

	// 添加一些任务
	for i := 0; i < 3; i++ {
		i := i // 捕获变量
		g.TryGo(func() error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
				if i == 1 {
					// 第二个任务会 panic，但会被恢复
					panic("task panic")
				}
				time.Sleep(10 * time.Millisecond)
				return nil
			}
		})
	}

	// 等待所有任务完成
	if err := g.Wait(); err != nil {
		fmt.Printf("发生错误: %v\n", err)
		return
	}
	fmt.Println("所有任务已完成")
	// Output:
	// 发生错误: errgroup panic:task panic
}

func ExampleErrGroup_varDefine() {
	// 直接声明 errgroup
	var g safego.ErrGroup

	// 设置并发限制
	g.SetLimit(2)
	// 添加一些任务
	for i := 0; i < 3; i++ {
		i := i // 捕获变量
		g.Go(func() error {
			if i == 1 {
				// 第二个任务会 panic
				panic("task panic")
			}
			time.Sleep(10 * time.Millisecond)
			return nil
		})
	}

	// 等待所有任务完成
	if err := g.Wait(); err != nil {
		fmt.Printf("发生错误: %v\n", err)
		return
	}
	fmt.Println("所有任务已完成")
	// Output:
	// 发生错误: errgroup panic:task panic
}

// recover.go
func ExampleTryRecover() {
	// 在可能发生 panic 的函数中使用
	defer safego.TryRecover()

	// 模拟一个会 panic 的操作
	panic("示例 panic")
	// Output:
}

func ExampleTryRecoverWithContext() {
	ctx := context.Background()
	// 在可能发生 panic 的函数中使用
	defer safego.TryRecoverWithContext(ctx)

	// 模拟一个会 panic 的操作
	panic("示例 panic with context")
	// Output:
}

func ExampleRecordRecover() {
	ctx := context.Background()
	// 通常在自定义的 recover 函数中使用
	defer func() {
		if r := recover(); r != nil {
			safego.RecordRecover(ctx, r)
		}
	}()

	// 模拟一个会 panic 的操作
	panic("示例 panic for record")
	// Output:
}

func ExamplePanicStack() {
	var panicStack safego.PanicStack

	// 在 defer 中捕获 panic
	defer func() {
		if r := recover(); r != nil {
			// 捕获 panic 堆栈信息
			panicStack = safego.CatchPanicStack(0, r)

			// 打印 panic 值
			fmt.Printf("panic 值: %v\n", panicStack.GetValue())

			// 打印调用位置
			//fmt.Printf("panic 发生位置: %s\n", panicStack.GetCaller())

			// 打印完整堆栈信息
			//fmt.Printf("堆栈信息:\n%s", panicStack.GetStack())
		}
	}()

	// 模拟一个会 panic 的操作
	panic("示例 panic for record")
	// Output:
	// panic 值: 示例 panic for record
	//
}
