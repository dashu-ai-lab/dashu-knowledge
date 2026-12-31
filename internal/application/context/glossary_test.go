package contextapp

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

func glossaryCreate() contextdomain.GlossaryCreate {
	return contextdomain.GlossaryCreate{ScopeKind: contextdomain.ScopePersonal,
		ScopeRef: "alice", Language: "zh-CN", Term: "部署", Definition: "部署说明",
		Synonyms: []string{"发布"}, SourceRef: sampleRef("source-01")}
}

func sampleRef(id string) contextdomain.Ref {
	return contextdomain.Ref{ID: id, VersionID: "ver-01",
		Digest: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
}

func command(key string) Command { return Command{Key: key, Digest: DigestOf([]byte(key))} }

// TestCreateGlossary 覆盖创建回执、Location、强标签与重复有效词项拒绝。
func TestCreateGlossary(t *testing.T) {
	svc, st, au := newFakes()
	cmd := command("key-01")
	out, err := svc.CreateGlossary(context.Background(), testScope(), cmd, glossaryCreate())
	if err != nil || !out.Created || out.ETag == "" || out.Location == "" ||
		!strings.Contains(string(out.Receipt), "definition") {
		t.Fatalf("创建回执不符: %+v / %v", out, err)
	}
	if st.writes != 1 || au.verifies == 0 {
		t.Fatalf("写入或验权次数不符: %d/%d", st.writes, au.verifies)
	}
	if _, err = svc.CreateGlossary(context.Background(), testScope(), command("key-02"),
		glossaryCreate()); err != specconst.ConflictState {
		t.Fatalf("重复有效词项未拒绝: %v", err)
	}
}

// TestPatchGlossary 覆盖混改、条件失配与失效回执正文隔离。
func TestPatchGlossary(t *testing.T) {
	text, synonyms := "新说明", []string{"上线"}
	cases := []struct {
		name string
		in   contextdomain.GlossaryPatch
		tag  string
		want error
	}{
		{"混改", contextdomain.GlossaryPatch{State: contextdomain.StateInvalidated,
			Definition: &text}, "", specconst.Invalid},
		{"条件失配", contextdomain.GlossaryPatch{Definition: &text}, `"ver-old"`, specconst.Precondition},
		{"缺强标签", contextdomain.GlossaryPatch{Definition: &text}, "", specconst.Missing},
		{"弱标签", contextdomain.GlossaryPatch{Definition: &text}, `W/"x"`, specconst.Invalid},
		{"合法内容修改", contextdomain.GlossaryPatch{Synonyms: &synonyms}, "", nil},
		{"合法失效", contextdomain.GlossaryPatch{State: contextdomain.StateInvalidated}, "", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, st, _ := newFakes()
			base, err := svc.CreateGlossary(context.Background(), testScope(), command("key-01"),
				glossaryCreate())
			if err != nil {
				t.Fatal(err)
			}
			cmd := command("key-02")
			cmd.NeedsIfMatch = true
			if c.tag == "" && (c.name == "合法内容修改" || c.name == "合法失效") {
				cmd.IfMatch = `"` + base.ETag + `"`
			} else {
				cmd.IfMatch = c.tag
			}
			out, err := svc.PatchGlossary(context.Background(), testScope(), base.EntryID,
				cmd, c.in)
			if err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
			if c.name == "合法失效" && (strings.Contains(string(out.Receipt), "definition") ||
				strings.Contains(string(out.Receipt), "synonyms")) {
				t.Fatalf("失效回执泄露正文: %s", out.Receipt)
			}
			if c.name == "合法失效" && st.writes != 2 {
				t.Fatal("失效未同事务切换版本")
			}
		})
	}
}

// TestEnvelopeFaultCarriesCode 核对回执序列化失败时内部异常带错误码与描述。
func TestEnvelopeFaultCarriesCode(t *testing.T) {
	_, err := envelope(map[string]any{"bad": make(chan int)})
	if err == nil {
		t.Fatal("不可序列化回执应失败")
	}
	var code specconst.Fault
	if !errors.As(err, &code) || code != specconst.Internal ||
		!strings.HasPrefix(err.Error(), strconv.Itoa(int(code))) ||
		!strings.Contains(err.Error(), code.Message()) {
		t.Fatalf("回执异常缺错误码或描述: %v", err)
	}
}
