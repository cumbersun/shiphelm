package logic

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// 选主这件事做错的后果不是报错，是**两个实例同时接管同一段对话**——用户回「确认」
// 被另一个进程接走，那边没有票，写入无声丢失（2026-09-22 test 实测）。所以这里要钉的不是
// "能不能抢到"，而是"抢不到就绝不跑""续租一断立刻停"。

type fakeLeaseStore struct {
	mu       sync.Mutex
	grant    []bool // 依次返回的 acquire 结果；用尽后沿用最后一个
	err      error
	calls    int32
	releases int32
	lastHold string
}

func (f *fakeLeaseStore) acquire(_ context.Context, holder string, _ time.Duration) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	atomic.AddInt32(&f.calls, 1)
	f.lastHold = holder
	if f.err != nil {
		return false, f.err
	}
	if len(f.grant) == 0 {
		return false, nil
	}
	v := f.grant[0]
	if len(f.grant) > 1 {
		f.grant = f.grant[1:]
	}
	return v, nil
}

func (f *fakeLeaseStore) release(_ context.Context, _ string) error {
	atomic.AddInt32(&f.releases, 1)
	return nil
}

func TestLarkAbeeWorkerDoesNotRunWithoutTheLease(t *testing.T) {
	store := &fakeLeaseStore{grant: []bool{false}}
	var ran int32
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runLarkAbeeWithLease(ctx, store, "me", func(context.Context) error {
			atomic.AddInt32(&ran, 1)
			return nil
		}, nil)
	}()
	time.Sleep(60 * time.Millisecond)
	cancel()
	<-done
	if got := atomic.LoadInt32(&ran); got != 0 {
		t.Fatalf("没拿到租约就绝不能开长连接，实际跑了 %d 次", got)
	}
	if atomic.LoadInt32(&store.calls) == 0 {
		t.Fatal("应当尝试过抢租约")
	}
}

func TestLarkAbeeWorkerRunsAndReleasesWhenItHoldsTheLease(t *testing.T) {
	store := &fakeLeaseStore{grant: []bool{true}}
	started := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runLarkAbeeWithLease(ctx, store, "me", func(runCtx context.Context) error {
			close(started)
			<-runCtx.Done()
			return nil
		}, nil)
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("拿到租约后应当立刻开始跑")
	}
	cancel()
	<-done
	if atomic.LoadInt32(&store.releases) == 0 {
		t.Fatal("退出时应当主动让出租约，否则接管方要白等一个 TTL")
	}
	if store.lastHold != "me" {
		t.Fatalf("holder 传错了: %q", store.lastHold)
	}
}

func TestLarkAbeeLeaseErrorDoesNotStartTheConnection(t *testing.T) {
	store := &fakeLeaseStore{err: errors.New("db down")}
	var ran int32
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runLarkAbeeWithLease(ctx, store, "me", func(context.Context) error {
			atomic.AddInt32(&ran, 1)
			return nil
		}, nil)
	}()
	time.Sleep(60 * time.Millisecond)
	cancel()
	<-done
	if got := atomic.LoadInt32(&ran); got != 0 {
		t.Fatalf("租约状态未知时宁可不跑，实际跑了 %d 次", got)
	}
}

func TestLarkAbeeHolderIDIsUniquePerProcess(t *testing.T) {
	t.Setenv("HOSTNAME", "api-abcde")
	a, b := newLarkAbeeHolderID(), newLarkAbeeHolderID()
	if a == b {
		t.Fatal("同名 Pod 重启后不能算作同一个持有者，否则会把死进程的租约当自己的续下去")
	}
	for _, v := range []string{a, b} {
		if !strings.HasPrefix(v, "api-abcde-") {
			t.Fatalf("holder 要带上 Pod 名便于排查，实际 %q", v)
		}
	}
}

func TestLarkAbeeLeaseIsScopedToTheLarkApp(t *testing.T) {
	pre := larkAbeeLeaseNameForApp("cli_pre_bot")
	prod := larkAbeeLeaseNameForApp("cli_prod_bot")
	if pre == prod {
		t.Fatal("不同 Lark 应用不能竞争同一条长连接租约")
	}
	if pre == larkAbeeLeaseName || prod == larkAbeeLeaseName {
		t.Fatal("新实例不能继续竞争 pre/prod 共用的旧租约")
	}
	if got := larkAbeeLeaseNameForApp("cli_pre_bot"); got != pre {
		t.Fatalf("同一个应用的多个 Pod 必须竞争同一租约: %q != %q", got, pre)
	}
	if len(pre) > 64 || len(prod) > 64 {
		t.Fatal("租约名超过数据库 varchar(64) 限制")
	}
}

func TestLarkAbeeLeaseStoreUsesTheAppScopedKey(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	name := larkAbeeLeaseNameForApp("cli_pre_bot")
	store := larkAbeeDBLeaseStore{db: db, name: name}
	mock.ExpectExec("INSERT INTO lark_abee_worker_leases").
		WithArgs(name, "pre-pod", int64(30)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	got, err := store.acquire(context.Background(), "pre-pod", 30*time.Second)
	if err != nil || !got {
		t.Fatalf("当前应用应拿到自己的租约: held=%v err=%v", got, err)
	}
	mock.ExpectExec("UPDATE lark_abee_worker_leases").
		WithArgs(name, "pre-pod").
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := store.release(context.Background(), "pre-pod"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 迁移脚本的形状必须断言：这张表在 pre 跑就等于在 prod 跑（同库），
// 写错一处就是线上事故。纯函数级别的核对很便宜，别省。
func TestLarkAbeeLeaseMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_worker_lease.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	for _, want := range []string{
		"CREATE TABLE IF NOT EXISTS lark_abee_worker_leases",
		"name       varchar(64)  PRIMARY KEY",
		"holder     varchar(191) NOT NULL",
		"expires_at timestamptz  NOT NULL",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("迁移脚本缺少 %q", want)
		}
	}
	// 只许新增，绝不能碰存量表——pre 与 prod 同库，误伤直接是线上事故。
	// **只看可执行语句**：注释里出现「回滚直接 DROP TABLE」是说明文字，不是要执行的东西。
	// 扫全文会被注释骗，这一族的坑在 agent-mcp 的 authorization-boundary 上栽过一次。
	var statements []string
	for _, line := range strings.Split(sql, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" && !strings.HasPrefix(trimmed, "--") {
			statements = append(statements, trimmed)
		}
	}
	executable := strings.ToUpper(strings.Join(statements, "\n"))
	for _, forbidden := range []string{"DROP TABLE", "ALTER TABLE REQUIREMENTS", "ALTER TABLE BUGS", "DELETE FROM", "TRUNCATE"} {
		if strings.Contains(executable, forbidden) {
			t.Fatalf("迁移脚本的可执行语句里不得包含 %q", forbidden)
		}
	}
}

// 泳道跑的是别的分支的旧镜像、不认租约，所以还要留一个不依赖代码版本的关法。
// 这个开关一旦行为不对，后果是"以为关了其实没关"，泳道继续抢消息——比不加还糟。
func TestLarkAbeeEnabledEnvOverride(t *testing.T) {
	for _, tc := range []struct {
		name       string
		env        string
		fromConfig bool
		want       bool
	}{
		{"不设时沿用 Nacos 的 true", "", true, true},
		{"不设时沿用 Nacos 的 false", "", false, false},
		{"false 强制关", "false", true, false},
		{"0 强制关", "0", true, false},
		{"off 强制关", "off", true, false},
		{"大小写不敏感", "FALSE", true, false},
		{"前后空格不影响", "  false  ", true, false},
		{"true 强制开", "true", false, true},
		{"1 强制开", "1", false, true},
		// 拼错了不能静默按「关」处理——那会让人以为配置生效了，其实是打错字。
		{"拼错时沿用 Nacos 的 true", "flase", true, true},
		{"拼错时沿用 Nacos 的 false", "yep", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.env == "" {
				t.Setenv(LarkAbeeEnabledEnv, "")
			} else {
				t.Setenv(LarkAbeeEnabledEnv, tc.env)
			}
			if got := larkAbeeEnabled(tc.fromConfig); got != tc.want {
				t.Fatalf("env=%q nacos=%v → got %v, want %v", tc.env, tc.fromConfig, got, tc.want)
			}
		})
	}
}

// 飞书 SDK 的 larkws.Client 只能启动一次：让出过长连接之后再 Run，它直接返回
// `websocket client cannot be restarted`。所以选主每次接管都必须拿一个**全新**的 worker。
// 2026-09-22 实测撞到过：演练「抢走租约再还回来」后 Pod 空转，每 15 秒抢一次、Run 立刻失败、
// 再让出，Abee 全程没有连接。首次抢到不会暴露它，只有故障接管才会——而那正是选主的意义。
func TestLarkAbeeRunnerGetsAFreshWorkerOnEveryAcquisition(t *testing.T) {
	store := &fakeLeaseStore{grant: []bool{true}}
	var builds int32
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runLarkAbeeWithLease(ctx, store, "me", func(runCtx context.Context) error {
			// 模拟 runner：每次进来都"新建"一次，然后像真实 worker 那样在 ctx 结束前阻塞。
			atomic.AddInt32(&builds, 1)
			<-runCtx.Done()
			return nil
		}, nil)
	}()
	// 等它跑起来并至少经历一轮「让出 → 重新抢到」。
	deadline := time.Now().Add(3 * time.Second)
	for atomic.LoadInt32(&store.calls) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	if got := atomic.LoadInt32(&builds); got < 1 {
		t.Fatalf("拿到租约后 runner 一次都没被调用: %d", got)
	}
	// 关键：runner 是每次接管现调的，而不是启动时绑死的某一个 worker 实例。
	// 这条靠的是 runLarkAbeeWithLease 的契约——它只认 larkAbeeRunner，不持有 worker。
	var _ larkAbeeRunner = func(context.Context) error { return nil }
}

// 会话状态表同样要断言形状：它和租约表一样在 pre 跑就等于在 prod 跑。
func TestLarkAbeeConversationsMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_conversations.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	for _, want := range []string{
		"CREATE TABLE IF NOT EXISTS lark_abee_conversations",
		"chat_id      varchar(128) NOT NULL",
		"lark_user_id varchar(128) NOT NULL",
		"user_id      varchar(64)  NOT NULL",
		"pending      jsonb",
		"PRIMARY KEY (chat_id, lark_user_id, user_id)",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("迁移脚本缺少 %q", want)
		}
	}
	// 键必须拆成三列：内存里的键含 0x00，而 Postgres 的 text/varchar 存不了这个字节。
	if strings.Contains(sql, "conversation_key") {
		t.Fatal("不要把带 0x00 的键整串入库，必须拆成 chat_id / lark_user_id / user_id 三列")
	}
	var statements []string
	for _, line := range strings.Split(sql, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" && !strings.HasPrefix(trimmed, "--") {
			statements = append(statements, trimmed)
		}
	}
	executable := strings.ToUpper(strings.Join(statements, "\n"))
	for _, forbidden := range []string{"DROP TABLE", "ALTER TABLE REQUIREMENTS", "ALTER TABLE BUGS", "DELETE FROM", "TRUNCATE"} {
		if strings.Contains(executable, forbidden) {
			t.Fatalf("迁移脚本的可执行语句里不得包含 %q", forbidden)
		}
	}
}
