package io

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/apache/arrow/go/v18/arrow"
	"github.com/apache/arrow/go/v18/arrow/array"
	"github.com/apache/arrow/go/v18/arrow/memory"
	"github.com/apache/arrow/go/v18/parquet"
	"github.com/apache/arrow/go/v18/parquet/pqarrow"
)

type countingProgress struct{ n int }

func (p *countingProgress) Increment() { p.n++ }
func (p *countingProgress) Finish()    {}

func TestParquetNestedSchemaAcrossRowGroups(t *testing.T) {
	mem := memory.NewGoAllocator()
	metaType := arrow.StructOf(
		arrow.Field{Name: "a", Type: arrow.BinaryTypes.String},
		arrow.Field{Name: "b", Type: arrow.BinaryTypes.String},
	)
	schema := arrow.NewSchema([]arrow.Field{
		{Name: "processid", Type: arrow.BinaryTypes.String},
		{Name: "meta", Type: metaType},
		{Name: "nuc", Type: arrow.BinaryTypes.String},
	}, nil)
	b := array.NewRecordBuilder(mem, schema)
	defer b.Release()
	meta := b.Field(1).(*array.StructBuilder)
	for _, id := range []string{"P1", "P2", "P3", "P4", "P5"} {
		b.Field(0).(*array.StringBuilder).Append(id)
		meta.Append(true)
		meta.FieldBuilder(0).(*array.StringBuilder).Append("x")
		meta.FieldBuilder(1).(*array.StringBuilder).Append("y")
		b.Field(2).(*array.StringBuilder).Append("ACGT" + id)
	}
	rec := b.NewRecord()
	defer rec.Release()

	path := filepath.Join(t.TempDir(), "nested.parquet")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	pw, err := pqarrow.NewFileWriter(schema, f, parquet.NewWriterProperties(parquet.WithMaxRowGroupLength(2)), pqarrow.DefaultWriterProps())
	if err != nil {
		t.Fatal(err)
	}
	if err := pw.Write(rec); err != nil {
		t.Fatal(err)
	}
	if err := pw.Close(); err != nil {
		t.Fatal(err)
	}

	progress := &countingProgress{}
	opts := DefaultOptions()
	opts.Progress = progress
	opts.SkipProgressFirstRow = true
	var header string
	var nucs []string
	err = ParseRows(path, opts, func(row Row) error {
		if row.Line == 0 {
			names := make([]string, len(row.Fields))
			for i, field := range row.Fields {
				names[i] = string(field)
			}
			header = strings.Join(names, ",")
			return nil
		}
		nucs = append(nucs, string(row.Fields[2]))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if header != "processid,meta,nuc" {
		t.Fatalf("header = %q, want the top-level schema fields", header)
	}
	if got := strings.Join(nucs, ","); got != "ACGTP1,ACGTP2,ACGTP3,ACGTP4,ACGTP5" {
		t.Fatalf("nuc column = %q", got)
	}
	if progress.n != 5 {
		t.Fatalf("progress counted %d data rows, want 5", progress.n)
	}
}

func TestParquetEmitsEveryChunk(t *testing.T) {
	mem := memory.NewGoAllocator()
	chunk := func(values ...string) arrow.Array {
		sb := array.NewStringBuilder(mem)
		defer sb.Release()
		sb.AppendValues(values, nil)
		return sb.NewArray()
	}
	ids := arrow.NewChunked(arrow.BinaryTypes.String, []arrow.Array{chunk("P1", "P2"), chunk("P3")})
	defer ids.Release()
	nucs := arrow.NewChunked(arrow.BinaryTypes.String, []arrow.Array{chunk("A"), chunk("C", "G")})
	defer nucs.Release()
	schema := arrow.NewSchema([]arrow.Field{
		{Name: "processid", Type: arrow.BinaryTypes.String},
		{Name: "nuc", Type: arrow.BinaryTypes.String},
	}, nil)
	tbl := array.NewTable(schema, []arrow.Column{
		*arrow.NewColumn(schema.Field(0), ids),
		*arrow.NewColumn(schema.Field(1), nucs),
	}, -1)
	defer tbl.Release()

	var got []string
	var line int64
	err := emitTableRows(tbl, 2, Options{}, &line, func(row Row) error {
		got = append(got, string(row.Fields[0])+":"+string(row.Fields[1]))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "P1:A,P2:C,P3:G" || line != 3 {
		t.Fatalf("rows = %v (line %d), want every row of every chunk aligned", got, line)
	}
}
