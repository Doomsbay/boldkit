package cmd

import "testing"

func TestRejectRemovedSplitFlags(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		wantErr bool
	}{
		{[]string{"-heldout-frac", "0.3"}, true},
		{[]string{"--test-cap=5"}, true},
		{[]string{"-input", "x.fasta", "-seen-min-records=2"}, true},
		{[]string{"-input", "x.fasta", "-include-species", "keep.txt"}, false},
		{[]string{"-input", "--", "-test-frac"}, false},
	} {
		if err := rejectRemovedSplitFlags(tc.args); (err != nil) != tc.wantErr {
			t.Errorf("rejectRemovedSplitFlags(%q) error = %v, want error %v", tc.args, err, tc.wantErr)
		}
	}
}
