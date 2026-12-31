package contextdomain

import (
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

func glossaryEntry() GlossaryEntry {
	return GlossaryEntry{EntryID: "gle-01", VersionID: "ver-01", Digest: sampleDigest,
		ScopeKind: ScopePersonal, ScopeRef: "alice", Language: "zh-CN", Term: "部署",
		Definition: "部署说明", Synonyms: []string{"发布"}, SourceRef: sampleRef(),
		State: StateActive}
}

func memoryEntry() MemoryEntry {
	return MemoryEntry{EntryID: "mem-01", VersionID: "ver-01", Digest: sampleDigest,
		ScopeKind: ScopePersonal, ScopeRef: "alice", SourceRef: sampleRef(),
		ContentRef: sampleRef(), Content: "短文本", Confidence: "0.75",
		ExpiresAt: "2027-01-01T00:00:00Z", State: StateActive}
}

// TestGlossaryVersionInvariants 版本必须推进、摘要合法，失效回执不带正文。
func TestGlossaryVersionInvariants(t *testing.T) {
	text, synonyms := "新说明", []string{"上线"}
	cases := []struct {
		name, version, digest string
		base                  GlossaryEntry
		invalidate            bool
		want                  error
	}{
		{"内容修改", "ver-02", sampleDigest, glossaryEntry(), false, nil},
		{"失效", "ver-02", sampleDigest, glossaryEntry(), true, nil},
		{"版本未推进", "ver-01", sampleDigest, glossaryEntry(), false, specconst.ConflictState},
		{"摘要非法", "ver-02", "bad", glossaryEntry(), false, specconst.ConflictState},
		{"已失效再改", "ver-02", sampleDigest, func() GlossaryEntry {
			e := glossaryEntry()
			e.State = StateInvalidated
			return e
		}(), false, specconst.ConflictState},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var next GlossaryEntry
			var err error
			if c.invalidate {
				next, _, err = c.base.Invalidate(c.version, c.digest)
			} else {
				next, _, err = c.base.NextVersion(c.version, c.digest,
					GlossaryContentChange{Definition: &text, Synonyms: &synonyms})
			}
			if err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
			if c.want != nil {
				return
			}
			if next.EntryID != c.base.EntryID || next.ScopeKind != c.base.ScopeKind ||
				next.ScopeRef != c.base.ScopeRef || next.Language != c.base.Language ||
				next.Term != c.base.Term || next.SourceRef != c.base.SourceRef ||
				next.VersionID != c.version {
				t.Fatalf("稳定标识或范围被改写: %+v", next)
			}
			if c.invalidate && (next.State != StateInvalidated || next.Definition != "" ||
				len(next.Synonyms) != 0) {
				t.Fatalf("失效回执泄露正文: %+v", next)
			}
			if !c.invalidate && (next.State != StateActive || next.Definition != text) {
				t.Fatalf("内容修改未生效: %+v", next)
			}
		})
	}
}

// TestMemoryVersionInvariants 纠正沿用范围/期限/置信度，纠正与失效回执不带正文。
func TestMemoryVersionInvariants(t *testing.T) {
	text := "新短文本"
	cases := []struct {
		name, version string
		invalidate    bool
		want          error
	}{
		{"纠正", "ver-02", false, nil},
		{"失效", "ver-02", true, nil},
		{"版本未推进", "ver-01", false, specconst.ConflictState},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			base := memoryEntry()
			var rev MemoryRevision
			var err error
			if c.invalidate {
				rev, err = base.Invalidate(c.version, sampleDigest)
			} else {
				rev, err = base.Correct(c.version, sampleDigest,
					MemoryContentChange{Content: &text})
			}
			if err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
			if c.want != nil {
				return
			}
			if rev.Receipt.Content != "" || rev.Receipt.ScopeKind != base.ScopeKind ||
				rev.Receipt.ExpiresAt != base.ExpiresAt || rev.Receipt.Confidence != base.Confidence ||
				rev.Receipt.EntryID != base.EntryID || rev.Transition.PreviousVersionID != base.VersionID {
				t.Fatalf("回执或沿用字段不符: %+v", rev)
			}
			if c.invalidate && (rev.Stored.Content != "" || rev.Stored.State != StateInvalidated) {
				t.Fatalf("失效写入复活旧正文: %+v", rev.Stored)
			}
			if !c.invalidate && (rev.Stored.Content != text || rev.Stored.State != StateActive) {
				t.Fatalf("纠正写入内容不符: %+v", rev.Stored)
			}
		})
	}
}
