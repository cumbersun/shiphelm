package realtimehub

import "testing"

// 频道名要能和 event-consumer 那一端严丝合缝地对上——两边各写一份常量，
// 这个用例是两端唯一的对账点。
func TestParseChannel(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		channel        string
		wantType, want string
		wantOK         bool
	}{
		{channel: "codrive:rt:requirement:req-1", wantType: "requirement", want: "req-1", wantOK: true},
		// 对象 id 里可能含冒号（历史遗留的复合 key），只在第一个冒号处切开。
		{channel: "codrive:rt:work_item:wi-1:extra", wantType: "work_item", want: "wi-1:extra", wantOK: true},
		{channel: "other:rt:requirement:req-1"},
		{channel: "codrive:rt:requirement"},
		{channel: "codrive:rt::req-1"},
	} {
		gotType, gotID, ok := ParseChannel(testCase.channel)
		if ok != testCase.wantOK || gotType != testCase.wantType || gotID != testCase.want {
			t.Fatalf("ParseChannel(%q) = (%q,%q,%v), want (%q,%q,%v)",
				testCase.channel, gotType, gotID, ok, testCase.wantType, testCase.want, testCase.wantOK)
		}
	}
}

func TestHubFansOutOnlyToSubscribersOfThatObject(t *testing.T) {
	t.Parallel()
	hub := NewHub()
	watching := hub.Subscribe([]string{ObjectKey("requirement", "req-1")})
	elsewhere := hub.Subscribe([]string{ObjectKey("requirement", "req-2")})

	hub.Publish("requirement", "req-1", []byte(`{"event":"artifact.created"}`))

	select {
	case frame := <-watching.C():
		if string(frame) != `{"event":"artifact.created"}` {
			t.Fatalf("帧内容错：%s", frame)
		}
	default:
		t.Fatal("订阅了该对象的连接没收到帧")
	}
	select {
	case frame := <-elsewhere.C():
		t.Fatalf("订阅别的对象的连接不该收到：%s", frame)
	default:
	}
}

func TestHubUnsubscribeStopsDelivery(t *testing.T) {
	t.Parallel()
	hub := NewHub()
	sub := hub.Subscribe([]string{ObjectKey("bug", "bug-1")})
	hub.Unsubscribe(sub)
	hub.Publish("bug", "bug-1", []byte(`{"event":"bug.updated"}`))
	select {
	case frame := <-sub.C():
		t.Fatalf("已退订还在收帧：%s", frame)
	default:
	}
	// 重复退订必须是安全的：SSE 的 defer 与连接异常收尾都可能各调一次。
	hub.Unsubscribe(sub)
	hub.Unsubscribe(nil)
}

// 单用户连接数上限挡的是"页面漏关连接"把单副本的连接数吃光。
func TestHubUserSlotLimit(t *testing.T) {
	t.Parallel()
	hub := NewHub()
	if !hub.AcquireUserSlot("u-1", 2) || !hub.AcquireUserSlot("u-1", 2) {
		t.Fatal("前两条连接应当放行")
	}
	if hub.AcquireUserSlot("u-1", 2) {
		t.Fatal("第三条连接应当被挡住")
	}
	hub.ReleaseUserSlot("u-1")
	if !hub.AcquireUserSlot("u-1", 2) {
		t.Fatal("归还名额后应当能再连")
	}
	// 别的用户不受影响。
	if !hub.AcquireUserSlot("u-2", 2) {
		t.Fatal("上限是按用户算的，不是全局")
	}
}

// 缓冲满即丢，不阻塞：这里的帧是"去重新拉一次"的提示，不是数据本身。
// 丢一帧的代价是这一次少刷一下，而阻塞扇出会把 Redis 订阅协程卡住。
func TestHubDropsFramesWhenSubscriberIsFull(t *testing.T) {
	t.Parallel()
	hub := NewHub()
	sub := hub.Subscribe([]string{ObjectKey("requirement", "req-1")})
	for i := 0; i < subscriberBuffer+16; i++ {
		hub.Publish("requirement", "req-1", []byte(`{"event":"x"}`))
	}
	if len(sub.C()) != subscriberBuffer {
		t.Fatalf("缓冲应当填满即止，实际 %d", len(sub.C()))
	}
}
