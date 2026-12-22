package larkabee

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

// maxSSETransportLineBytes 单个 SSE 行 / 单个事件在传输层允许的上限。
//
// 为什么不是 maxSSELineBytes（2 MiB）：limen 的 view_media 会把看过的图整张 base64 注入
// 一条 human 消息，之后每个 values 快照都原样带着它——Lark 群里一张 1 MB 的原图，注入后
// 1.8 MB，落到 SSE 里一行 3.6 MB。2026-09-23 之前这里用 bufio.Scanner 硬卡 2 MiB，一撞线就
// 整轮报「read interrupted」，而悬浮窗（浏览器读流）没有这个上限，同一张图就能读。
// 我们自己保留的答案文本仍受 maxSSELineBytes 约束，这个上限只管传输层能吞多大一行。
const maxSSETransportLineBytes = 64 << 20

// sseTransportLineLimit 测试用可下调；生产恒等于 maxSSETransportLineBytes。
var sseTransportLineLimit = maxSSETransportLineBytes

// scanSSELines 按行喂给 fn。超过 limit 的行不会让整条流失败：它被整行丢弃、
// 以 oversized=true 回调一次（line 为空），随后继续读下一行。
// 对比 bufio.Scanner：它遇到超长行返回 ErrTooLong 并停止，之后的所有事件全丢。
func scanSSELines(reader io.Reader, limit int, fn func(line []byte, oversized bool) error) error {
	br := bufio.NewReaderSize(reader, 64<<10)
	var buf []byte
	oversized := false
	flush := func() error {
		line := bytes.TrimSuffix(bytes.TrimSuffix(buf, []byte("\n")), []byte("\r"))
		err := fn(line, oversized)
		buf, oversized = buf[:0], false
		return err
	}
	for {
		chunk, err := br.ReadSlice('\n')
		if len(chunk) > 0 && !oversized {
			if len(buf)+len(chunk) > limit {
				oversized, buf = true, buf[:0]
			} else {
				buf = append(buf, chunk...)
			}
		}
		switch {
		case err == nil:
			if err := flush(); err != nil {
				return err
			}
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF):
			if len(buf) > 0 || oversized {
				if err := flush(); err != nil {
					return err
				}
			}
			return nil
		default:
			return err
		}
	}
}

// errStopSSEScan 由回调返回，表示流已按协议正常结束，不必再读。
var errStopSSEScan = errors.New("sse scan stopped")
