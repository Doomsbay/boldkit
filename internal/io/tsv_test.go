package io

import (
	"strings"
	"testing"
)

func TestParseTSVBlankLinesBOMAndFinalCR(t *testing.T) {
	input := "\xEF\xBB\xBFprocessid\tmarker_code\tnuc\r\n" +
		"\r\n" +
		"P1\tCOI-5P\tACGT\r\n" +
		"\n" +
		"P2\tCOI-5P\t\r\n" +
		"\n\r\n" +
		"P3\tmatK\tTTGA\r"
	want := []struct {
		line   int64
		fields string
	}{
		{1, "processid|marker_code|nuc"},
		{3, "P1|COI-5P|ACGT"},
		{5, "P2|COI-5P|"},
		{8, "P3|matK|TTGA"},
	}

	for _, chunk := range []int{0, 7} {
		opts := DefaultOptions()
		opts.StrictColumns = true
		opts.ChunkSize = chunk
		opts.BatchLines = 1
		var got []Row
		err := ParseTSV(strings.NewReader(input), opts, func(row Row) error {
			got = append(got, copyRow(row))
			return nil
		})
		if err != nil {
			t.Fatalf("chunk %d: ParseTSV: %v", chunk, err)
		}
		if len(got) != len(want) {
			t.Fatalf("chunk %d: got %d rows, want %d", chunk, len(got), len(want))
		}
		for i, w := range want {
			fields := make([]string, len(got[i].Fields))
			for j, f := range got[i].Fields {
				fields[j] = string(f)
			}
			if got[i].Line != w.line || strings.Join(fields, "|") != w.fields {
				t.Errorf("chunk %d row %d = line %d %q, want line %d %q", chunk, i, got[i].Line, strings.Join(fields, "|"), w.line, w.fields)
			}
		}
	}
}
