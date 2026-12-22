package collection

import (
	"encoding/json"
	"reflect"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestConnectionOptionsJSONArrays(t *testing.T) {
	for _, allowed := range []string{"", "192.0.2.0/24:22"} {
		t.Run(allowed, func(t *testing.T) {
			s, err := NewService(nil, nil, t.TempDir(), allowed)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(s.ConnectionOptions())
			if err != nil {
				t.Fatal(err)
			}
			var result map[string]json.RawMessage
			if err := json.Unmarshal(raw, &result); err != nil {
				t.Fatal(err)
			}
			for _, field := range []string{"targets", "host_keys", "client_keys"} {
				if len(result[field]) == 0 || result[field][0] != '[' {
					t.Fatalf("%s 必须为数组，实际为 %s", field, result[field])
				}
			}
		})
	}
}

func TestConnectionOptionsKeepSortedNames(t *testing.T) {
	signer := testSigner(t)
	s := Service{access: access{
		hosts:   map[string]ssh.PublicKey{"z.pub": signer.PublicKey(), "a.pub": signer.PublicKey()},
		clients: map[string]ssh.Signer{"z": signer, "a": signer},
	}}
	options := s.ConnectionOptions()
	if !reflect.DeepEqual(options.Hosts, []string{"a.pub", "z.pub"}) ||
		!reflect.DeepEqual(options.Clients, []string{"a", "z"}) {
		t.Fatalf("密钥名称顺序不稳定：%+v", options)
	}
}
