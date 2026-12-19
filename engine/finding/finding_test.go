package finding

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/Double-Cloth/NetSentinel/engine/event"
)

// 独立复现旧版对象排序和数字编码，保护已有指纹与证据摘要。
func legacyDigest(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var normalized any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&normalized); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(normalized); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
	return hex.EncodeToString(sum[:])
}

func TestSealCompatibility(t *testing.T) {
	for _, text := range []string{"test", "<>&\u2028\u2029\n", "非 ASCII\t\x00", "😀", "\xff"} {
		f := Finding{
			DatasetID: "batch", RuleID: "rule", RuleVersion: 2, SpecHash: "spec", SemanticsVersion: "1.0.0",
			GroupValues: []any{text, int64(9007199254740993)}, TriggerEventID: "trigger",
			UniqueValues: []any{int64(9223372036854775807), text},
			StageCounts:  map[string]int{"start": 1, "finish": 1},
			Evidence:     []Evidence{{EventID: text, EventIndex: 2, TimeUS: -1, RawRef: event.RawRef{FileID: text}, StageID: "start"}},
		}
		f.Fingerprint = legacyDigest(t, []any{"finding-v1", f.DatasetID, f.RuleID, f.RuleVersion, f.SpecHash, f.SemanticsVersion, f.GroupValues, f.TriggerEventID})
		wantID, wantDigest := f.Fingerprint, legacyDigest(t, f)
		for range 2 {
			if err := f.Seal(); err != nil || f.Fingerprint != wantID || f.ResultDigest != wantDigest {
				t.Fatalf("封存结果不兼容 %q %v", text, err)
			}
		}
	}
}
