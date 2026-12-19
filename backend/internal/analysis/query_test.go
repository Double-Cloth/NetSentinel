package analysis

import (
	"errors"
	"testing"
)

func TestEvidencePageMatchesPublishedSnapshot(t *testing.T) {
	s, store, alert, _ := actionFixture(t)
	ctx := t.Context()
	for _, offset := range []int{0, 2, 4, 5, 20} {
		page, err := s.Evidence(ctx, alert.ID, Filter{Limit: 2, Offset: offset})
		if err != nil || len(page.Items) != min(2, max(0, 5-offset)) || page.HasMore != (offset+2 < 5) {
			t.Fatal(offset, page, err)
		}
	}
	if _, err := s.Evidence(ctx, "missing", Filter{Limit: 2}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	// 仅在测试库模拟损坏。缺失尾行与阶段错位都不能被当作正常结果。
	if _, err := store.DB.Exec(`DROP TRIGGER alert_evidence_no_update;
		DROP TRIGGER alert_evidence_no_delete;
		UPDATE alert_evidence SET stage_id='finish' WHERE ordinal=1;
		DELETE FROM alert_evidence WHERE ordinal=5`); err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int{0, 2, 4} {
		if _, err := s.Evidence(ctx, alert.ID, Filter{Limit: 2, Offset: offset}); !errors.Is(err, errInconsistent) {
			t.Fatal(offset, err)
		}
	}
}
