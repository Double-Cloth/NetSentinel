package pagination

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestPageLookahead(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, n := range []int{0, 1, 2, 3} {
		rows, err := db.Query("SELECT 1 UNION ALL SELECT 2 UNION ALL SELECT '额外一行无需解码' LIMIT ?", n)
		if err != nil {
			t.Fatal(err)
		}
		page := New[int](2, 0)
		for page.Next(rows) {
			var value int
			if err := rows.Scan(&value); err != nil {
				t.Fatal(err)
			}
			page.Items = append(page.Items, value)
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
		if rows.Err() != nil || page.Items == nil || len(page.Items) != min(n, 2) || page.HasMore != (n > 2) {
			t.Fatalf("读取 %d 行得到 %+v，错误 %v", n, page, rows.Err())
		}
	}
}
