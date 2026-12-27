package engineasset

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
)

type parityFixture struct {
	Cases []struct {
		Name          string `json:"name"`
		Ext           string `json:"ext"`
		DataBase64    string `json:"dataBase64"`
		Want          string `json:"want"`
		WantExtension string `json:"wantExtension,omitempty"`
	} `json:"cases"`
}

func TestSharedParityCorpus(t *testing.T) {
	raw, err := os.ReadFile("testdata/parity_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture parityFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("empty parity corpus")
	}
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			data, err := base64.StdEncoding.DecodeString(tc.DataBase64)
			if err != nil {
				t.Fatal(err)
			}
			got := Validate("fixture."+tc.Ext, data)
			gotReason := ""
			gotExt := ""
			if got != nil {
				gotReason = got.Reason
				gotExt = got.Extension
			}
			if gotReason != tc.Want {
				t.Fatalf("Validate(fixture.%s) = %q, want %q", tc.Ext, gotReason, tc.Want)
			}
			if tc.WantExtension != "" && gotExt != tc.WantExtension {
				t.Fatalf("Validate(fixture.%s) extension = %q, want %q", tc.Ext, gotExt, tc.WantExtension)
			}
		})
	}
}
