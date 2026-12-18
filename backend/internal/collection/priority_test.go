package collection

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSourceAttentionOrderBeforePaging(t *testing.T) {
	dir := t.TempDir()
	s, _, _ := setupSFTPCollection(t, dir, filepath.Join(dir, "test.log"), filepath.Join(dir, "generation"))
	now := time.Date(2026, 11, 26, 3, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	for _, tc := range []struct {
		name                string
		enabled, backlogged bool
		code                string
		due                 int
	}{
		{"a-disabled", false, false, "SOURCE_TIMEOUT", -60},
		{"b-healthy", true, false, "", -30},
		{"c-late", true, false, "", -31},
		{"d-backlog", true, true, "", 20},
		{"z-failed", true, false, "SOURCE_TIMEOUT", 20},
	} {
		if _, err := s.db.Exec(`INSERT INTO log_sources(id,source_ref,binding_hash,name,enabled,interval_seconds,format,year,timezone,row_version,
			last_error,backlogged,next_at,last_success_at) VALUES(?,?,?,?,?,30,'ssh_rfc3339',0,'',1,?,?,?,?)`,
			tc.name, tc.name, strings.Repeat("0", 64), tc.name, tc.enabled, tc.code, tc.backlogged,
			now.Add(time.Duration(tc.due)*time.Second).UnixMicro(), now.Add(-time.Minute).UnixMicro()); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.List(t.Context(), 1, 0, SourceFilter{})
	if err != nil || len(list.Items) != 1 || list.Items[0].Name != "a-disabled" {
		t.Fatal(list, err)
	}
	filtered, err := s.List(t.Context(), 1, 0, SourceFilter{Health: "backlogged", Search: "LATE", Format: "ssh_rfc3339"})
	if err != nil || len(filtered.Items) != 1 || filtered.Items[0].Name != "c-late" || filtered.HasMore {
		t.Fatal(filtered, err)
	}
	for offset, want := range []string{"failed", "backlogged", "backlogged", "healthy", "disabled"} {
		page, err := s.List(t.Context(), 1, offset, SourceFilter{Attention: true})
		if err != nil || len(page.Items) != 1 || page.Items[0].Health != want || page.Items[0].LastSuccessAge == nil ||
			*page.Items[0].LastSuccessAge != 60000000 || page.HasMore != (offset < 4) {
			t.Fatal(page, err)
		}
	}
}
