package contextapp

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// TestReplayKeepsOriginalKey 覆盖同键同参恢复、异参、回执丢失、批准未决与撤权重放。
func TestReplayKeepsOriginalKey(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*fakeStore, *fakeAuthority)
		cmd    func(Command) Command
		want   error
	}{
		{"同键同参恢复", func(*fakeStore, *fakeAuthority) {}, func(c Command) Command { return c }, nil},
		{"同键异参", func(*fakeStore, *fakeAuthority) {}, func(c Command) Command {
			c.Digest = DigestOf([]byte("other"))
			return c
		}, specconst.KeyMismatch},
		{"回执丢失恢复", func(f *fakeStore, _ *fakeAuthority) {
			op := f.operations[keyOf(opGlossaryCreate, "key-01")]
			op.Receipt = nil
			f.operations[keyOf(opGlossaryCreate, "key-01")] = op
		}, func(c Command) Command { return c }, specconst.ConflictState},
		{"批准未决", func(f *fakeStore, _ *fakeAuthority) {
			op := f.operations[keyOf(opGlossaryCreate, "key-01")]
			op.State = statePending
			f.operations[keyOf(opGlossaryCreate, "key-01")] = op
		}, func(c Command) Command { return c }, specconst.ConflictState},
		{"撤权后重放", func(_ *fakeStore, a *fakeAuthority) {
			a.verifyErr = specconst.Forbidden
		}, func(c Command) Command { return c }, specconst.Forbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, st, au := newFakes()
			base := command("key-01")
			first, err := svc.CreateGlossary(context.Background(), testScope(), base, glossaryCreate())
			if err != nil {
				t.Fatal(err)
			}
			c.mutate(st, au)
			out, err := svc.CreateGlossary(context.Background(), testScope(), c.cmd(base), glossaryCreate())
			if err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
			if c.want == nil && string(out.Receipt) != string(first.Receipt) {
				t.Fatal("同键同参未恢复原回执")
			}
			if c.want != nil && strings.Contains(string(out.Receipt), "definition") {
				t.Fatalf("失败重放泄露旧正文: %s", out.Receipt)
			}
			if c.name == "批准未决" && au.approvals != 0 {
				t.Fatal("未决命令不得重复消费批准")
			}
		})
	}
}

// TestApprovalBinding 共享范围必须绑定批准，批准未决不能冒充成功。
func TestApprovalBinding(t *testing.T) {
	svc, _, au := newFakes()
	au.approvalErr = specconst.PolicyDown
	in := glossaryCreate()
	in.ScopeKind, in.ApprovalRef = contextdomain.ScopeTeam, "approval-01"
	if _, err := svc.CreateGlossary(context.Background(), testScope(), command("key-01"),
		in); err != specconst.PolicyDown || au.approvals != 1 {
		t.Fatalf("批准绑定核对失败: %v / %d", err, au.approvals)
	}
}

// concurrentCalls 是本组竞态用例的统一并发度，便于调用计数复核。
const concurrentCalls = 8

// concurrentRun 并发执行同一动作，按原始下标汇总结果，不共享可写结果槽。
func concurrentRun(fn func(int) error) []error {
	out := make([]error, concurrentCalls)
	var wg sync.WaitGroup
	for i := 0; i < concurrentCalls; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			out[i] = fn(i)
		}(i)
	}
	wg.Wait()
	return out
}

// countError 统计某项已登记结果出现次数；成功用 nil 表示。
func countError(errs []error, want error) int {
	count := 0
	for _, err := range errs {
		if err == want {
			count++
		}
	}
	return count
}

// concurrencyCase 声明一项竞态场景的构造、预期结果与精确调用计数。
type concurrencyCase struct {
	name                            string
	run                             func(*testing.T) ([]error, *fakeStore, *fakeAuthority)
	want                            error
	successes, writes               int
	approvals, revisions, minVerify int
}

// TestConcurrentMaintenanceOutcomes 覆盖版本切换竞态、批准重放、源事件乱序与撤权重放。
func TestConcurrentMaintenanceOutcomes(t *testing.T) {
	cases := []concurrencyCase{
		{"同键版本切换竞态", concurrentVersionSwitch, nil, concurrentCalls, 1, 0, 0,
			concurrentCalls},
		{"批准重放", concurrentApprovalReplay, nil, concurrentCalls, 1, 1, 0,
			concurrentCalls},
		{"源事件乱序", concurrentSourceEvent, nil, 1, 2, 0, concurrentCalls,
			concurrentCalls},
		{"撤权后重放", concurrentRevokedReplay, specconst.Forbidden, concurrentCalls, 1, 0, 0,
			concurrentCalls},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			errs, st, au := c.run(t)
			if countError(errs, c.want) != c.successes {
				t.Fatalf("并发结果不符: %v 期望 %d 个 %v", errs, c.successes, c.want)
			}
			if st.writes != c.writes || au.approvals != c.approvals ||
				au.revisions != c.revisions || au.verifies < c.minVerify {
				t.Fatalf("调用计数或业务写入不符: 写入=%d 批准=%d 源修订=%d 验权=%d",
					st.writes, au.approvals, au.revisions, au.verifies)
			}
		})
	}
}

// concurrentVersionSwitch 先提交一次，再并发按原键重放版本切换。
func concurrentVersionSwitch(t *testing.T) ([]error, *fakeStore, *fakeAuthority) {
	t.Helper()
	svc, st, au := newFakes()
	if _, err := svc.CreateGlossary(context.Background(), testScope(),
		command("key-01"), glossaryCreate()); err != nil {
		t.Fatal(err)
	}
	return concurrentRun(func(int) error {
		_, err := svc.CreateGlossary(context.Background(), testScope(),
			command("key-01"), glossaryCreate())
		return err
	}), st, au
}

// concurrentApprovalReplay 共享范围批准后并发重放，批准不得重复消费。
func concurrentApprovalReplay(t *testing.T) ([]error, *fakeStore, *fakeAuthority) {
	t.Helper()
	svc, st, au := newFakes()
	in := glossaryCreate()
	in.ScopeKind, in.ApprovalRef = contextdomain.ScopeTeam, "approval-01"
	if _, err := svc.CreateGlossary(context.Background(), testScope(),
		command("key-01"), in); err != nil {
		t.Fatal(err)
	}
	return concurrentRun(func(int) error {
		_, err := svc.CreateGlossary(context.Background(), testScope(),
			command("key-01"), in)
		return err
	}), st, au
}

// concurrentSourceEvent 同一源事件按不同原键乱序重放，只准一次版本切换。
func concurrentSourceEvent(t *testing.T) ([]error, *fakeStore, *fakeAuthority) {
	t.Helper()
	svc, st, au := newFakes()
	base, err := svc.CreateMemory(context.Background(), testScope(),
		command("key-01"), memoryCreate())
	if err != nil {
		t.Fatal(err)
	}
	return concurrentRun(func(i int) error {
		cmd := command("key-event-" + strconv.Itoa(i))
		cmd.EntryID, cmd.Memory = base.EntryID, true
		_, err := svc.InvalidateMemoryBySourceEvent(context.Background(), testScope(),
			base.EntryID, cmd, contextdomain.MemoryInvalidation{
				Reason: "来源已撤权", SourceEventID: "event-01"})
		return err
	}), st, au
}

// concurrentRevokedReplay 撤权后并发重放，全部阻断且不产生新业务写入。
func concurrentRevokedReplay(t *testing.T) ([]error, *fakeStore, *fakeAuthority) {
	t.Helper()
	svc, st, au := newFakes()
	if _, err := svc.CreateGlossary(context.Background(), testScope(),
		command("key-01"), glossaryCreate()); err != nil {
		t.Fatal(err)
	}
	au.verifyErr = specconst.Forbidden
	return concurrentRun(func(int) error {
		_, err := svc.CreateGlossary(context.Background(), testScope(),
			command("key-01"), glossaryCreate())
		return err
	}), st, au
}
