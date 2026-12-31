package contextapp

import (
	"context"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// TestSourceEventBranch 只接受源权威可证修订；自报事件、错修订与乱序重放均阻断。
func TestSourceEventBranch(t *testing.T) {
	cases := []struct {
		name      string
		event     string
		revErr    error
		replay    bool
		want      error
		revisions int
		writes    int
	}{
		{"源权威可证事件", "event-01", nil, false, nil, 1, 2},
		{"自报事件", "", nil, false, specconst.Missing, 0, 1},
		{"错修订", "event-wrong", specconst.NotFound, false, specconst.NotFound, 1, 1},
		{"乱序重放", "event-01", nil, true, specconst.NotFound, 2, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, st, au := newFakes()
			au.revisionErr = c.revErr
			base, err := svc.CreateMemory(context.Background(), testScope(), command("key-01"), memoryCreate())
			if err != nil {
				t.Fatal(err)
			}
			in := contextdomain.MemoryInvalidation{Reason: "来源已撤权", SourceEventID: c.event}
			cmd := command("key-02")
			cmd.EntryID, cmd.Memory = base.EntryID, true
			if c.replay {
				if _, err = svc.InvalidateMemoryBySourceEvent(context.Background(), testScope(),
					base.EntryID, cmd, in); err != nil {
					t.Fatal(err)
				}
			}
			second := cmd
			if c.replay {
				second = command("key-03")
			}
			_, err = svc.InvalidateMemoryBySourceEvent(context.Background(), testScope(),
				base.EntryID, second, in)
			if err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
			if au.revisions != c.revisions {
				t.Fatalf("源修订核验次数=%d 期望=%d", au.revisions, c.revisions)
			}
			if st.writes != c.writes {
				t.Fatalf("条件写次数=%d 期望=%d", st.writes, c.writes)
			}
		})
	}
}

// TestSourceEventDoesNotBypassBFFBranch 普通分支不得用事件坐标代替强标签或批准。
func TestSourceEventDoesNotBypassBFFBranch(t *testing.T) {
	svc, _, _ := newFakes()
	base, err := svc.CreateMemory(context.Background(), testScope(), command("key-01"), memoryCreate())
	if err != nil {
		t.Fatal(err)
	}
	cmd := command("key-02")
	cmd.EntryID, cmd.Memory = base.EntryID, true
	_, err = svc.InvalidateMemory(context.Background(), testScope(), base.EntryID, cmd,
		contextdomain.MemoryInvalidation{Reason: "撤权", SourceEventID: "event-01"})
	if err != specconst.Forbidden {
		t.Fatalf("自报事件绕过了条件写: %v", err)
	}
}
