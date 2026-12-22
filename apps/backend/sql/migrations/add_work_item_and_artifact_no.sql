-- REQ-3774 子需求 A：给工作项与产物加可读编号（WI-… / ART-…）。
--
-- 为什么要：Agent 与人之间来回传的对象标识只有 uuid。人在页面上看到的是编号，
-- 模型手上拿到的是 uuid，两边对不上账；更麻烦的是**拿错种类**——把 REQ-1234 传给
-- 工作项参数，此前只会得到一句 OBJECT_NOT_FOUND，看起来像"这条不存在"，
-- 于是模型换个 id 再试一次，而真正的问题是它传错了对象类型。
--
-- 形状与 requirements.requirement_no / bugs.bug_no 完全一致：**列里存完整字符串**
-- （WI-123 而不是 123）。
--
-- 回填量（2026-09-14 实测生产）：work_items 38078 行、task_artifacts 2603 行。
-- 两张表都很小，回填是秒级，不需要低峰窗口，也不需要分批。
--
-- ============================================================================
-- 执行须知（2026-09-14 踩过一次生产，务必读完再跑）
-- ============================================================================
-- 1. 本脚本可能由 **DBA 平台账号代跑**，而不是应用连库的角色。PostgreSQL 里
--    CREATE SEQUENCE 的执行者自动成为 owner 且独占权限、不自动传给别人，
--    所以每条 CREATE SEQUENCE 后面都**必须**跟一句 ALTER SEQUENCE ... OWNER TO。
--    漏了的后果：脚本执行**全绿零报错**，但之后所有 work_items 插入全挂
--    `permission denied for sequence (SQLSTATE 42501)`——建需求 / 建 Bug /
--    发起质量审查 / 协同评估四条入口一起死，人工路径和 Agent 路径都不能幸免。
--    权限缺陷藏在列默认值里，**只有真正写入时才会执行到**，执行期看不出来。
-- 2. 跑完**必须做一次真实写入冒烟**（建一条 Bug 或一个工作项），不能只看
--    "脚本执行成功"。
-- 3. 部分 DBA 平台只收 DML/DDL，裸 SELECT 会被拒（报"仅支持DML和DDL语句"，
--    或把 `substring(x from 4)` 里的 FROM 误解析成表名报"无 public.4 表权限"）。
--    本脚本已全部规避：用 substr() 不用 substring(... from ...)，
--    用 DO 块 + ALTER SEQUENCE RESTART 不用 SELECT setval()，
--    回填语句以 UPDATE 开头不以 WITH 开头。
-- ============================================================================

BEGIN;

CREATE SEQUENCE IF NOT EXISTS public.work_item_no_seq;
CREATE SEQUENCE IF NOT EXISTS public.artifact_no_seq;

-- 所有权移交：见上方"执行须知"第 1 条。gateai_codriver_rw 是 codrive 库的应用
-- 读写角色；换库/换环境时同步改这里。同库的 bug_seq 之所以一直没这问题，是因为
-- 它当年由应用角色自建——不是因为 BUG- 的取号写在 Go 侧（bug_logic.go 同样调
-- SELECT nextval('bug_seq')）。取号写在 Go 还是列默认值，都以同一个连库角色身份
-- 执行 nextval，换写法躲不掉，只有授权能解决。
ALTER SEQUENCE public.work_item_no_seq OWNER TO gateai_codriver_rw;
ALTER SEQUENCE public.artifact_no_seq  OWNER TO gateai_codriver_rw;

ALTER TABLE public.work_items     ADD COLUMN IF NOT EXISTS work_item_no character varying;
ALTER TABLE public.task_artifacts ADD COLUMN IF NOT EXISTS artifact_no  character varying;

COMMENT ON COLUMN public.work_items.work_item_no IS
    'Human-readable work item number (WI-<n>), assigned from work_item_no_seq. REQ-3774.';
COMMENT ON COLUMN public.task_artifacts.artifact_no IS
    'Human-readable artifact number (ART-<n>), assigned from artifact_no_seq. REQ-3774.';

-- 回填：按 created_at, id 排序分配，让编号顺序与创建顺序一致。
-- 已经有编号的行不动，所以本迁移可重复执行。
--
-- row_number() 从 1 开始，所以**必须加上当前已用最大编号作为偏移**——否则
-- 上一次只跑了一半、或默认值已经发过几个号的情况下，这次回填会从 WI-1 重新发，
-- 与存量编号正面撞车，唯一索引直接报错。
UPDATE public.work_items w
SET work_item_no = 'WI-' || (numbered.seq + numbered.base)
FROM (
    SELECT id,
           row_number() OVER (ORDER BY created_at, id) AS seq,
           (SELECT COALESCE(MAX(substr(work_item_no, 4)::bigint), 0)
              FROM public.work_items) AS base
    FROM public.work_items
    WHERE work_item_no IS NULL
) numbered
WHERE w.id = numbered.id;

UPDATE public.task_artifacts a
SET artifact_no = 'ART-' || (numbered.seq + numbered.base)
FROM (
    SELECT id,
           row_number() OVER (ORDER BY created_at, id) AS seq,
           (SELECT COALESCE(MAX(substr(artifact_no, 5)::bigint), 0)
              FROM public.task_artifacts) AS base
    FROM public.task_artifacts
    WHERE artifact_no IS NULL
) numbered
WHERE a.id = numbered.id;

-- 新建的行由**数据库默认值**自动取号，Go 侧一行都不用改。
--
-- 这么做不是图省事：work_items 的 model 是 go-zero 生成的，插入语句按列位置硬编码
-- （insert into ... values ($1..$18)），字段名对不上不会报错、只会静默错位——
-- 这个坑本仓已经踩过一次（见 reference：go-zero 行扫描按列位置不看 db tag）。
-- 而且工作项与产物的写入路径不止一条（建需求 / 建 Bug / 质量审查 / 协同评估），
-- 靠 Go 逐个补取号，漏一条就是一批没编号的行。默认值挂在列上，任何插入路径都覆盖得到。
--
-- 编号不补零，所以 WI-99999 之后自然进位成 WI-100000（列无长度上限、序列是 bigint，
-- 解析正则 ^(?i:WI-)?\d+$ 也不限位数）。代价是字符串序 ≠ 数字序，
-- 因此**不要**对这两列做 ORDER BY——排序一律走 created_at / id。
ALTER TABLE public.work_items
    ALTER COLUMN work_item_no SET DEFAULT ('WI-' || nextval('public.work_item_no_seq'));
ALTER TABLE public.task_artifacts
    ALTER COLUMN artifact_no SET DEFAULT ('ART-' || nextval('public.artifact_no_seq'));

-- 序列推到已用最大值之后，新建的行不会和回填出来的编号撞车。
-- 用 DO 块 + ALTER SEQUENCE RESTART，不用 SELECT setval()——后者是裸 SELECT，
-- 会被只收 DML/DDL 的 DBA 平台拒掉（见"执行须知"第 3 条）。
DO $$
DECLARE
    max_no bigint;
BEGIN
    SELECT COALESCE(MAX(substr(work_item_no, 4)::bigint), 0)
      INTO max_no FROM public.work_items;
    EXECUTE format('ALTER SEQUENCE public.work_item_no_seq RESTART WITH %s', max_no + 1);

    SELECT COALESCE(MAX(substr(artifact_no, 5)::bigint), 0)
      INTO max_no FROM public.task_artifacts;
    EXECUTE format('ALTER SEQUENCE public.artifact_no_seq RESTART WITH %s', max_no + 1);
END $$;

COMMIT;

-- 唯一索引单独建、不进事务：CONCURRENTLY 不能在事务块里跑。
-- 两张表都很小，其实普通索引也够快；用 CONCURRENTLY 是为了生产上执行时不锁写。
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS ux_work_items_work_item_no
    ON public.work_items (work_item_no) WHERE work_item_no IS NOT NULL;
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS ux_task_artifacts_artifact_no
    ON public.task_artifacts (artifact_no) WHERE artifact_no IS NOT NULL;

-- 刻意**不加** NOT NULL 约束：
-- 编号列允许为空是子需求 A 的兜底方案（技术方案 §3.4）——万一回填没跑或跑了一半，
-- 加了 NOT NULL 会让所有新建工作项直接失败，把一个"读起来不方便"的问题
-- 升级成"平台写不进去"。解析器对空编号的对象只接受 uuid，能力自然降级。
--
-- 这条兜底在 2026-09-14 那次事故里真的救了场：应急止血就是
--   ALTER TABLE public.work_items     ALTER COLUMN work_item_no DROP DEFAULT;
--   ALTER TABLE public.task_artifacts ALTER COLUMN artifact_no  DROP DEFAULT;
-- 写入立刻恢复、存量编号全保留（唯一索引是 WHERE ... IS NOT NULL 的部分索引，
-- NULL 不参与），只有新行暂时没编号。补好权限后再把默认值加回来，
-- 然后重跑一次上面的回填语句给空窗期那批行补号。
