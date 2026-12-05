package io

import (
	"strings"
	"testing"
)

func TestParseFastaRecords(t *testing.T) {
	input := "\n>P1 COI-5P sample\nACGT\nNN-R\n\n>P2\n>P3\r\nacgt\r\n"
	var got []FASTARecord
	err := ParseFasta(strings.NewReader(input), func(rec FASTARecord) error {
		got = append(got, rec)
		return nil
	})
	if err != nil {
		t.Fatalf("ParseFasta: %v", err)
	}
	want := []FASTARecord{
		{ID: "P1", Seq: []byte("ACGTNN-R")},
		{ID: "P2", Seq: []byte{}},
		{ID: "P3", Seq: []byte("acgt")},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d records %+v, want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i].ID != want[i].ID || string(got[i].Seq) != string(want[i].Seq) {
			t.Errorf("record %d = {%s %q}, want {%s %q}", i, got[i].ID, got[i].Seq, want[i].ID, want[i].Seq)
		}
	}
}

func TestParseFastaRejectsMalformedHeaders(t *testing.T) {
	cases := map[string]struct {
		input string
		want  string
	}{
		"empty header":           {">P1\nACGT\n>\nTTTT\n>P2\nGGGG\n", "line 3: empty header"},
		"whitespace header":      {">P1\nACGT\n>  \t\nTTTT\n", "line 3: empty header"},
		"data before any header": {"TTTT\n>P1\nACGT\n", "line 1: sequence data before the first header"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var ids []string
			err := ParseFasta(strings.NewReader(tc.input), func(rec FASTARecord) error {
				if strings.Contains(string(rec.Seq), "TTTT") {
					t.Errorf("record %s absorbed sequence from a malformed record: %q", rec.ID, rec.Seq)
				}
				ids = append(ids, rec.ID)
				return nil
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q (records seen: %v)", err, tc.want, ids)
			}
		})
	}
}
